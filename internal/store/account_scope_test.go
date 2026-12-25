package store

import "testing"

func TestAccountScopedQueries(t *testing.T) {
	s := openTest(t)
	check(t, s.Migrate())

	first := source(t, s, "channel:1")
	check(t, s.Write(ctx, func(tx *Tx) error {
		return tx.SaveAccountDialog(Dialog{AccountID: 1, PeerKey: "channel:1", Title: "一号对话"})
	}))
	check(t, s.Write(ctx, func(tx *Tx) error {
		return tx.SaveAccountDialog(Dialog{AccountID: 2, PeerKey: "channel:2", Title: "二号对话"})
	}))
	if _, err := s.EnqueueOrRetryTx(ctx, EnqueueRequest{Task: first}); err != nil {
		t.Fatal(err)
	}

	second := Source{AccountID: 2, PeerKey: "channel:2", PeerType: "channel", RawPeerID: 2, Enabled: true}
	check(t, s.Write(ctx, func(tx *Tx) error { return tx.SaveSource(&second) }))
	if _, err := s.EnqueueOrRetryTx(ctx, EnqueueRequest{Task: Task{AccountID: 2, SourceID: second.ID, PeerKey: "channel:2", MsgID: 101, TGFileUniqueID: "4:2"}}); err != nil {
		t.Fatal(err)
	}

	sources1, err := s.SourcesForAccount(1)
	if err != nil || len(sources1) != 1 || sources1[0].AccountID != 1 {
		t.Fatalf("account 1 sources: %v %v", sources1, err)
	}
	sources2, err := s.SourcesForAccount(2)
	if err != nil || len(sources2) != 1 || sources2[0].AccountID != 2 {
		t.Fatalf("account 2 sources: %v %v", sources2, err)
	}
	counts1, err := s.TaskCountsForAccount(1)
	if err != nil || counts1["pending"] != 1 {
		t.Fatalf("account 1 task counts: %v %v", counts1, err)
	}
	counts2, err := s.TaskCountsForAccount(2)
	if err != nil || counts2["pending"] != 1 {
		t.Fatalf("account 2 task counts: %v %v", counts2, err)
	}
	dialogs1, total1, err := s.SearchAccountDialogs(1, "一号", 10, 0)
	if err != nil || len(dialogs1) != 1 || total1 != 1 || dialogs1[0].Title != "一号对话" {
		t.Fatalf("account 1 dialogs: %v %d %v", dialogs1, total1, err)
	}
	dialogs2, total2, err := s.SearchAccountDialogs(2, "一号", 10, 0)
	if err != nil || len(dialogs2) != 0 || total2 != 0 {
		t.Fatalf("account 2 leaked account 1 dialog: %v %d %v", dialogs2, total2, err)
	}
	if _, err := s.AccountDialogs(1); err != nil {
		t.Fatal(err)
	}
	if n, err := s.AccountDialogsCount(2); err != nil || n != 1 {
		t.Fatalf("account 2 dialog count: %d %v", n, err)
	}
}
