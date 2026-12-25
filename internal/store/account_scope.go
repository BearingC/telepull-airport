package store

// Account-scoped reads keep each independent Telegram workspace isolated without
// changing the legacy single-account query helpers used by older callers/tests.

func (r queries) AccountDialog(accountID int64, key string) (Dialog, error) {
	return get[Dialog](r, `SELECT account_id,peer_key,peer_type,raw_peer_id,tdl_chat_arg,title,username,updated_at
	FROM account_dialogs WHERE account_id=? AND peer_key=?`, accountID, key)
}

func (r queries) AccountDialogs(accountID int64) ([]Dialog, error) {
	return list[Dialog](r, `SELECT account_id,peer_key,peer_type,raw_peer_id,tdl_chat_arg,title,username,updated_at
	FROM account_dialogs WHERE account_id=? ORDER BY peer_key`, accountID)
}

func (r queries) AccountDialogsCount(accountID int64) (int, error) {
	return get[int](r, "SELECT count(*) FROM account_dialogs WHERE account_id=?", accountID)
}

func (r queries) SearchAccountDialogs(accountID int64, q string, limit, offset int) ([]Dialog, int, error) {
	const where = ` FROM account_dialogs WHERE account_id=?1 AND instr(lower(title||' '||username||' '||peer_key),lower(?2))>0`
	count, e := get[int](r, "SELECT count(*)"+where, accountID, q)
	if e != nil {
		return nil, 0, e
	}
	rows, e := list[Dialog](r, "SELECT account_id,peer_key,peer_type,raw_peer_id,tdl_chat_arg,title,username,updated_at"+where+
		" ORDER BY peer_type='saved' DESC,title,peer_key LIMIT ?3 OFFSET ?4", accountID, q, limit, offset)
	if rows == nil {
		rows = []Dialog{}
	}
	return rows, count, e
}

func (tx *Tx) SaveAccountDialog(v Dialog) error {
	_, err := tx.db.NamedExec(`INSERT INTO account_dialogs (account_id,peer_key,peer_type,raw_peer_id,tdl_chat_arg,title,username)
	VALUES (:account_id,:peer_key,:peer_type,:raw_peer_id,:tdl_chat_arg,:title,:username)
	ON CONFLICT(account_id,peer_key) DO UPDATE SET
		peer_type=excluded.peer_type,raw_peer_id=excluded.raw_peer_id,
		tdl_chat_arg=excluded.tdl_chat_arg,title=excluded.title,
		username=excluded.username,updated_at=unixepoch()`, v)
	return err
}

func (tx *Tx) DeleteAccountDialog(accountID int64, key string) error {
	return tx.exec("DELETE FROM account_dialogs WHERE account_id=? AND peer_key=?", accountID, key)
}

func (r queries) SourcesForAccount(accountID int64) ([]Source, error) {
	return list[Source](r, "SELECT * FROM sources WHERE account_id=? AND deleted=0 AND is_system=0 ORDER BY id", accountID)
}

func (r queries) AllSourcesForAccount(accountID int64) ([]Source, error) {
	return list[Source](r, "SELECT * FROM sources WHERE account_id=? AND deleted=0 ORDER BY id", accountID)
}

func (r queries) SourceCountForAccount(accountID int64) (int, error) {
	return get[int](r, "SELECT count(*) FROM sources WHERE account_id=? AND deleted=0 AND is_system=0", accountID)
}

func (r queries) TasksForAccount(accountID int64, status string, limit int) ([]Task, error) {
	return list[Task](r, "SELECT * FROM download_tasks WHERE account_id=? AND status=? ORDER BY priority DESC,created_at,id LIMIT ?", accountID, status, limit)
}

func (r queries) TaskCountsForAccount(accountID int64) (map[string]int, error) {
	type counter struct {
		Status string
		N      int
	}
	rows, e := list[counter](r, "SELECT status,count(*) AS n FROM download_tasks WHERE account_id=? GROUP BY status", accountID)
	counts := map[string]int{"pending": 0, "downloading": 0, "moving": 0, "paused": 0, "completed": 0, "cancelled": 0, "failed": 0}
	for _, row := range rows {
		counts[row.Status] = row.N
	}
	return counts, e
}

func (r queries) ActiveTaskCountForAccount(accountID int64) (int, error) {
	return get[int](r, "SELECT count(*) FROM download_tasks WHERE account_id=? AND status IN ('pending','downloading','moving','paused','failed')", accountID)
}

func (r queries) RecentTasksForAccount(accountID int64) ([]Task, error) {
	rows, e := list[Task](r, "SELECT * FROM download_tasks WHERE account_id=? AND status='completed' ORDER BY completed_at DESC,id DESC LIMIT 8", accountID)
	if rows == nil {
		rows = []Task{}
	}
	return rows, e
}

func (r queries) TransfersForAccount(accountID int64) ([]Transfer, error) {
	return list[Transfer](r, "SELECT id,status,downloaded_bytes,file_size FROM download_tasks WHERE account_id=? AND status IN ('downloading','moving')", accountID)
}

func (r queries) DiskPausedForAccount(accountID int64) (int, error) {
	return get[int](r, "SELECT count(*) FROM download_tasks WHERE account_id=? AND status='paused' AND pause_reason IN ('storage_unavailable','disk_low')", accountID)
}

func (r queries) RunnableScansForAccount(accountID int64) ([]ScanJob, error) {
	return list[ScanJob](r, `SELECT j.* FROM scan_jobs j JOIN sources s ON s.id=j.source_id
	WHERE s.account_id=? AND j.status IN ('running','backpressure') ORDER BY j.id`, accountID)
}

func (r queries) AllScansForAccount(accountID int64) ([]ScanJob, error) {
	return list[ScanJob](r, `SELECT j.* FROM scan_jobs j JOIN sources s ON s.id=j.source_id
	WHERE s.account_id=? ORDER BY j.id DESC`, accountID)
}

func (r queries) IndexPageForAccount(accountID int64, search string, limit, offset int) ([]Downloaded, int, error) {
	const where = ` WHERE account_id=?1 AND (instr(lower(final_path),lower(?2))>0 OR instr(lower(peer_key),lower(?2))>0 OR CAST(msg_id AS TEXT)=?2 OR file_sha256=?2)`
	total, err := get[int](r, "SELECT count(*) FROM downloaded_index"+where, accountID, search)
	if err != nil {
		return nil, 0, err
	}
	items, err := list[Downloaded](r, "SELECT * FROM downloaded_index"+where+" ORDER BY id DESC LIMIT ?3 OFFSET ?4", accountID, search, limit, offset)
	return items, total, err
}

func (r queries) IndexAfterForAccount(accountID int64, id int64, limit int) ([]Downloaded, error) {
	return list[Downloaded](r, "SELECT * FROM downloaded_index WHERE account_id=? AND id>? ORDER BY id LIMIT ?", accountID, id, limit)
}
