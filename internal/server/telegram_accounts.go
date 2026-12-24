package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tg-fnos-dl/tg-fnos-dl/internal/config"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/engine"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/redact"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/store"
)

const (
	telegramAccountsKey          = "telegram_accounts"
	telegramPoolEnabledKey       = "telegram_account_pool_enabled"
	telegramPrimaryAccountID     = "primary"
	telegramAccountNamespaceBase = "acct_"
	telegramPoolLimit            = 16
)

var telegramAccountNamespacePattern = regexp.MustCompile(`^acct_[0-9a-f]{16}$`)

type telegramAccount struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	UserID      int64  `json:"user_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Username    string `json:"username,omitempty"`
	IsPremium   *bool  `json:"is_premium,omitempty"`
	PrimaryDC   int    `json:"primary_dc,omitempty"`
	Enabled     bool   `json:"enabled"`
	Primary     bool   `json:"primary,omitempty"`
	Online      bool   `json:"online,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	CheckedAt   int64  `json:"checked_at,omitempty"`
	CreatedAt   int64  `json:"created_at,omitempty"`
	UpdatedAt   int64  `json:"updated_at,omitempty"`
}

type telegramAccountView struct {
	telegramAccount
	InPool    bool `json:"in_pool"`
	LoggingIn bool `json:"logging_in"`
}

type telegramAccountInput struct {
	Name    *string `json:"name"`
	Enabled *bool   `json:"enabled"`
}

func newTelegramAccountID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func telegramAccountNamespace(id string) string { return telegramAccountNamespaceBase + id }

func isPoolTelegramNamespace(ns string) bool {
	return telegramAccountNamespacePattern.MatchString(ns)
}

func validateTelegramAccountName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len([]rune(name)) > 40 {
		return "", errors.New("账号名称不能为空且不能超过 40 个字符")
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return "", errors.New("账号名称不能包含控制字符或斜杠")
		}
	}
	return name, nil
}

