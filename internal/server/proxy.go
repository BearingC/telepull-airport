package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/tg-fnos-dl/tg-fnos-dl/internal/config"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/store"
)

const (
	proxySettingsKey     = "proxy_subscriptions"
	proxyMigratedKey     = "proxy_subscriptions_migrated"
	proxyMixedPort       = 17890
	proxyControllerAddr  = "127.0.0.1:19090"
	proxyControllerBase  = "http://127.0.0.1:19090"
	proxySelectGroupName = "节点选择"
	proxyDefaultProxyURL = "socks5://127.0.0.1:17890"
	proxySubscriptionUA  = "clash-verge/v2.5.3"
	proxyAutoSuffix      = " · 自动选择"
)

type proxyRegionSpec struct {
	Name   string
	Filter string
	re     *regexp.Regexp
}

var proxyRegionSpecs = func() []proxyRegionSpec {
	specs := []proxyRegionSpec{
		{Name: "香港", Filter: `(?i)香港|Hong ?Kong|HKG|\bHK\b`},
		{Name: "台湾", Filter: `(?i)台湾|台灣|Taiwan|HiNet|\bTW\b`},
		{Name: "日本", Filter: `(?i)日本|Japan|东京|東京|大阪|名古屋|\bJP\b`},
		{Name: "新加坡", Filter: `(?i)新加坡|狮城|獅城|Singapore|\bSG\b`},
		{Name: "美国", Filter: `(?i)美国|美國|United States|USA|洛杉矶|洛杉磯|圣何塞|聖何塞|西雅图|西雅圖|纽约|紐約|芝加哥|达拉斯|達拉斯|硅谷|矽谷|\bUS\b`},
		{Name: "韩国", Filter: `(?i)韩国|韓國|Korea|首尔|首爾|\bKR\b`},
		{Name: "英国", Filter: `(?i)英国|英國|United Kingdom|伦敦|倫敦|曼彻斯特|\bUK\b`},
		{Name: "德国", Filter: `(?i)德国|德國|Germany|法兰克福|法蘭克福|\bDE\b`},
		{Name: "法国", Filter: `(?i)法国|法國|France|巴黎|\bFR\b`},
		{Name: "荷兰", Filter: `(?i)荷兰|荷蘭|Netherlands|阿姆斯特丹|\bNL\b`},
		{Name: "加拿大", Filter: `(?i)加拿大|Canada|多伦多|多倫多|温哥华|溫哥華|\bCA\b`},
		{Name: "澳大利亚", Filter: `(?i)澳大利亚|澳洲|Australia|悉尼|雪梨|\bAU\b`},
		{Name: "印度", Filter: `(?i)印度|India|孟买|孟買|\bIN\b`},
		{Name: "土耳其", Filter: `(?i)土耳其|Turkey|Türkiye|伊斯坦布尔|伊斯坦堡|\bTR\b`},
		{Name: "巴西", Filter: `(?i)巴西|Brazil|圣保罗|聖保羅|\bBR\b`},
		{Name: "俄罗斯", Filter: `(?i)俄罗斯|俄羅斯|Russia|莫斯科|\bRU\b`},
		{Name: "阿根廷", Filter: `(?i)阿根廷|Argentina|布宜诺斯艾利斯|\bAR\b`},
		{Name: "泰国", Filter: `(?i)泰国|Thailand|曼谷|\bTH\b`},
		{Name: "越南", Filter: `(?i)越南|Vietnam|胡志明|河内|河內|\bVN\b`},
		{Name: "马来西亚", Filter: `(?i)马来西亚|馬來西亞|Malaysia|吉隆坡|\bMY\b`},
		{Name: "菲律宾", Filter: `(?i)菲律宾|菲律賓|Philippines|马尼拉|馬尼拉|\bPH\b`},
		{Name: "印尼", Filter: `(?i)印度尼西亚|印尼|Indonesia|雅加达|雅加達|\bID\b`},
		{Name: "阿联酋", Filter: `(?i)阿联酋|阿聯酋|Dubai|迪拜|\bUAE\b`},
	}
	for i := range specs {
		specs[i].re = regexp.MustCompile(specs[i].Filter)
	}
	return specs
}()

type proxySubscription struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Upload    int64    `json:"upload,omitempty"`
	Download  int64    `json:"download,omitempty"`
	Total     int64    `json:"total,omitempty"`
	Expire    int64    `json:"expire,omitempty"`
	UpdatedAt int64    `json:"updated_at,omitempty"`
	LastError string   `json:"last_error,omitempty"`
	Regions   []string `json:"regions,omitempty"`
	NodeCount int      `json:"node_count,omitempty"`
}

