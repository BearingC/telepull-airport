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
	activeTelegramAccountKey     = "active_telegram_account_id"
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
	Active      bool `json:"active"`
	LoggingIn   bool `json:"logging_in"`
	Sources     int  `json:"sources"`
	ActiveTasks int  `json:"active_tasks"`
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
				acc.Name = "账号"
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
	for i := range accounts {
		if !accounts[i].Enabled {
			accounts[i].Enabled = true
			dirty = true
		}
	}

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
	s.activeAccountID = telegramPrimaryAccountID
	if row, err := s.db.Setting(activeTelegramAccountKey); err == nil {
		id := strings.TrimSpace(row.Value)
		if s.findTelegramAccountByIDLocked(id) != nil {
			s.activeAccountID = id
		}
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

func (s *Server) recordActiveAccountProbeLocked(info engine.AccountInfo) {
	if info.UserID <= 0 {
		return
	}
	acc := s.activeTelegramAccountLocked()
	if acc == nil {
		return
	}
	now := time.Now().Unix()
	acc.UserID = info.UserID
	if info.DisplayName != "" {
		acc.DisplayName = info.DisplayName
	}
	if info.Username != "" {
		acc.Username = info.Username
	}
	if info.IsPremium != nil {
		v := *info.IsPremium
		acc.IsPremium = &v
	}
	if info.PrimaryDC > 0 {
		acc.PrimaryDC = info.PrimaryDC
	}
	acc.Online = true
	acc.LastError = ""
	acc.CheckedAt = now
	acc.UpdatedAt = now
	if s.ctx != nil {
		if err := s.saveTelegramAccountsLocked(s.ctx); err != nil {
			s.audit("telegram_accounts", err)
		}
	}
	if acc.Primary {
		s.recordAccountProbe(info)
	}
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

func (s *Server) activeTelegramAccountLocked() *telegramAccount {
	if acc := s.findTelegramAccountByIDLocked(s.activeAccountID); acc != nil {
		return acc
	}
	return s.primaryTelegramAccountLocked()
}

func (s *Server) activeTelegramAccountByUserIDLocked(userID int64) *telegramAccount {
	for i := range s.telegramAccounts {
		if s.telegramAccounts[i].UserID == userID && s.telegramAccounts[i].UserID != 0 {
			return &s.telegramAccounts[i]
		}
	}
	return nil
}

func (s *Server) activeAccountUserIDLocked() int64 {
	if s.sessions != nil {
		return s.sessions.UserID()
	}
	if acc := s.activeTelegramAccountLocked(); acc != nil {
		return acc.UserID
	}
	return 0
}

func (s *Server) activeAccountNamespaceLocked() string {
	acc := s.activeTelegramAccountLocked()
	if acc == nil || acc.Primary {
		return "control"
	}
	return acc.Namespace
}

func (s *Server) activeAccountIsPrimaryLocked() bool {
	acc := s.activeTelegramAccountLocked()
	return acc == nil || acc.Primary
}

func (s *Server) currentAccountUserID() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeAccountUserIDLocked()
}

func (s *Server) currentAccountNamespace() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeAccountNamespaceLocked()
}

func (s *Server) saveActiveTelegramAccountLocked(ctx context.Context, id string) error {
	return s.db.Write(ctx, func(tx *store.Tx) error {
		return tx.SaveSetting(store.Setting{Key: activeTelegramAccountKey, Value: id})
	})
}

func (s *Server) telegramAccountViewLocked(account *telegramAccount) telegramAccountView {
	view := telegramAccountView{telegramAccount: *account}
	active := s.activeTelegramAccountLocked()
	view.Active = active != nil && active.ID == account.ID
	if account.Primary {
		view.Namespace = "control"
		view.Primary = true
		view.Enabled = true
	}
	if view.Active {
		view.Online = s.sessions != nil
		view.LoggingIn = s.flow != nil && (s.flow.accountID == account.ID || account.Primary && s.flow.accountID == "")
		if s.sessions != nil {
			view.UserID = s.sessions.UserID()
			if account.Primary {
				prof := s.activeStoredProfileLocked(view.UserID)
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
			}
		}
		if !view.Online && s.sessionError != "" {
			view.LastError = s.sessionError
		} else if view.Online {
			view.LastError = ""
		}
	} else {
		view.Online = account.Online
		view.LoggingIn = s.flow != nil && s.flow.accountID == account.ID
	}
	if view.UserID > 0 {
		if n, e := s.db.SourceCountForAccount(view.UserID); e == nil {
			view.Sources = n
		}
		if n, e := s.db.ActiveTaskCountForAccount(view.UserID); e == nil {
			view.ActiveTasks = n
		}
	}
	return view
}

func (s *Server) telegramAccountsResponseLocked() M {
	items := make([]telegramAccountView, 0, len(s.telegramAccounts))
	for i := range s.telegramAccounts {
		items = append(items, s.telegramAccountViewLocked(&s.telegramAccounts[i]))
	}
	active := s.activeTelegramAccountLocked()
	activeID := ""
	if active != nil {
		activeID = active.ID
	}
	primary := s.activeAccountIsPrimaryLocked()
	return M{
		"items":                    items,
		"active_account_id":        activeID,
		"active_online":            s.sessions != nil,
		"active_primary":           primary,
		"active_control_namespace": s.activeAccountNamespaceLocked(),
		"dual_session":             primary && s.dual,
		"primary_online":           s.sessions != nil,
		"primary_dual":             primary && s.dual,
	}
}