func (s *Server) loadTelegramAccounts() error {
	row, err := s.db.Setting(telegramAccountsKey)
	accounts := []telegramAccount{}
	dirty := false
	if errors.Is(err, sql.ErrNoRows) {
		dirty = true
	} else if err != nil {
		return err
	} else {
		if !row.Encrypted {
			return errors.New("禁止加载未加密的 Telegram 账号池配置")
		}
		raw, err := base64.StdEncoding.DecodeString(row.Value)
		if err != nil {
			return err
		}
		plain, err := config.Decrypt(s.cfg.SecretKey, raw)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(plain, &accounts); err != nil {
			return errors.New("Telegram 账号池配置损坏")
		}
	}

	primaryIndex := -1
	seenIDs := map[string]bool{}
	seenNamespaces := map[string]bool{}
	filtered := make([]telegramAccount, 0, len(accounts)+1)
	for i := range accounts {
		acc := accounts[i]
		if acc.ID == telegramPrimaryAccountID || acc.Primary {
			if primaryIndex >= 0 {
				continue
			}
			primaryIndex = len(filtered)
			acc.ID = telegramPrimaryAccountID
			acc.Namespace = "control"
			acc.Primary = true
			acc.Enabled = true
		} else {
			if acc.ID == "" || seenIDs[acc.ID] || !isPoolTelegramNamespace(acc.Namespace) {
				continue
			}
			if seenNamespaces[acc.Namespace] {
				continue
			}
			acc.Primary = false
		}
		if acc.Name == "" {
			acc.Name = "主账号"
			if !acc.Primary {
				acc.Name = "下载账号"
			}
			dirty = true
		}
		seenIDs[acc.ID] = true
		seenNamespaces[acc.Namespace] = true
		filtered = append(filtered, acc)
	}
	if primaryIndex < 0 {
		filtered = append([]telegramAccount{{ID: telegramPrimaryAccountID, Name: "主账号", Namespace: "control", Enabled: true, Primary: true}}, filtered...)
		dirty = true
	} else if primaryIndex != 0 {
		primaryAccount := filtered[primaryIndex]
		filtered = append([]telegramAccount{primaryAccount}, append(filtered[:primaryIndex], filtered[primaryIndex+1:]...)...)
		dirty = true
	} else if len(filtered) != len(accounts) {
		dirty = true
	}
	accounts = filtered
	primary := &accounts[0]
	if primary.Name == "" {
		primary.Name = "主账号"
		dirty = true
	}
	primary.Namespace = "control"
	primary.Primary = true
	primary.Enabled = true

	var boundID int64
	if row, err := s.db.Setting("bound_telegram_user_id"); err == nil {
		if v, e := strconv.ParseInt(strings.TrimSpace(row.Value), 10, 64); e == nil {
			boundID = v
		}
	}
	if boundID > 0 {
		if primary.UserID != boundID {
			primary.UserID = boundID
			dirty = true
		}
		prof := s.readStoredProfile(boundID)
		if prof.DisplayName != "" && primary.DisplayName != prof.DisplayName {
			primary.DisplayName = prof.DisplayName
			dirty = true
		}
		if prof.Username != "" && primary.Username != prof.Username {
			primary.Username = prof.Username
			dirty = true
		}
		if prof.PrimaryDC > 0 && primary.PrimaryDC != prof.PrimaryDC {
			primary.PrimaryDC = prof.PrimaryDC
			dirty = true
		}
		if prof.AutoPremium != nil && primary.IsPremium == nil {
			v := *prof.AutoPremium
			primary.IsPremium = &v
			dirty = true
		}
	}

	s.telegramAccounts = accounts
	s.telegramPoolEnabled = true
	if row, err := s.db.Setting(telegramPoolEnabledKey); err == nil {
		s.telegramPoolEnabled = row.Value != "false"
	}
	if dirty {
		parent := s.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		if err := s.saveTelegramAccountsLocked(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) saveTelegramAccountsLocked(ctx context.Context) error {
	plain, err := json.Marshal(s.telegramAccounts)
	if err != nil {
		return err
	}
	enc, err := config.Encrypt(s.cfg.SecretKey, plain)
	if err != nil {
		return err
	}
	value := base64.StdEncoding.EncodeToString(enc)
	return s.db.Write(ctx, func(tx *store.Tx) error {
		return tx.SaveSetting(store.Setting{Key: telegramAccountsKey, Encrypted: true, Value: value})
	})
}

func (s *Server) saveTelegramPoolEnabledLocked(ctx context.Context, enabled bool) error {
	value := "false"
	if enabled {
		value = "true"
	}
	return s.db.Write(ctx, func(tx *store.Tx) error {
		return tx.SaveSetting(store.Setting{Key: telegramPoolEnabledKey, Value: value})
	})
}

func (s *Server) findTelegramAccountByIDLocked(id string) *telegramAccount {
	for i := range s.telegramAccounts {
		if s.telegramAccounts[i].ID == id {
			return &s.telegramAccounts[i]
		}
	}
	return nil
}

func (s *Server) findTelegramAccountByNamespaceLocked(ns string) *telegramAccount {
	for i := range s.telegramAccounts {
		if s.telegramAccounts[i].Namespace == ns {
			return &s.telegramAccounts[i]
		}
	}
	return nil
}

func (s *Server) primaryTelegramAccountLocked() *telegramAccount {
	if acc := s.findTelegramAccountByIDLocked(telegramPrimaryAccountID); acc != nil {
		return acc
	}
	if len(s.telegramAccounts) > 0 {
		return &s.telegramAccounts[0]
	}
	return nil
}

func (s *Server) downloadPoolAccountsLocked() []engine.DownloadPoolAccount {
	if !s.telegramPoolEnabled {
		return nil
	}
	pool := make([]engine.DownloadPoolAccount, 0, len(s.telegramAccounts))
	for i := range s.telegramAccounts {
		acc := &s.telegramAccounts[i]
		if acc.Primary || !acc.Enabled || !isPoolTelegramNamespace(acc.Namespace) {
			continue
		}
		pool = append(pool, engine.DownloadPoolAccount{ID: acc.ID, Namespace: acc.Namespace, UserID: acc.UserID})
	}
	return pool
}

func sameDownloadPool(a, b []engine.DownloadPoolAccount) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Namespace != b[i].Namespace || a[i].UserID != b[i].UserID {
			return false
		}
	}
	return true
}

