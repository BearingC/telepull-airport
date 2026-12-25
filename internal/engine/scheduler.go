package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

type Kind int

const (
	Interactive Kind = iota
	Login
	Poll
	Scan
	Download
)

type FloodWaitError struct{ Wait time.Duration }

func (e *FloodWaitError) Error() string { return fmt.Sprintf("FLOOD_WAIT %s", e.Wait) }

type waiter struct {
	kind  Kind
	ready chan error
}

// Scheduler 的零值可直接使用。每个命名空间只运行一个调用，排队不占用调用本身的超时预算。
type Scheduler struct {
	mu       sync.Mutex
	queue    []*waiter
	busy     bool
	burst    int
	lastPoll bool
	lastBulk Kind
	until    time.Time
}

func (s *Scheduler) BackoffUntil() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.until }

func (s *Scheduler) dispatch() {
	if s.busy || len(s.queue) == 0 {
		return
	}
	if wait := time.Until(s.until); wait > 0 {
		for _, w := range s.queue {
			w.ready <- &FloodWaitError{Wait: wait}
		}
		s.queue = nil
		return
	}
	high, poll, bulk := -1, -1, -1
	for i, w := range s.queue {
		switch w.kind {
		case Interactive, Login:
			if high < 0 {
				high = i
			}
		case Poll:
			if poll < 0 {
				poll = i
			}
		default:
			if bulk < 0 || s.queue[bulk].kind == s.lastBulk && w.kind != s.lastBulk {
				bulk = i
			}
		}
	}
	i := high
	switch {
	case high >= 0 && (s.burst < 2 || poll < 0 && bulk < 0):
		s.burst++
	case poll >= 0 && (!s.lastPoll || bulk < 0):
		i = poll
		s.burst = 0
		s.lastPoll = true
	default:
		i = bulk
		s.burst = 0
		s.lastPoll = false
		s.lastBulk = s.queue[i].kind
	}
	w := s.queue[i]
	s.queue = slices.Delete(s.queue, i, i+1)
	s.busy = true
	w.ready <- nil
}

func (s *Scheduler) Do(ctx context.Context, k Kind, fn func(context.Context) error) (err error) {
	if k < Interactive || k > Download {
		return errors.New("调度类型无效")
	}
	w := &waiter{k, make(chan error, 1)}
	s.mu.Lock()
	s.queue = append(s.queue, w)
	s.dispatch()
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		if i := slices.Index(s.queue, w); i >= 0 {
			s.queue = slices.Delete(s.queue, i, i+1)
		} else if <-w.ready == nil {
			s.busy = false
			s.dispatch()
		}
		s.mu.Unlock()
		return ctx.Err()
	case err = <-w.ready:
		if err != nil {
			return err
		}
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		var flood *FloodWaitError
		if errors.As(err, &flood) {
			s.until = time.Now().Add(flood.Wait)
		}
		s.busy = false
		s.dispatch()
	}()
	if k != Download {
		d := [...]time.Duration{60, 180, 120, 120}[k] * time.Second
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return fn(ctx)
}

// DownloadPoolAccount 是账号池中额外授权的会话。它们只用于批量导出和下载，
// 不承担对话列表、资料和登录等主账号控制面操作。
type DownloadPoolAccount struct {
	ID        string
	Namespace string
	UserID    int64
}

type workSlot struct {
	ns           string
	scheduler    *Scheduler
	primary      bool
	accountID    string
	offlineUntil time.Time
}

// Sessions 仅在主账号在线时建立；额外下载池账号必须与主账号属于同一工作账号组，
// 但可以各自属于不同的 Telegram 账号，用来在限流或单账号故障时接替导出和下载。
type Sessions struct {
	api               TelegramEngine
	control, download *Scheduler
	controlNS         string
	downloadNS        string
	userID            int64
	account           AccountInfo
	exportSlots       []*workSlot
	downloadSlots     []*workSlot
	slotMu            sync.Mutex
}

func NewSessions(ctx context.Context, api TelegramEngine, dual bool) (*Sessions, error) {
	return NewSessionsWithPool(ctx, api, dual, nil)
}

// NewAccountSessions binds one standalone account namespace. It is used by the
// independent-workspace mode where every account has its own control and
// download namespace instead of a shared primary control plane.
func NewAccountSessions(ctx context.Context, api TelegramEngine, ns string, expectedUserID int64) (*Sessions, error) {
	return newSessions(ctx, api, ns, false, expectedUserID, nil)
}