type proxySubscriptionView struct {
	proxySubscription
	Active bool   `json:"active"`
	Group  string `json:"group"`
}

type proxySubscriptionInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type proxyTagRequest struct {
	Name string `json:"name"`
}

type proxyControllerInfo struct {
	Now string `json:"now"`
}

type clashConfig struct {
	MixedPort          int                      `yaml:"mixed-port"`
	AllowLAN           bool                     `yaml:"allow-lan"`
	BindAddress        string                   `yaml:"bind-address"`
	Mode               string                   `yaml:"mode"`
	LogLevel           string                   `yaml:"log-level"`
	IPv6               bool                     `yaml:"ipv6"`
	TCPConcurrent      bool                     `yaml:"tcp-concurrent"`
	GeodataMode        bool                     `yaml:"geodata-mode"`
	GeoAutoUpdate      bool                     `yaml:"geo-auto-update"`
	ExternalController string                   `yaml:"external-controller"`
	Secret             string                   `yaml:"secret"`
	StoreSelected      bool                     `yaml:"store-selected"`
	ProxyProviders     map[string]clashProvider `yaml:"proxy-providers,omitempty"`
	ProxyGroups        []clashProxyGroup        `yaml:"proxy-groups"`
	Rules              []string                 `yaml:"rules"`
}

type clashProvider struct {
	Type        string            `yaml:"type"`
	Path        string            `yaml:"path"`
	HealthCheck *clashHealthCheck `yaml:"health-check,omitempty"`
}

type clashHealthCheck struct {
	Enable   bool   `yaml:"enable"`
	URL      string `yaml:"url"`
	Interval int    `yaml:"interval"`
	Timeout  int    `yaml:"timeout"`
	Lazy     bool   `yaml:"lazy"`
}

type clashProxyGroup struct {
	Name      string   `yaml:"name"`
	Type      string   `yaml:"type"`
	Proxies   []string `yaml:"proxies,omitempty"`
	Use       []string `yaml:"use,omitempty"`
	URL       string   `yaml:"url,omitempty"`
	Interval  int      `yaml:"interval,omitempty"`
	Tolerance int      `yaml:"tolerance,omitempty"`
	Lazy      bool     `yaml:"lazy,omitempty"`
	Filter    string   `yaml:"filter,omitempty"`
}

var proxyControlClient = &http.Client{
	Timeout: 60 * time.Second,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 15 * time.Second,
		}).DialContext,
	},
}

var proxyFetchClient = &http.Client{
	Timeout: 180 * time.Second,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       90 * time.Second,
	},
}

func (s *Server) proxyDir() string          { return filepath.Join(s.cfg.PkgVar, "mihomo") }
func (s *Server) proxySecretPath() string   { return filepath.Join(s.proxyDir(), "secret") }
func (s *Server) proxyManagedPath() string  { return filepath.Join(s.proxyDir(), "managed.yaml") }
func (s *Server) proxyProvidersDir() string { return filepath.Join(s.proxyDir(), "providers") }
func (s *Server) proxyProviderPath(id string) string {
	return filepath.Join(s.proxyProvidersDir(), "sub_"+id+".yaml")
}

func (s *Server) proxyAvailable() bool {
	info, err := os.Stat(s.proxySecretPath())
	return err == nil && info.Mode().IsRegular()
}

func (s *Server) loadProxySubscriptions() error {
	row, err := s.db.Setting(proxySettingsKey)
	if errors.Is(err, sql.ErrNoRows) {
		s.subscriptions = nil
		return nil
	}
	if err != nil {
		return err
	}
	if !row.Encrypted {
		return errors.New("禁止加载未加密的代理订阅配置")
	}
	raw, err := base64.StdEncoding.DecodeString(row.Value)
	if err != nil {
		return err
	}
	plain, err := config.Decrypt(s.cfg.SecretKey, raw)
	if err != nil {
		return err
	}
	var list []proxySubscription
	if err := json.Unmarshal(plain, &list); err != nil {
		return errors.New("代理订阅配置损坏")
	}
	s.subscriptions = list
	return nil
}

func (s *Server) saveProxySubscriptionsLocked(ctx context.Context) error {
	plain, err := json.Marshal(s.subscriptions)
	if err != nil {
		return err
	}
	enc, err := config.Encrypt(s.cfg.SecretKey, plain)
	if err != nil {
		return err
	}
	value := base64.StdEncoding.EncodeToString(enc)
	return s.db.Write(ctx, func(tx *store.Tx) error {
		return tx.SaveSetting(store.Setting{Key: proxySettingsKey, Encrypted: true, Value: value})
	})
}