// rebindTelegramPool 在账号池设置变化后重新绑定主账号。调用方不能在持有 s.mu 时调用。
func (s *Server) rebindTelegramPool(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flow != nil {
		return errBusy
	}
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	s.stopWorkers()
	return s.bind()
}

func (s *Server) telegramAccountViewLocked(account *telegramAccount, pool map[string]bool) telegramAccountView {
	view := telegramAccountView{telegramAccount: *account}
	if account.Primary {
		view.Namespace = "control"
		view.Primary = true
		view.Enabled = true
		view.Online = s.sessions != nil
		view.InPool = s.sessions != nil
		view.LoggingIn = s.flow != nil && s.flow.accountID == "" && (s.flow.namespace == "control" || s.flow.namespace == "download")
		if s.sessions != nil {
			view.UserID = s.sessions.UserID()
		} else if row, err := s.db.Setting("bound_telegram_user_id"); err == nil {
			if id, e := strconv.ParseInt(strings.TrimSpace(row.Value), 10, 64); e == nil {
				view.UserID = id
			}
		}
		prof := s.readStoredProfile(view.UserID)
		if s.sessions != nil {
			acc := s.sessions.Account()
			if prof.DisplayName == "" {
				prof.DisplayName = acc.DisplayName
			}
			if prof.Username == "" {
				prof.Username = acc.Username
			}
			if acc.IsPremium != nil {
				prof.AutoPremium = acc.IsPremium
			}
			if prof.PrimaryDC == 0 {
				prof.PrimaryDC = acc.PrimaryDC
			}
		}
		view.DisplayName = prof.DisplayName
		view.Username = prof.Username
		view.PrimaryDC = prof.PrimaryDC
		if prof.AutoPremium != nil {
			v := *prof.AutoPremium
			view.IsPremium = &v
		} else if prof.ManualPremium != nil {
			v := *prof.ManualPremium
			view.IsPremium = &v
		}
		if !view.Online && s.sessionError != "" {
			view.LastError = s.sessionError
		}
		return view
	}
	view.InPool = s.sessions != nil && view.Enabled && pool[view.Namespace]
	view.LoggingIn = s.flow != nil && s.flow.accountID == view.ID
	return view
}

func (s *Server) telegramAccountsResponseLocked() M {
	poolMap := map[string]bool{}
	if s.sessions != nil {
		for _, ns := range s.sessions.DownloadPoolNamespaces() {
			poolMap[ns] = true
		}
	}
	items := make([]telegramAccountView, 0, len(s.telegramAccounts))
	for i := range s.telegramAccounts {
		items = append(items, s.telegramAccountViewLocked(&s.telegramAccounts[i], poolMap))
	}
	return M{
		"items":          items,
		"pool_enabled":   s.telegramPoolEnabled,
		"primary_online": s.sessions != nil,
		"primary_dual":   s.dual,
	}
}

