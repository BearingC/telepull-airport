package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tg-fnos-dl/tg-fnos-dl/internal/store"
)

type telegramAccountListResponse struct {
	Items           []telegramAccountView `json:"items"`
	ActiveAccountID string                `json:"active_account_id"`
	ActiveOnline    bool                  `json:"active_online"`
	ActivePrimary   bool                  `json:"active_primary"`
}

func (f *fixture) telegramAccounts() telegramAccountListResponse {
	f.Helper()
	var out telegramAccountListResponse
	if err := json.Unmarshal([]byte(f.request("GET", "telegram/accounts", "", 200)), &out); err != nil {
		f.Fatal(err)
	}
	return out
}

func (f *fixture) waitTelegramAccounts(check func(telegramAccountListResponse) bool) telegramAccountListResponse {
	f.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last telegramAccountListResponse
	for time.Now().Before(deadline) {
		last = f.telegramAccounts()
		if check(last) {
			return last
		}
		time.Sleep(30 * time.Millisecond)
	}
	f.Fatalf("Telegram 账号工作区状态未在超时前就绪: %+v", last.Items)
	return last
}

func findTelegramAccount(items []telegramAccountView, id string) *telegramAccountView {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func seedWorkspaceData(t *testing.T, f *fixture, accountID, peerID int64, title string) {
	t.Helper()
	source := store.Source{
		AccountID: accountID, PeerKey: fmt.Sprintf("channel:%d", peerID), PeerType: "channel", RawPeerID: peerID,
		TDLChatArg: fmt.Sprintf("%d", peerID), Title: title, Enabled: true, PollIntervalSec: 60,
	}
	if err := f.db.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SaveSource(&source)
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Write(context.Background(), func(tx *store.Tx) error {
		return tx.SaveAccountDialog(store.Dialog{
			AccountID: accountID, PeerKey: source.PeerKey, PeerType: "channel", RawPeerID: peerID,
			TDLChatArg: source.TDLChatArg, Title: title + "对话",
		})
	}); err != nil {
		t.Fatal(err)
	}
	var taskID int64
	if err := f.db.Write(context.Background(), func(tx *store.Tx) error {
		var e error
		taskID, e = tx.EnqueueOrRetryTx(store.EnqueueRequest{Task: store.Task{
			AccountID: accountID, SourceID: source.ID, PeerKey: source.PeerKey, MsgID: 1,
			TGFileUniqueID: fmt.Sprintf("4:%d", accountID), FileName: title + ".mp4", FileSize: 1024,
		}})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Write(context.Background(), func(tx *store.Tx) error {
		return tx.Pause(store.Fence{ID: taskID}, "user")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTelegramWorkspaceSwitchAndIsolation(t *testing.T) {
	f := newFixture(t, "development")
	f.setup()
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool { return r.ActiveOnline })

	var created telegramAccountView
	if err := json.Unmarshal([]byte(f.request("POST", "telegram/accounts", `{"name":"独立账号"}`, 200)), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || !isPoolTelegramNamespace(created.Namespace) || created.Primary || created.Active {
		t.Fatalf("新账号字段异常: %+v", created)
	}
	f.request("POST", "telegram/accounts", `{"name":"独立账号"}`, 409)
	f.request("POST", "telegram/accounts", `{"name":""}`, 400)

	// 新建账号默认不是当前工作区，切换到它后才进入其独立登录界面。
	var list telegramAccountListResponse
	if err := json.Unmarshal([]byte(f.request("POST", "telegram/accounts/"+created.ID+"/switch", `{}`, 200)), &list); err != nil {
		t.Fatal(err)
	}
	if list.ActiveAccountID != created.ID || list.ActiveOnline || list.ActivePrimary {
		t.Fatalf("切换后工作区状态异常: %+v", list)
	}
	if acc := findTelegramAccount(list.Items, created.ID); acc == nil || !acc.Active || acc.Online {
		t.Fatalf("切换后账号视图异常: %+v", acc)
	}
	restored := &Server{cfg: f.cfg, db: f.db, api: f.mock}
	if err := restored.loadSettings(); err != nil {
		t.Fatal(err)
	}
	if restored.activeAccountID != created.ID {
		t.Fatalf("活动账号未持久化: %q", restored.activeAccountID)
	}
	// 当前工作区是独立账号，切换到其他命名空间的登录必须被拒绝。
	f.request("POST", "telegram/login/qr", `{"namespace":"download"}`, 400)

	f.mock.Accounts[created.Namespace] = 43
	f.request("POST", "telegram/login/qr", `{}`, 200)
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool {
		acc := findTelegramAccount(r.Items, created.ID)
		return acc != nil && acc.Active && acc.Online && acc.UserID == 43 && r.ActiveOnline
	})
	f.mu.RLock()
	activeUserID := f.sessions.UserID()
	f.mu.RUnlock()
	if activeUserID != 43 {
		t.Fatalf("切换后仍运行旧工作区: %d", activeUserID)
	}

	// 在工作区隔离下创建两个账号各自的数据。
	seedWorkspaceData(t, f, 42, 1, "主账号私有源")
	seedWorkspaceData(t, f, 43, 2, "独立账号私有源")
	list = f.telegramAccounts()
	if acc := findTelegramAccount(list.Items, created.ID); acc == nil || acc.Sources != 1 || acc.ActiveTasks != 1 {
		t.Fatalf("独立账号数据统计异常: %+v", acc)
	}
	if acc := findTelegramAccount(list.Items, "primary"); acc == nil || acc.Sources != 1 || acc.ActiveTasks != 1 {
		t.Fatalf("默认账号数据统计异常: %+v", acc)
	}

	sources := f.request("GET", "sources", "", 200)
	if !containsAll(sources, "独立账号私有源") || containsAll(sources, "主账号私有源") {
		t.Fatalf("独立账号看到了主账号的订阅源: %s", sources)
	}
	tasks := f.request("GET", "tasks?scope=active&page_size=100", "", 200)
	if !containsAll(tasks, "独立账号私有源.mp4") || containsAll(tasks, "主账号私有源.mp4") {
		t.Fatalf("独立账号看到了主账号的任务: %s", tasks)
	}
	dialogs := f.request("GET", "telegram/dialogs", "", 200)
	if !containsAll(dialogs, "独立账号私有源对话") || containsAll(dialogs, "主账号私有源对话") {
		t.Fatalf("独立账号看到了主账号的对话缓存: %s", dialogs)
	}

	f.request("POST", "telegram/logout", `{}`, 200)
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool {
		acc := findTelegramAccount(r.Items, created.ID)
		return acc != nil && !acc.Online && r.ActiveAccountID == created.ID
	})
	f.mock.Accounts[created.Namespace] = 43
	f.request("POST", "telegram/login/qr", `{}`, 200)
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool {
		acc := findTelegramAccount(r.Items, created.ID)
		return acc != nil && acc.Online
	})

	// 当前账号不能删除；切回默认账号后再删除。
	f.request("DELETE", "telegram/accounts/"+created.ID, `{}`, 409)
	if err := json.Unmarshal([]byte(f.request("POST", "telegram/accounts/primary/switch", `{}`, 200)), &list); err != nil {
		t.Fatal(err)
	}
	if list.ActiveAccountID != "primary" || !list.ActivePrimary || !list.ActiveOnline {
		t.Fatalf("切回默认账号失败: %+v", list)
	}
	f.mu.RLock()
	activeUserID = f.sessions.UserID()
	f.mu.RUnlock()
	if activeUserID != 42 {
		t.Fatalf("切回默认账号后仍运行其他工作区: %d", activeUserID)
	}
	sources = f.request("GET", "sources", "", 200)
	if !containsAll(sources, "主账号私有源") || containsAll(sources, "独立账号私有源") {
		t.Fatalf("切回默认账号后订阅源未隔离: %s", sources)
	}
	tasks = f.request("GET", "tasks?scope=active&page_size=100", "", 200)
	if !containsAll(tasks, "主账号私有源.mp4") || containsAll(tasks, "独立账号私有源.mp4") {
		t.Fatalf("切回默认账号后任务未隔离: %s", tasks)
	}
	dialogs = f.request("GET", "telegram/dialogs", "", 200)
	if !containsAll(dialogs, "主账号私有源对话") || containsAll(dialogs, "独立账号私有源对话") {
		t.Fatalf("切回默认账号后对话缓存未隔离: %s", dialogs)
	}
	f.request("DELETE", "telegram/accounts/primary", `{}`, 400)
	f.request("DELETE", "telegram/accounts/"+created.ID, `{}`, 200)
	if acc := findTelegramAccount(f.telegramAccounts().Items, created.ID); acc != nil {
		t.Fatalf("删除后账号仍存在: %+v", acc)
	}
}

func containsAll(text, want string) bool {
	return strings.Contains(text, want)
}