func (s *Server) markProxyMigrated(ctx context.Context) error {
	return s.db.Write(ctx, func(tx *store.Tx) error {
		return tx.SaveSetting(store.Setting{Key: proxyMigratedKey, Value: "true"})
	})
}

func (s *Server) proxyAlreadyMigrated() bool {
	_, err := s.db.Setting(proxyMigratedKey)
	return err == nil
}

func newProxyID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (s *Server) findProxySubscriptionLocked(id string) (int, *proxySubscription) {
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == id {
			return i, &s.subscriptions[i]
		}
	}
	return -1, nil
}

func normalizeProxyName(raw string) string {
	return strings.TrimSpace(raw)
}

func validateProxyName(raw string) (string, error) {
	name := normalizeProxyName(raw)
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return "", errors.New("订阅名称不能为空且不能超过 40 个字符")
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == '·' {
			return "", errors.New("订阅名称不能包含控制字符、斜杠或中点")
		}
	}
	return name, nil
}

func validateProxyURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", errors.New("请输入有效的订阅链接")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == '"' || r == '\\' {
			return "", errors.New("订阅链接不能包含空格、引号或反斜杠")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("订阅链接必须是 http 或 https 地址")
	}
	return raw, nil
}

func (s *Server) readLegacySubscriptionFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 8192 {
		return "", errors.New("订阅配置文件不安全")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line, nil
	}
	return "", nil
}

func (s *Server) legacyProxySubscriptionURL() string {
	for _, root := range s.cfg.AllowedRoots {
		for _, name := range []string{"wormhole-proxy.txt", "wormhole-subscription.txt"} {
			path := filepath.Join(root, name)
			raw, err := s.readLegacySubscriptionFile(path)
			if err != nil || raw == "" {
				continue
			}
			if value, err := validateProxyURL(raw); err == nil {
				return value
			}
		}
	}
	if raw, err := s.readLegacySubscriptionFile(filepath.Join(s.cfg.PkgVar, "proxy_subscription")); err == nil && raw != "" {
		if value, err := validateProxyURL(raw); err == nil {
			return value
		}
	}
	return ""
}

func (s *Server) migrateLegacySubscriptionLocked(ctx context.Context) {
	if s.proxyAlreadyMigrated() {
		return
	}
	if len(s.subscriptions) == 0 {
		if raw := s.legacyProxySubscriptionURL(); raw != "" {
			if id, err := newProxyID(); err == nil {
				s.subscriptions = append(s.subscriptions, proxySubscription{
					ID:   id,
					Name: "默认订阅",
					URL:  raw,
				})
				if err := s.saveProxySubscriptionsLocked(ctx); err != nil {
					s.audit("proxy", err)
					return
				}
			}
		}
	}
	if err := s.markProxyMigrated(ctx); err != nil {
		s.audit("proxy", err)
	}
}

func (s *Server) bootstrapProxy() {
	s.proxyBootOnce.Do(func() {
		if !s.proxyAvailable() {
			return
		}
		s.proxyMu.Lock()
		defer s.proxyMu.Unlock()
		ctx := s.ctx
		s.migrateLegacySubscriptionLocked(ctx)
		changed := false
		for i := range s.subscriptions {
			if s.proxyProviderReadyLocked(&s.subscriptions[i]) {
				continue
			}
			if err := s.fetchSubscriptionLocked(ctx, i); err != nil {
				s.audit("proxy", err)
			} else {
				changed = true
			}
		}
		if changed {
			if err := s.saveProxySubscriptionsLocked(ctx); err != nil {
				s.audit("proxy", err)
			}
		}
		if s.anyProxySubscriptionReadyLocked() {
			if err := s.syncMihomoLocked(ctx); err != nil {
				s.audit("proxy", err)
			} else if s.currentProxy() == "" {
				if err := s.setAppProxy(ctx, proxyDefaultProxyURL); err != nil {
					s.audit("proxy", err)
				}
			}
		}
	})
}

func (s *Server) proxyAutoRefresh() {
	if !s.proxyAvailable() {
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.proxyMu.Lock()
			changed := false
			for i := range s.subscriptions {
				if err := s.fetchSubscriptionLocked(s.ctx, i); err != nil {
					s.audit("proxy", err)
					continue
				}
				changed = true
			}
			if changed {
				if err := s.saveProxySubscriptionsLocked(s.ctx); err != nil {
					s.audit("proxy", err)
				} else if s.anyProxySubscriptionReadyLocked() {
					if err := s.syncMihomoLocked(s.ctx); err != nil {
						s.audit("proxy", err)
					}
				}
			}
			s.proxyMu.Unlock()
		}
	}
}