func (s *Server) probeExtraTelegramAccounts(ctx context.Context) {
	s.mu.RLock()
	loginID := ""
	if s.flow != nil {
		loginID = s.flow.accountID
	}
	extras := make([]telegramAccount, 0, len(s.telegramAccounts))
	for _, acc := range s.telegramAccounts {
		if acc.Primary || !isPoolTelegramNamespace(acc.Namespace) || acc.ID == loginID {
			continue
		}
		extras = append(extras, acc)
	}
	s.mu.RUnlock()
	if len(extras) == 0 {
		return
	}

	type probeResult struct {
		id   string
		info engine.AccountInfo
		err  error
	}
	results := make(chan probeResult, len(extras))
	for _, acc := range extras {
		acc := acc
		go func() {
			probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			info, err := s.api.ProbeAuth(probeCtx, acc.Namespace)
			results <- probeResult{id: acc.ID, info: info, err: err}
		}()
	}
	updates := make([]probeResult, 0, len(extras))
	for range extras {
		updates = append(updates, <-results)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	now := time.Now().Unix()
	for _, update := range updates {
		acc := s.findTelegramAccountByIDLocked(update.id)
		if acc == nil || acc.Primary {
			continue
		}
		online := update.err == nil && update.info.Online && update.info.UserID > 0
		if acc.Online != online {
			acc.Online = online
			changed = true
		}
		if update.err != nil {
			msg := redact.RedactString(update.err.Error())
			if acc.LastError != msg {
				acc.LastError = msg
				changed = true
			}
		} else if !online {
			if acc.LastError != "会话未登录或已失效" {
				acc.LastError = "会话未登录或已失效"
				changed = true
			}
		} else {
			if acc.LastError != "" {
				acc.LastError = ""
				changed = true
			}
			if update.info.UserID > 0 && acc.UserID != update.info.UserID {
				acc.UserID = update.info.UserID
				changed = true
			}
			if update.info.DisplayName != "" && acc.DisplayName != update.info.DisplayName {
				acc.DisplayName = update.info.DisplayName
				changed = true
			}
			if update.info.Username != "" && acc.Username != update.info.Username {
				acc.Username = update.info.Username
				changed = true
			}
			if update.info.IsPremium != nil {
				v := *update.info.IsPremium
				acc.IsPremium = &v
				changed = true
			}
			if update.info.PrimaryDC > 0 && acc.PrimaryDC != update.info.PrimaryDC {
				acc.PrimaryDC = update.info.PrimaryDC
				changed = true
			}
		}
		if acc.CheckedAt != now {
			acc.CheckedAt = now
			changed = true
		}
	}
	if changed {
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		if err := s.saveTelegramAccountsLocked(ctx); err != nil {
			s.audit("telegram_accounts", err)
		}
	}
}

func (s *Server) registerTelegramAccounts(m *http.ServeMux) {
	m.HandleFunc("GET /api/telegram/accounts", s.listTelegramAccounts)
	m.HandleFunc("POST /api/telegram/accounts", s.createTelegramAccount)
	m.HandleFunc("PUT /api/telegram/accounts/pool", s.updateTelegramPool)
	m.HandleFunc("POST /api/telegram/accounts/refresh", s.refreshTelegramAccounts)
	m.HandleFunc("POST /api/telegram/accounts/rebind", s.rebindTelegramAccounts)
	m.HandleFunc("POST /api/telegram/accounts/{id}/logout", s.logoutTelegramAccount)
	m.HandleFunc("PUT /api/telegram/accounts/{id}", s.updateTelegramAccount)
	m.HandleFunc("DELETE /api/telegram/accounts/{id}", s.deleteTelegramAccount)
}

func (s *Server) listTelegramAccounts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "1" {
		s.probeExtraTelegramAccounts(r.Context())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) createTelegramAccount(w http.ResponseWriter, r *http.Request) {
	var in telegramAccountInput
	if err := decode(r, &in); err != nil || in.Name == nil {
		fail(w, http.StatusBadRequest, errors.New("请填写账号名称"))
		return
	}
	name, err := validateTelegramAccountName(*in.Name)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flow != nil {
		fail(w, http.StatusConflict, errBusy)
		return
	}
	extraCount := 0
	for i := range s.telegramAccounts {
		if s.telegramAccounts[i].Primary {
			continue
		}
		extraCount++
		if s.telegramAccounts[i].Name == name {
			fail(w, http.StatusConflict, errors.New("账号名称已存在"))
			return
		}
	}
	if extraCount >= telegramPoolLimit {
		fail(w, http.StatusConflict, errors.New("下载账号数量已达上限"))
		return
	}
	id, err := newTelegramAccountID()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	now := time.Now().Unix()
	acc := telegramAccount{ID: id, Name: name, Namespace: telegramAccountNamespace(id), Enabled: true, CreatedAt: now, UpdatedAt: now}
	s.telegramAccounts = append(s.telegramAccounts, acc)
	if err := s.saveTelegramAccountsLocked(r.Context()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	respond(w, s.telegramAccountViewLocked(&s.telegramAccounts[len(s.telegramAccounts)-1], map[string]bool{}), nil)
}

func (s *Server) updateTelegramAccount(w http.ResponseWriter, r *http.Request) {
	var in telegramAccountInput
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	if s.flow != nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errBusy)
		return
	}
	acc := s.findTelegramAccountByIDLocked(r.PathValue("id"))
	if acc == nil {
		s.mu.Unlock()
		fail(w, http.StatusNotFound, errors.New("账号不存在"))
		return
	}
	if in.Name != nil {
		name, err := validateTelegramAccountName(*in.Name)
		if err != nil {
			s.mu.Unlock()
			fail(w, http.StatusBadRequest, err)
			return
		}
		for i := range s.telegramAccounts {
			if s.telegramAccounts[i].ID != acc.ID && s.telegramAccounts[i].Name == name {
				s.mu.Unlock()
				fail(w, http.StatusConflict, errors.New("账号名称已存在"))
				return
			}
		}
		acc.Name = name
	}
	enabledChanged := false
	if in.Enabled != nil {
		if acc.Primary && !*in.Enabled {
			s.mu.Unlock()
			fail(w, http.StatusBadRequest, errors.New("主账号不能禁用"))
			return
		}
		if !acc.Primary && acc.Enabled != *in.Enabled {
			acc.Enabled = *in.Enabled
			enabledChanged = true
		}
	}
	acc.UpdatedAt = time.Now().Unix()
	if err := s.saveTelegramAccountsLocked(r.Context()); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.mu.Unlock()
	if enabledChanged {
		if err := s.rebindTelegramPool(r.Context()); err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) deleteTelegramAccount(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.flow != nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errBusy)
		return
	}
	index := -1
	for i := range s.telegramAccounts {
		if s.telegramAccounts[i].ID == r.PathValue("id") {
			index = i
			break
		}
	}
	if index < 0 {
		s.mu.Unlock()
		fail(w, http.StatusNotFound, errors.New("账号不存在"))
		return
	}
	if s.telegramAccounts[index].Primary {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, errors.New("主账号不能删除；请在系统设置中退出登录"))
		return
	}
	ns := s.telegramAccounts[index].Namespace
	s.telegramAccounts = append(s.telegramAccounts[:index], s.telegramAccounts[index+1:]...)
	if err := s.saveTelegramAccountsLocked(r.Context()); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.mu.Unlock()
	if err := s.rebindTelegramPool(r.Context()); err != nil {
		s.audit("telegram_accounts", err)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	_ = s.api.Logout(ctx, ns)
	cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) logoutTelegramAccount(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.flow != nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errBusy)
		return
	}
	acc := s.findTelegramAccountByIDLocked(r.PathValue("id"))
	if acc == nil {
		s.mu.Unlock()
		fail(w, http.StatusNotFound, errors.New("账号不存在"))
		return
	}
	if acc.Primary {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, errors.New("主账号请在系统设置中退出登录"))
		return
	}
	acc.Online = false
	acc.LastError = ""
	acc.CheckedAt = time.Now().Unix()
	acc.UpdatedAt = time.Now().Unix()
	if err := s.saveTelegramAccountsLocked(r.Context()); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	namespace := acc.Namespace
	s.mu.Unlock()
	if err := s.rebindTelegramPool(r.Context()); err != nil {
		s.audit("telegram_accounts", err)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	_ = s.api.Logout(ctx, namespace)
	cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) refreshTelegramAccounts(w http.ResponseWriter, r *http.Request) {
	s.probeExtraTelegramAccounts(r.Context())
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) rebindTelegramAccounts(w http.ResponseWriter, r *http.Request) {
	if err := s.rebindTelegramPool(r.Context()); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) updateTelegramPool(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decode(r, &in); err != nil || in.Enabled == nil {
		fail(w, http.StatusBadRequest, errors.New("缺少多账号轮换开关"))
		return
	}
	s.mu.Lock()
	if s.flow != nil {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errBusy)
		return
	}
	if err := s.saveTelegramPoolEnabledLocked(r.Context(), *in.Enabled); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.telegramPoolEnabled = *in.Enabled
	s.mu.Unlock()
	if err := s.rebindTelegramPool(r.Context()); err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}
