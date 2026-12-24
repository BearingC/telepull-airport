package server

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

type telegramAccountListResponse struct {
	Items         []telegramAccountView `json:"items"`
	PoolEnabled   bool                  `json:"pool_enabled"`
	PrimaryOnline bool                  `json:"primary_online"`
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
	f.Fatalf("Telegram 账号池状态未在超时前就绪: %+v", last.Items)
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

func TestTelegramAccountPoolFlow(t *testing.T) {
	f := newFixture(t, "development")
	f.setup()
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool { return r.PrimaryOnline })

	var created telegramAccountView
	if err := json.Unmarshal([]byte(f.request("POST", "telegram/accounts", `{"name":"备用下载账号"}`, 200)), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || !isPoolTelegramNamespace(created.Namespace) || created.Primary {
		t.Fatalf("新账号字段异常: %+v", created)
	}
	f.request("POST", "telegram/accounts", `{"name":"备用下载账号"}`, 409)
	f.request("POST", "telegram/accounts", `{"name":""}`, 400)
	f.request("POST", "telegram/login/qr", `{"namespace":"acct_0000000000000000"}`, 400)

	f.request("POST", "telegram/login/qr", fmt.Sprintf(`{"namespace":%q}`, created.Namespace), 200)
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool {
		acc := findTelegramAccount(r.Items, created.ID)
		return acc != nil && acc.Online && acc.InPool
	})
	// 禁用后应从下载池移除，重新启用后加入。
	disabled := f.request("PUT", "telegram/accounts/"+created.ID, `{"enabled":false}`, 200)
	var list telegramAccountListResponse
	if err := json.Unmarshal([]byte(disabled), &list); err != nil {
		t.Fatal(err)
	}
	if acc := findTelegramAccount(list.Items, created.ID); acc == nil || acc.Enabled || acc.InPool {
		t.Fatalf("禁用账号仍在下载池: %+v", acc)
	}
	enabled := f.request("PUT", "telegram/accounts/"+created.ID, `{"enabled":true}`, 200)
	if err := json.Unmarshal([]byte(enabled), &list); err != nil {
		t.Fatal(err)
	}
	if acc := findTelegramAccount(list.Items, created.ID); acc == nil || !acc.Enabled || !acc.InPool {
		t.Fatalf("重新启用账号未加入下载池: %+v", acc)
	}

	off := f.request("PUT", "telegram/accounts/pool", `{"enabled":false}`, 200)
	if err := json.Unmarshal([]byte(off), &list); err != nil || list.PoolEnabled {
		t.Fatalf("关闭多账号轮换失败: %v %+v", err, list)
	}
	if acc := findTelegramAccount(list.Items, created.ID); acc == nil || acc.InPool {
		t.Fatalf("关闭轮换后备用账号仍显示在池中: %+v", acc)
	}
	f.request("PUT", "telegram/accounts/pool", `{"enabled":true}`, 200)

	f.request("POST", "telegram/accounts/"+created.ID+"/logout", `{}`, 200)
	f.waitTelegramAccounts(func(r telegramAccountListResponse) bool {
		acc := findTelegramAccount(r.Items, created.ID)
		return acc != nil && !acc.Online
	})
	f.request("DELETE", "telegram/accounts/"+created.ID, `{}`, 200)
	if acc := findTelegramAccount(f.telegramAccounts().Items, created.ID); acc != nil {
		t.Fatalf("删除后账号仍存在: %+v", acc)
	}
	f.request("DELETE", "telegram/accounts/primary", `{}`, 400)
}
