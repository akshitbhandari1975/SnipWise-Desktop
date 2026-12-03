package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// SyncRunItem is a local-only description of a clip or folder transferred by
// one sync run. No item title is sent to the SnipWise control plane.
type SyncRunItem struct {
	Direction  string `json:"direction"`
	EntityKind string `json:"entityKind"`
	EntityID   string `json:"entityId"`
	Title      string `json:"title"`
}

type SyncRunDetail struct {
	Scope             SyncScope
	Prepared          int
	UploadedOps       int
	DownloadedOps     int
	UploadedClips     int
	DownloadedClips   int
	UploadedFolders   int
	DownloadedFolders int
	Items             []SyncRunItem
}

type SyncRun struct {
	ID                int64  `json:"id"`
	FinishedAt        string `json:"finishedAt"`
	ScopeKind         string `json:"scopeKind"`
	ScopeName         string `json:"scopeName"`
	Outcome           string `json:"outcome"`
	Prepared          int    `json:"prepared"`
	UploadedOps       int    `json:"uploadedOps"`
	DownloadedOps     int    `json:"downloadedOps"`
	UploadedClips     int    `json:"uploadedClips"`
	DownloadedClips   int    `json:"downloadedClips"`
	UploadedFolders   int    `json:"uploadedFolders"`
	DownloadedFolders int    `json:"downloadedFolders"`
	Error             string `json:"error"`
}

type SyncBacklog struct {
	Clips   int `json:"clips"`
	Folders int `json:"folders"`
}

type SyncPendingItem struct {
	EntityKind string `json:"entityKind"`
	EntityID   string `json:"entityId"`
	Title      string `json:"title"`
}

func (s *Store) scopeDescription(ctx context.Context, scope SyncScope) (string, string) {
	if scope.Snip != nil {
		var title string
		if s.db.QueryRowContext(ctx, `SELECT title FROM snips WHERE id=?`, scope.Snip.String()).Scan(&title) == nil {
			return "clip", title
		}
		return "clip", "Selected clip"
	}
	if scope.Folder != nil {
		var name string
		if s.db.QueryRowContext(ctx, `SELECT name FROM folders WHERE id=?`, scope.Folder.String()).Scan(&name) == nil {
			return "folder", name
		}
		return "folder", "Selected folder"
	}
	return "library", "Entire library"
}

