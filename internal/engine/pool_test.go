package engine_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/tg-fnos-dl/tg-fnos-dl/internal/engine"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/engine/mock"
	"github.com/tg-fnos-dl/tg-fnos-dl/internal/store"
)

const poolNamespace = "acct_1111111111111111"

func TestAccountSessionsUseOwnNamespace(t *testing.T) {
	m := mock.New()
	m.Accounts[poolNamespace] = 43
	s, err := engine.NewAccountSessions(context.Background(), m, poolNamespace, 43)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserID() != 43 || s.ControlNamespace() != poolNamespace || s.DownloadNamespace() != poolNamespace {
		t.Fatalf("account sessions wrong: user=%d control=%s download=%s", s.UserID(), s.ControlNamespace(), s.DownloadNamespace())
	}
	var called string
	m.ExportHook = func(_ context.Context, ns string, _ engine.ExportRequest) (engine.ExportResult, error) {
		called = ns
		return engine.ExportResult{DialogID: 1}, nil
	}
	if _, err := s.Export(context.Background(), engine.Interactive, engine.ExportRequest{PeerKey: "channel:1"}); err != nil {
		t.Fatal(err)
	}
	if called != poolNamespace {
		t.Fatalf("account session used namespace %q", called)
	}
	if _, err := engine.NewAccountSessions(context.Background(), m, poolNamespace, 44); err == nil {
		t.Fatal("account session accepted mismatched user ID")
	}
}

func TestSessionsPoolIncludesExtraAccounts(t *testing.T) {
	m := mock.New()
	m.Accounts[poolNamespace] = 43
	s, err := engine.NewSessionsWithPool(context.Background(), m, false, []engine.DownloadPoolAccount{
		{ID: "extra", Namespace: poolNamespace, UserID: 43},
		{ID: "offline", Namespace: "acct_2222222222222222", UserID: 44},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := s.DownloadPoolNamespaces()
	want := []string{"control", poolNamespace}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pool = %v, want %v", got, want)
	}
}

func TestExportFallsBackWhenPrimaryFloods(t *testing.T) {
	m := mock.New()
	m.Accounts[poolNamespace] = 43
	var calls []string
	m.ExportHook = func(_ context.Context, ns string, _ engine.ExportRequest) (engine.ExportResult, error) {
		calls = append(calls, ns)
		if ns == "control" {
			return engine.ExportResult{}, &engine.FloodWaitError{Wait: time.Minute}
		}
		return engine.ExportResult{DialogID: 1}, nil
	}
	s, err := engine.NewSessionsWithPool(context.Background(), m, false, []engine.DownloadPoolAccount{
		{ID: "extra", Namespace: poolNamespace, UserID: 43},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Export(context.Background(), engine.Poll, engine.ExportRequest{PeerKey: "channel:1"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"control", poolNamespace}) {
		t.Fatalf("export calls = %v", calls)
	}
}

func TestDownloadFallsBackWhenPrimaryFloods(t *testing.T) {
	m := mock.New()
	m.Accounts[poolNamespace] = 43
	var calls []string
	m.DownloadHook = func(_ context.Context, ns string, _ engine.DownloadBatchRequest, _ func(engine.TaskProgress)) (engine.DownloadBatchResult, error) {
		calls = append(calls, ns)
		if ns == "control" {
			return engine.DownloadBatchResult{}, &engine.FloodWaitError{Wait: time.Minute}
		}
		return engine.DownloadBatchResult{CompletedTaskIDs: []int64{1}}, nil
	}
	s, err := engine.NewSessionsWithPool(context.Background(), m, false, []engine.DownloadPoolAccount{
		{ID: "extra", Namespace: poolNamespace, UserID: 43},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := engine.DownloadBatchRequest{Limit: 1, Threads: 1, Items: []engine.DownloadItem{{Task: store.Task{ID: 1, AccountID: 42}}}}
	if _, err := s.DownloadBatch(context.Background(), req, nil); err == nil {
		t.Fatal("expected primary flood wait")
	}
	res, err := s.DownloadBatch(context.Background(), req, nil)
	if err != nil || !reflect.DeepEqual(res.CompletedTaskIDs, []int64{1}) {
		t.Fatalf("fallback download failed: %v %v", res, err)
	}
	if !reflect.DeepEqual(calls, []string{"control", poolNamespace}) {
		t.Fatalf("download calls = %v", calls)
	}
}
