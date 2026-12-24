package server

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed all:proxyui
var proxyUIAssets embed.FS

func (s *Server) registerProxy(root, private *http.ServeMux) {
	private.HandleFunc("GET /api/proxy/status", s.proxyStatusHandler)
	private.HandleFunc("GET /api/proxy/subscriptions", s.listProxySubscriptions)
	private.HandleFunc("POST /api/proxy/subscriptions", s.addProxySubscription)
	private.HandleFunc("PUT /api/proxy/subscriptions/{id}", s.updateProxySubscription)
	private.HandleFunc("DELETE /api/proxy/subscriptions/{id}", s.deleteProxySubscription)
	private.HandleFunc("POST /api/proxy/subscriptions/{id}/refresh", s.refreshProxySubscription)
	private.HandleFunc("POST /api/proxy/subscriptions/{id}/activate", s.activateProxySubscription)

	target, _ := url.Parse(proxyControllerBase)
	rp := httputil.NewSingleHostReverseProxy(target)
	director := rp.Director
	rp.Director = func(req *http.Request) {
		director(req)
		req.Host = target.Host
		req.Header.Del("Cookie")
		if secret, err := s.controllerSecret(); err == nil {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
	}
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		fail(w, http.StatusBadGateway, errors.New("内置代理控制接口不可用"))
	}
	private.Handle("/api/clash/", http.StripPrefix("/api/clash", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.clashProxy(rp, w, r)
	})))
	root.Handle("/clash/", s.auth.Require(http.HandlerFunc(s.clashPanel)))
	root.HandleFunc("/clash", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/clash/", http.StatusFound)
	})
}

func (s *Server) clashProxy(rp *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	if _, err := s.controllerSecret(); err != nil {
		fail(w, http.StatusServiceUnavailable, err)
		return
	}
	rp.ServeHTTP(w, r)
}