// RecordSyncRunDetail saves the outcome and its itemized history in one local
// transaction. A partial failure still records clips that were committed.
func (s *Store) RecordSyncRunDetail(ctx context.Context, at time.Time, detail SyncRunDetail, runErr error) error {
	kind, name := s.scopeDescription(ctx, detail.Scope)
	message, outcome := "", "completed"
	if runErr != nil {
		outcome = "failed"
		message = runErr.Error()
		if len(message) > 300 {
			message = message[:300]
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackSyncTx(tx)
	result, err := tx.ExecContext(ctx, `INSERT INTO sync_runs(finished_at_ms,scope_kind,scope_name,outcome,prepared,uploaded_ops,downloaded_ops,uploaded_clips,downloaded_clips,uploaded_folders,downloaded_folders,error)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, at.UTC().UnixMilli(), kind, name, outcome, detail.Prepared, detail.UploadedOps, detail.DownloadedOps, detail.UploadedClips, detail.DownloadedClips, detail.UploadedFolders, detail.DownloadedFolders, message)
	if err != nil {
		return err
	}
	runID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	for _, item := range detail.Items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_run_items(run_id,direction,entity_kind,entity_id,title) VALUES(?,?,?,?,?)
			ON CONFLICT(run_id,direction,entity_kind,entity_id) DO UPDATE SET title=excluded.title`, runID, item.Direction, item.EntityKind, item.EntityID, item.Title); err != nil {
			return err
		}
	}
	if runErr == nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_meta(key,value) VALUES('last_sync_at',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, at.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sync_meta(key,value) VALUES('last_sync_error',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, message); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListSyncRuns(ctx context.Context, limit int) ([]SyncRun, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,finished_at_ms,scope_kind,scope_name,outcome,prepared,uploaded_ops,downloaded_ops,uploaded_clips,downloaded_clips,uploaded_folders,downloaded_folders,error FROM sync_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]SyncRun, 0)
	for rows.Next() {
		var run SyncRun
		var finished int64
		if err := rows.Scan(&run.ID, &finished, &run.ScopeKind, &run.ScopeName, &run.Outcome, &run.Prepared, &run.UploadedOps, &run.DownloadedOps, &run.UploadedClips, &run.DownloadedClips, &run.UploadedFolders, &run.DownloadedFolders, &run.Error); err != nil {
			return nil, err
		}
		run.FinishedAt = time.UnixMilli(finished).UTC().Format(time.RFC3339)
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (s *Store) ListSyncRunItems(ctx context.Context, runID int64, offset, limit int) ([]SyncRunItem, error) {
	if runID <= 0 || offset < 0 {
		return nil, errors.New("store: invalid sync history position")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM sync_runs WHERE id=?`, runID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT direction,entity_kind,entity_id,title FROM sync_run_items WHERE run_id=? ORDER BY direction,entity_kind,title,entity_id LIMIT ? OFFSET ?`, runID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SyncRunItem, 0)
	for rows.Next() {
		var item SyncRunItem
		if err := rows.Scan(&item.Direction, &item.EntityKind, &item.EntityID, &item.Title); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// SyncBacklog counts distinct local clips and folders still awaiting upload.
// It includes durable queued ops and changes made since the last preparation.
// This scan runs only when the user opens sync history, never on capture.
func (s *Store) SyncBacklog(ctx context.Context) (SyncBacklog, error) {
	backlog, _, err := s.SyncBacklogPage(ctx, 0, 0)
	return backlog, err
}

// SyncBacklogPage returns the count and one page of pending clip/folder names.
// The page is local-only and ordered by entity ID, so it is stable until the
// library changes. A zero limit reads only the counts.
func (s *Store) SyncBacklogPage(ctx context.Context, offset, limit int) (SyncBacklog, []SyncPendingItem, error) {
	var backlog SyncBacklog
	if offset < 0 || limit < 0 || limit > 100 {
		return backlog, nil, errors.New("store: invalid pending sync position")
	}
	items := make([]SyncPendingItem, 0)
	position := 0
	appendPending := func(kind string, id uuid.UUID, title string) {
		if limit > 0 && position >= offset && len(items) < limit {
			items = append(items, SyncPendingItem{EntityKind: kind, EntityID: id.String(), Title: title})
		}
		position++
	}
	queued := make(map[uuid.UUID]bool)
	rows, err := s.db.QueryContext(ctx, `SELECT entity_id FROM sync_ops WHERE published=0`)
	if err != nil {
		return backlog, nil, err
	}
	for rows.Next() {
		var rawID string
		if err := rows.Scan(&rawID); err != nil {
			rows.Close()
			return backlog, nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			rows.Close()
			return backlog, nil, err
		}
		queued[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return backlog, nil, err
	}
	rows.Close()
	observed := make(map[uuid.UUID]string)
	rows, err = s.db.QueryContext(ctx, `SELECT entity_id,fingerprint FROM sync_observed`)
	if err != nil {
		return backlog, nil, err
	}
	for rows.Next() {
		var rawID, fingerprint string
		if err := rows.Scan(&rawID, &fingerprint); err != nil {
			rows.Close()
			return backlog, nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			rows.Close()
			return backlog, nil, err
		}
		observed[id] = fingerprint
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return backlog, nil, err
	}
	rows.Close()
	folders, err := s.allFolders(ctx)
	if err != nil {
		return backlog, nil, err
	}
	for _, folder := range folders {
		fingerprint, err := syncFingerprint(folder)
		if err != nil {
			return backlog, nil, err
		}
		if queued[folder.ID] || observed[folder.ID] != fingerprint {
			backlog.Folders++
			title := folder.Name
			if folder.Deleted {
				title = "Deleted folder"
			}
			appendPending("folder", folder.ID, title)
		}
	}
	snips, err := s.allSnips(ctx)
	if err != nil {
		return backlog, nil, err
	}
	labels, err := s.allLabels(ctx)
	if err != nil {
		return backlog, nil, err
	}
	for _, snip := range snips {
		value := labels[snip.ID]
		if value == nil {
			value = []string{}
		}
		fingerprint, err := syncFingerprint(snipSyncSnapshot{Snip: snip, Labels: value})
		if err != nil {
			return backlog, nil, err
		}
		if queued[snip.ID] || observed[snip.ID] != fingerprint {
			backlog.Clips++
			title := snip.Title
			if snip.Deleted {
				title = "Deleted clip"
			}
			appendPending("clip", snip.ID, title)
		}
	}
	return backlog, items, nil
}