func (s *Server) proxyProviderReadyLocked(sub *proxySubscription) bool {
	if sub == nil || sub.ID == "" {
		return false
	}
	info, err := os.Stat(s.proxyProviderPath(sub.ID))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func (s *Server) anyProxySubscriptionReadyLocked() bool {
	for i := range s.subscriptions {
		if s.proxyProviderReadyLocked(&s.subscriptions[i]) {
			return true
		}
	}
	return false
}

func (s *Server) fetchSubscriptionLocked(ctx context.Context, index int) error {
	if index < 0 || index >= len(s.subscriptions) {
		return errors.New("订阅不存在")
	}
	sub := &s.subscriptions[index]
	fetchCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, sub.URL, nil)
	if err != nil {
		sub.LastError = "订阅链接无效"
		return errors.New(sub.LastError)
	}
	req.Header.Set("User-Agent", proxySubscriptionUA)
	req.Header.Set("Accept", "*/*")
	resp, err := proxyFetchClient.Do(req)
	if err != nil {
		sub.LastError = "订阅拉取失败，请检查链接或网络"
		return errors.New(sub.LastError)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		sub.LastError = fmt.Sprintf("订阅拉取失败，HTTP %d", resp.StatusCode)
		return errors.New(sub.LastError)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil || len(body) == 0 {
		sub.LastError = "订阅内容为空或读取失败"
		return errors.New(sub.LastError)
	}
	names, err := parseProxyNames(body)
	if err != nil {
		sub.LastError = "订阅不是有效的 Clash 配置"
		return errors.New(sub.LastError)
	}
	if err := s.writeProxyFileLocked(sub.ID, body); err != nil {
		sub.LastError = "无法写入订阅节点文件"
		return errors.New(sub.LastError)
	}
	upload, download, total, expire := parseSubscriptionUserInfo(resp.Header.Get("subscription-userinfo"))
	sub.Upload = upload
	sub.Download = download
	sub.Total = total
	sub.Expire = expire
	sub.UpdatedAt = time.Now().Unix()
	sub.LastError = ""
	sub.NodeCount = len(names)
	sub.Regions = regionsForNodeNames(names)
	return nil
}

func (s *Server) writeProxyFileLocked(id string, data []byte) error {
	dir := s.proxyProvidersDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := s.proxyProviderPath(id)
	tmp, err := os.CreateTemp(dir, ".sub-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func parseSubscriptionUserInfo(header string) (upload, download, total, expire int64) {
	for _, part := range strings.Split(header, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		var value int64
		if _, err := fmt.Sscanf(strings.TrimSpace(kv[1]), "%d", &value); err != nil {
			continue
		}
		switch strings.TrimSpace(kv[0]) {
		case "upload":
			upload = value
		case "download":
			download = value
		case "total":
			total = value
		case "expire":
			expire = value
		}
	}
	return
}

func parseProxyNames(data []byte) ([]string, error) {
	var doc struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(doc.Proxies))
	for _, p := range doc.Proxies {
		if p.Name != "" {
			names = append(names, p.Name)
		}
	}
	return names, nil
}

func regionsForNodeNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	regions := make([]string, 0, 4)
	for _, spec := range proxyRegionSpecs {
		for _, name := range names {
			if spec.re.MatchString(name) {
				regions = append(regions, spec.Name)
				break
			}
		}
	}
	return regions
}

func proxyRegionSpecByName(name string) (proxyRegionSpec, bool) {
	for _, spec := range proxyRegionSpecs {
		if spec.Name == name {
			return spec, true
		}
	}
	return proxyRegionSpec{}, false
}

func (sub *proxySubscription) autoGroupName() string {
	return sub.Name + proxyAutoSuffix
}

func (sub *proxySubscription) regionGroupName(region string) string {
	return sub.Name + " · " + region
}