// NewSessionsWithPool 额外探测下载池账号。任一备用账号探测失败只被忽略，
// 主账号仍按原有规则建立绑定。
func NewSessionsWithPool(ctx context.Context, api TelegramEngine, dual bool, pool []DownloadPoolAccount) (*Sessions, error) {
	return newSessions(ctx, api, "control", dual, 0, pool)
}

func newSessions(ctx context.Context, api TelegramEngine, controlNS string, dual bool, expectedUserID int64, pool []DownloadPoolAccount) (*Sessions, error) {
	c := new(Scheduler)
	s := &Sessions{api: api, control: c, download: c, controlNS: controlNS, downloadNS: controlNS}
	names := []string{controlNS}
	if dual {
		names = append(names, "download")
	}
	for _, ns := range names {
		err := c.Do(ctx, Interactive, func(ctx context.Context) error {
			a, e := api.ProbeAuth(ctx, ns)
			if e != nil {
				return e
			}
			if !a.Online || a.UserID <= 0 {
				return ErrOffline
			}
			if expectedUserID > 0 && s.userID == 0 && a.UserID != expectedUserID {
				return ErrAccountMismatch
			}
			if s.userID != 0 && a.UserID != s.userID {
				return ErrAccountMismatch
			}
			s.userID = a.UserID
			if ns == controlNS {
				s.account = a
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if dual {
		s.download = new(Scheduler)
		s.downloadNS = "download"
	}
	s.exportSlots = []*workSlot{{ns: controlNS, scheduler: s.control, primary: true, accountID: "primary"}}
	s.downloadSlots = []*workSlot{{ns: s.downloadNS, scheduler: s.download, primary: true, accountID: "primary"}}

	// 并发探测备用账号，避免一个离线账号拖慢主账号启动。
	if len(pool) > 0 {
		type probeResult struct {
			account DownloadPoolAccount
			info    AccountInfo
			err     error
		}
		results := make(chan probeResult, len(pool))
		for _, account := range pool {
			if account.Namespace == "" || account.Namespace == controlNS || account.Namespace == "download" {
				results <- probeResult{account: account, err: errors.New("账号池命名空间冲突")}
				continue
			}
			go func(account DownloadPoolAccount) {
				probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				defer cancel()
				info, err := api.ProbeAuth(probeCtx, account.Namespace)
				results <- probeResult{account: account, info: info, err: err}
			}(account)
		}
		seen := make(map[string]bool)
		for range pool {
			result := <-results
			if result.err != nil || !result.info.Online || result.info.UserID <= 0 {
				continue
			}
			if result.account.UserID > 0 && result.account.UserID != result.info.UserID {
				continue
			}
			if seen[result.account.Namespace] {
				continue
			}
			seen[result.account.Namespace] = true
			slot := &workSlot{ns: result.account.Namespace, scheduler: new(Scheduler), accountID: result.account.ID}
			s.exportSlots = append(s.exportSlots, slot)
			s.downloadSlots = append(s.downloadSlots, slot)
		}
	}
	return s, nil
}

func (s *Sessions) DownloadNamespace() string { return s.downloadNS }

func (s *Sessions) ControlNamespace() string { return s.controlNS }

func (s *Sessions) UserID() int64 { return s.userID }

func (s *Sessions) Account() AccountInfo { return s.account }

func (s *Sessions) BackoffUntil() time.Time {
	t := s.control.BackoffUntil()
	if d := s.download.BackoffUntil(); d.After(t) {
		return d
	}
	return t
}

// DownloadPoolNamespaces 返回当前下载池实际包含的命名空间（含主下载槽位）。
func (s *Sessions) DownloadPoolNamespaces() []string {
	s.slotMu.Lock()
	defer s.slotMu.Unlock()
	names := make([]string, 0, len(s.downloadSlots))
	for _, slot := range s.downloadSlots {
		names = append(names, slot.ns)
	}
	return names
}

func (s *Sessions) Control(ctx context.Context, k Kind, fn func(context.Context, TelegramEngine, string) error) error {
	return s.control.Do(ctx, k, func(ctx context.Context) error { return fn(ctx, s.api, s.controlNS) })
}

func slotReady(slot *workSlot, now time.Time) bool {
	return !slot.offlineUntil.After(now) && !slot.scheduler.BackoffUntil().After(now)
}

func slotReadyAt(slot *workSlot, now time.Time) time.Time {
	at := slot.offlineUntil
	if b := slot.scheduler.BackoffUntil(); b.After(at) {
		at = b
	}
	if at.Before(now) {
		return now
	}
	return at
}

func (s *Sessions) markSlotOffline(slot *workSlot, until time.Time) {
	s.slotMu.Lock()
	defer s.slotMu.Unlock()
	if until.After(slot.offlineUntil) {
		slot.offlineUntil = until
	}
}

// pickSlot 优先主账号；主账号处于限流或离线冷却时使用备用账号。
// tried 用于一次调用内不重复尝试同一槽位。
func (s *Sessions) pickSlot(slots []*workSlot, tried map[*workSlot]bool) *workSlot {
	now := time.Now()
	s.slotMu.Lock()
	defer s.slotMu.Unlock()
	for _, slot := range slots {
		if slot.primary && !tried[slot] && slotReady(slot, now) {
			return slot
		}
	}
	for _, slot := range slots {
		if !slot.primary && !tried[slot] && slotReady(slot, now) {
			return slot
		}
	}
	var best *workSlot
	var bestAt time.Time
	for _, slot := range slots {
		if tried[slot] {
			continue
		}
		at := slotReadyAt(slot, now)
		if best == nil || at.Before(bestAt) {
			best, bestAt = slot, at
		}
	}
	return best
}

func (s *Sessions) Export(ctx context.Context, k Kind, r ExportRequest) (v ExportResult, err error) {
	s.slotMu.Lock()
	slots := append([]*workSlot(nil), s.exportSlots...)
	s.slotMu.Unlock()
	tried := make(map[*workSlot]bool)
	var lastErr error
	for len(tried) < len(slots) {
		slot := s.pickSlot(slots, tried)
		if slot == nil {
			break
		}
		tried[slot] = true
		var result ExportResult
		err = slot.scheduler.Do(ctx, k, func(c context.Context) error {
			var e error
			result, e = s.api.ExportMessages(c, slot.ns, r)
			return e
		})
		if err == nil {
			return result, nil
		}
		lastErr = err
		var flood *FloodWaitError
		switch {
		case errors.Is(err, ErrOffline), errors.Is(err, ErrAccountMismatch):
			s.markSlotOffline(slot, time.Now().Add(30*time.Second))
			if slot.primary {
				return ExportResult{}, err
			}
		case errors.As(err, &flood):
			// 调度器已记录冷却时间；继续尝试其他槽位。
		default:
			if slot.primary {
				return ExportResult{}, err
			}
		}
	}
	if lastErr == nil {
		lastErr = ErrOffline
	}
	return ExportResult{}, lastErr
}

func (s *Sessions) DownloadBatch(ctx context.Context, r DownloadBatchRequest, progress func(TaskProgress)) (v DownloadBatchResult, err error) {
	for _, item := range r.Items {
		if item.Task.AccountID != s.userID {
			return v, ErrAccountMismatch
		}
	}
	s.slotMu.Lock()
	slots := append([]*workSlot(nil), s.downloadSlots...)
	s.slotMu.Unlock()
	tried := make(map[*workSlot]bool)
	var lastErr error
	for len(tried) < len(slots) {
		slot := s.pickSlot(slots, tried)
		if slot == nil {
			break
		}
		tried[slot] = true
		var result DownloadBatchResult
		err = slot.scheduler.Do(ctx, Download, func(c context.Context) error {
			var e error
			result, e = s.api.DownloadBatch(c, slot.ns, r, progress)
			return e
		})
		if err == nil {
			return result, nil
		}
		lastErr = err
		if slot.primary {
			return result, err
		}
		if errors.Is(err, ErrOffline) || errors.Is(err, ErrAccountMismatch) {
			s.markSlotOffline(slot, time.Now().Add(2*time.Minute))
			continue
		}
		return result, err
	}
	if lastErr == nil {
		lastErr = ErrOffline
	}
	return DownloadBatchResult{}, lastErr
}

// StartLogin 返回交互句柄后仍持有该会话的槽位，直至登录进程结束。
func (s *Scheduler) StartLogin(ctx context.Context, start func(context.Context) (LoginSession, error)) (LoginSession, error) {
	ready := make(chan LoginSession, 1)
	done := make(chan error, 1)
	go func() {
		done <- s.Do(ctx, Login, func(ctx context.Context) error {
			session, e := start(ctx)
			if e != nil {
				return e
			}
			ready <- session
			return session.Wait()
		})
	}()
	select {
	case session := <-ready:
		return session, nil
	case e := <-done:
		select {
		case session := <-ready:
			return session, nil
		default:
			return nil, e
		}
	}
}