func (s *Server) probeTelegramAccounts(ctx context.Context) {
	s.mu.RLock()
	activeID := ""
	if active := s.activeTelegramAccountLocked(); active != nil {
		activeID = active.ID
	}
	loginID := ""
	if s.flow != nil {
		loginID = s.flow.accountID
	}
	accounts := make([]telegramAccount, 0, len(s.telegramAccounts))
	for _, acc := range s.telegramAccounts {
		if acc.ID == activeID || acc.ID == loginID {
			continue
		}
		if !acc.Primary && !isPoolTelegramNamespace(acc.Namespace) {
			continue
		}
		accounts = append(accounts, acc)
	}
	s.mu.RUnlock()
	if len(accounts) == 0 {
		return
	}

	type probeResult struct {
		id   string
		info engine.AccountInfo
		err  error
	}
	results := make(chan probeResult, len(accounts))
	for _, acc := range accounts {
		acc := acc
		go func() {
			probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			info, err := s.api.ProbeAuth(probeCtx, acc.Namespace)
			results <- probeResult{id: acc.ID, info: info, err: err}
		}()
	}
	updates := make([]probeResult, 0, len(accounts))
	for range accounts {
		updates = append(updates, <-results)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	now := time.Now().Unix()
	for _, update := range updates {
		acc := s.findTelegramAccountByIDLocked(update.id)
		if acc == nil {
			continue
		}
		online := update.err == nil && update.info.Online && update.info.UserID > 0
		lastError := ""
		if update.err != nil {
			lastError = redact.RedactString(update.err.Error())
		} else if !online {
			lastError = "会话未登录或已失效"
		} else if acc.UserID > 0 && acc.UserID != update.info.UserID {
			online = false
			lastError = "会话账号与工作区不一致"
		}
		if acc.Online != online {
			acc.Online = online
			changed = true
		}
		if acc.LastError != lastError {
			acc.LastError = lastError
			changed = true
		}
		if online {
			if acc.UserID == 0 {
				acc.UserID = update.info.UserID
				changed = true
			}
			if !acc.Primary {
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
	m.HandleFunc("POST /api/telegram/accounts/refresh", s.refreshTelegramAccounts)
	m.HandleFunc("POST /api/telegram/accounts/{id}/switch", s.switchTelegramAccount)
	m.HandleFunc("POST /api/telegram/accounts/{id}/logout", s.logoutTelegramAccount)
	m.HandleFunc("PUT /api/telegram/accounts/{id}", s.updateTelegramAccount)
	m.HandleFunc("DELETE /api/telegram/accounts/{id}", s.deleteTelegramAccount)
}

func (s *Server) listTelegramAccounts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "1" {
		s.probeTelegramAccounts(r.Context())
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
		fail(w, http.StatusConflict, errors.New("账号数量已达上限"))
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
	respond(w, s.telegramAccountViewLocked(&s.telegramAccounts[len(s.telegramAccounts)-1]), nil)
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
	acc.UpdatedAt = time.Now().Unix()
	if err := s.saveTelegramAccountsLocked(r.Context()); err != nil {
		s.mu.Unlock()
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.mu.Unlock()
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
		fail(w, http.StatusBadRequest, errors.New("默认账号不能删除；请在系统设置中退出登录"))
		return
	}
	if active := s.activeTelegramAccountLocked(); active != nil && active.ID == s.telegramAccounts[index].ID {
		s.mu.Unlock()
		fail(w, http.StatusConflict, errors.New("请先切换到其他账号，再删除当前工作区"))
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
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	_ = s.api.Logout(ctx, ns)
	cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) switchActiveTelegramAccount(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flow != nil {
		return errBusy
	}
	acc := s.findTelegramAccountByIDLocked(id)
	if acc == nil {
		return errors.New("账号不存在")
	}
	if s.bindCancel != nil {
		s.bindCancel()
	}
	if err := s.saveActiveTelegramAccountLocked(ctx, acc.ID); err != nil {
		return err
	}
	s.stopWorkers()
	s.configure(nil)
	s.activeAccountID = acc.ID
	_ = s.bind()
	return nil
}

func (s *Server) switchTelegramAccount(w http.ResponseWriter, r *http.Request) {
	if err := s.switchActiveTelegramAccount(r.Context(), r.PathValue("id")); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errBusy) {
			status = http.StatusConflict
		} else if err.Error() == "账号不存在" {
			status = http.StatusNotFound
		}
		fail(w, status, err)
		return
	}
	s.hub.broadcast("account_switched", M{"account_id": r.PathValue("id")})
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
	active := s.activeTelegramAccountLocked()
	isActive := active != nil && active.ID == acc.ID
	if isActive {
		s.stopWorkers()
		s.configure(nil)
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	_ = s.api.Logout(ctx, namespace)
	cancel()
	if isActive {
		s.mu.Lock()
		_ = s.bind()
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}

func (s *Server) refreshTelegramAccounts(w http.ResponseWriter, r *http.Request) {
	s.probeTelegramAccounts(r.Context())
	s.mu.Lock()
	defer s.mu.Unlock()
	respond(w, s.telegramAccountsResponseLocked(), nil)
}