func (s *Server) buildClashConfigLocked(secret string) ([]byte, error) {
	cfg := clashConfig{
		MixedPort:          proxyMixedPort,
		AllowLAN:           false,
		BindAddress:        "127.0.0.1",
		Mode:               "rule",
		LogLevel:           "warning",
		IPv6:               false,
		TCPConcurrent:      true,
		GeodataMode:        false,
		GeoAutoUpdate:      false,
		ExternalController: proxyControllerAddr,
		Secret:             secret,
		StoreSelected:      true,
		ProxyProviders:     map[string]clashProvider{},
		Rules:              []string{"MATCH," + proxySelectGroupName},
	}
	topGroups := []string{}
	for i := range s.subscriptions {
		sub := &s.subscriptions[i]
		if !s.proxyProviderReadyLocked(sub) {
			continue
		}
		providerName := "sub_" + sub.ID
		cfg.ProxyProviders[providerName] = clashProvider{
			Type: "file",
			Path: "./providers/sub_" + sub.ID + ".yaml",
			HealthCheck: &clashHealthCheck{
				Enable:   true,
				URL:      "https://www.gstatic.com/generate_204",
				Interval: 300,
				Timeout:  5000,
				Lazy:     true,
			},
		}
		auto := sub.autoGroupName()
		cfg.ProxyGroups = append(cfg.ProxyGroups, clashProxyGroup{
			Name:      auto,
			Type:      "url-test",
			Use:       []string{providerName},
			URL:       "https://www.gstatic.com/generate_204",
			Interval:  300,
			Tolerance: 50,
			Lazy:      true,
		})
		topGroups = append(topGroups, auto)
		for _, region := range sub.Regions {
			spec, ok := proxyRegionSpecByName(region)
			if !ok {
				continue
			}
			name := sub.regionGroupName(region)
			cfg.ProxyGroups = append(cfg.ProxyGroups, clashProxyGroup{
				Name:   name,
				Type:   "select",
				Use:    []string{providerName},
				Filter: spec.Filter,
			})
			topGroups = append(topGroups, name)
		}
	}
	if len(topGroups) == 0 {
		topGroups = append(topGroups, "DIRECT")
	} else {
		topGroups = append(topGroups, "DIRECT")
	}
	cfg.ProxyGroups = append(cfg.ProxyGroups, clashProxyGroup{
		Name:    proxySelectGroupName,
		Type:    "select",
		Proxies: topGroups,
	})
	return yaml.Marshal(cfg)
}

func (s *Server) controllerSecret() (string, error) {
	data, err := os.ReadFile(s.proxySecretPath())
	if err != nil {
		return "", errors.New("内置代理控制接口尚未就绪")
	}
	secret := strings.TrimSpace(strings.ReplaceAll(string(data), "\r", ""))
	if secret == "" {
		return "", errors.New("内置代理控制密钥为空")
	}
	return secret, nil
}

func (s *Server) controllerDo(ctx context.Context, method, path string, body any, timeout time.Duration) error {
	secret, err := s.controllerSecret()
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(data))
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, proxyControllerBase+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := proxyControlClient.Do(req)
	if err != nil {
		return errors.New("内置代理控制接口连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("内置代理控制接口返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Server) writeManagedConfigLocked() error {
	secret, err := s.controllerSecret()
	if err != nil {
		return err
	}
	data, err := s.buildClashConfigLocked(secret)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.proxyDir(), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.proxyDir(), ".managed-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.proxyManagedPath())
}

func (s *Server) syncMihomoLocked(ctx context.Context) error {
	if err := s.writeManagedConfigLocked(); err != nil {
		return err
	}
	return s.controllerDo(ctx, http.MethodPut, "/configs?force=true", map[string]string{
		"path": s.proxyManagedPath(),
	}, 60*time.Second)
}

func (s *Server) currentProxySelectionLocked(ctx context.Context) string {
	if !s.proxyAvailable() {
		return ""
	}
	secret, err := s.controllerSecret()
	if err != nil {
		return ""
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, proxyControllerBase+"/proxies/"+url.PathEscape(proxySelectGroupName), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := proxyControlClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var info proxyControllerInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return ""
	}
	return info.Now
}

func (s *Server) selectProxyGroupLocked(ctx context.Context, group, selection string) error {
	return s.controllerDo(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), proxyTagRequest{Name: selection}, 15*time.Second)
}

func (s *Server) subscriptionViewsLocked(ctx context.Context) []proxySubscriptionView {
	current := s.currentProxySelectionLocked(ctx)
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
	return views
}

func (s *Server) setAppProxy(ctx context.Context, raw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bindCancel != nil {
		s.bindCancel()
	}
	if err := SaveProxy(ctx, s.db, s.cfg.SecretKey, raw); err != nil {
		return err
	}
	if err := s.setProxy(raw); err != nil {
		return err
	}
	if s.sessions == nil && s.flow == nil {
		s.bind()
	}
	return nil
}