func (s *Server) clashPanel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "方法不允许", http.StatusMethodNotAllowed)
		return
	}
	root, err := fs.Sub(proxyUIAssets, "proxyui")
	if err != nil {
		http.Error(w, "面板资源不可用", http.StatusInternalServerError)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/clash/")
	rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
	if rel == "" || rel == "." {
		rel = "index.html"
	}
	name := rel
	data, err := fs.ReadFile(root, name)
	if err != nil {
		// Nuxt 的客户端路由使用相对基路径，未知路径交给入口页处理。
		name = "index.html"
		data, err = fs.ReadFile(root, name)
		if err != nil {
			http.Error(w, "面板资源不可用", http.StatusNotFound)
			return
		}
	}
	w.Header().Set("Content-Type", panelContentType(name))
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func panelContentType(name string) string {
	if name == "" {
		return "application/octet-stream"
	}
	if typ := mime.TypeByExtension(filepath.Ext(name)); typ != "" {
		return typ
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".webmanifest":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	case ".wasm":
		return "application/wasm"
	}
	return "application/octet-stream"
}

func (s *Server) proxyStatusHandler(w http.ResponseWriter, r *http.Request) {
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	current := s.currentProxySelectionLocked(r.Context())
	respond(w, M{
		"managed":            s.proxyAvailable(),
		"controller":         current != "",
		"current":            current,
		"subscription_count": len(s.subscriptions),
		"proxy_url":          s.currentProxy(),
	}, nil)
}

func (s *Server) listProxySubscriptions(w http.ResponseWriter, r *http.Request) {
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	current := s.currentProxySelectionLocked(r.Context())
	views := make([]proxySubscriptionView, 0, len(s.subscriptions))
	for i := range s.subscriptions {
		sub := s.subscriptions[i]
		view := proxySubscriptionView{
			proxySubscription: sub,
			Group:             sub.autoGroupName(),
		}
		view.Active = current == view.Group || strings.HasPrefix(current, sub.Name+" · ")
		views = append(views, view)
	}
	respond(w, M{
		"items":     views,
		"managed":   s.proxyAvailable(),
		"current":   current,
		"proxy_url": s.currentProxy(),
	}, nil)
}

func (s *Server) addProxySubscription(w http.ResponseWriter, r *http.Request) {
	var req proxySubscriptionInput
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	name, err := validateProxyName(req.Name)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rawURL, err := validateProxyURL(req.URL)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	for i := range s.subscriptions {
		if s.subscriptions[i].Name == name {
			fail(w, http.StatusConflict, errors.New("订阅名称已存在"))
			return
		}
	}
	id, err := newProxyID()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sub := proxySubscription{ID: id, Name: name, URL: rawURL}
	s.subscriptions = append(s.subscriptions, sub)
	index := len(s.subscriptions) - 1
	fetchErr := s.fetchSubscriptionLocked(r.Context(), index)
	if err := s.saveProxySubscriptionsLocked(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if s.anyProxySubscriptionReadyLocked() {
		if err := s.syncMihomoLocked(r.Context()); err != nil && fetchErr == nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		if s.currentProxy() == "" {
			if err := s.setAppProxy(r.Context(), proxyDefaultProxyURL); err != nil {
				fail(w, http.StatusBadRequest, err)
				return
			}
		}
	}
	if fetchErr != nil {
		view := proxySubscriptionView{proxySubscription: s.subscriptions[index], Group: s.subscriptions[index].autoGroupName()}
		respond(w, view, nil)
		return
	}
	view := s.subscriptionViewLocked(r.Context(), &s.subscriptions[index])
	respond(w, view, nil)
}

func (s *Server) updateProxySubscription(w http.ResponseWriter, r *http.Request) {
	var req proxySubscriptionInput
	if err := decode(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	name, err := validateProxyName(req.Name)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rawURL, err := validateProxyURL(req.URL)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	index, sub := s.findProxySubscriptionLocked(r.PathValue("id"))
	if sub == nil {
		fail(w, http.StatusNotFound, errors.New("订阅不存在"))
		return
	}
	for i := range s.subscriptions {
		if i != index && s.subscriptions[i].Name == name {
			fail(w, http.StatusConflict, errors.New("订阅名称已存在"))
			return
		}
	}
	urlChanged := sub.URL != rawURL
	sub.Name = name
	sub.URL = rawURL
	var fetchErr error
	if urlChanged {
		fetchErr = s.fetchSubscriptionLocked(r.Context(), index)
	}
	if err := s.saveProxySubscriptionsLocked(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if s.anyProxySubscriptionReadyLocked() {
		if err := s.syncMihomoLocked(r.Context()); err != nil && fetchErr == nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
	}
	if fetchErr != nil {
		view := proxySubscriptionView{proxySubscription: *sub, Group: sub.autoGroupName()}
		respond(w, view, nil)
		return
	}
	respond(w, s.subscriptionViewLocked(r.Context(), sub), nil)
}

func (s *Server) deleteProxySubscription(w http.ResponseWriter, r *http.Request) {
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	index, sub := s.findProxySubscriptionLocked(r.PathValue("id"))
	if sub == nil {
		fail(w, http.StatusNotFound, errors.New("订阅不存在"))
		return
	}
	path := s.proxyProviderPath(sub.ID)
	s.subscriptions = append(s.subscriptions[:index], s.subscriptions[index+1:]...)
	_ = osRemovePrivate(path)
	if err := s.saveProxySubscriptionsLocked(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if s.proxyAvailable() {
		if err := s.syncMihomoLocked(r.Context()); err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
	}
	if s.currentProxy() == proxyDefaultProxyURL && !s.anyProxySubscriptionReadyLocked() {
		if err := s.setAppProxy(r.Context(), ""); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	respond(w, M{"ok": true}, nil)
}

func (s *Server) refreshProxySubscription(w http.ResponseWriter, r *http.Request) {
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	index, sub := s.findProxySubscriptionLocked(r.PathValue("id"))
	if sub == nil {
		fail(w, http.StatusNotFound, errors.New("订阅不存在"))
		return
	}
	if err := s.fetchSubscriptionLocked(r.Context(), index); err != nil {
		_ = s.saveProxySubscriptionsLocked(r.Context())
		fail(w, http.StatusBadGateway, err)
		return
	}
	if err := s.saveProxySubscriptionsLocked(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.syncMihomoLocked(r.Context()); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	respond(w, s.subscriptionViewLocked(r.Context(), sub), nil)
}

func (s *Server) activateProxySubscription(w http.ResponseWriter, r *http.Request) {
	s.proxyMu.Lock()
	defer s.proxyMu.Unlock()
	_, sub := s.findProxySubscriptionLocked(r.PathValue("id"))
	if sub == nil {
		fail(w, http.StatusNotFound, errors.New("订阅不存在"))
		return
	}
	if !s.proxyProviderReadyLocked(sub) {
		fail(w, http.StatusBadRequest, errors.New("订阅节点尚未就绪，请先更新订阅"))
		return
	}
	if err := s.selectProxyGroupLocked(r.Context(), proxySelectGroupName, sub.autoGroupName()); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if err := s.setAppProxy(r.Context(), proxyDefaultProxyURL); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	respond(w, s.subscriptionViewLocked(r.Context(), sub), nil)
}

func (s *Server) subscriptionViewLocked(ctx context.Context, sub *proxySubscription) proxySubscriptionView {
	current := s.currentProxySelectionLocked(ctx)
	view := proxySubscriptionView{
		proxySubscription: *sub,
		Group:             sub.autoGroupName(),
	}
	view.Active = current == view.Group || strings.HasPrefix(current, sub.Name+" · ")
	return view
}

func osRemovePrivate(name string) error {
	info, err := os.Lstat(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("拒绝删除非普通文件")
	}
	return os.Remove(name)
}
