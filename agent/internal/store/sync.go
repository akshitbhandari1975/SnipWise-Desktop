package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
	syncproto "github.com/snipwise/agent/internal/sync"
	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

// BindSyncVault prevents a local library from being silently uploaded to a
// different signed-in account. Changing the owner requires an explicit export
// and reset flow, never an automatic switch on login.
func (s *Store) BindSyncVault(ctx context.Context, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return errors.New("store: missing sync account")
	}
	var existing string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM sync_meta WHERE key='user_id'`).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = s.db.ExecContext(ctx, `INSERT INTO sync_meta(key,value) VALUES('user_id',?)`, userID.String())
		return err
	}
	if err != nil {
		return err
	}
	if existing != userID.String() {
		return errors.New("this local library is already connected to another SnipWise account")
	}
	return nil
}

func syncFingerprint(value any) (string, error) {
	wire, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(wire)
	return hex.EncodeToString(digest[:]), nil
}

func rollbackSyncTx(tx *sql.Tx) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		slog.Warn("sync transaction rollback failed", slog.Any("err", err))
	}
}

func (s *Store) allFolders(ctx context.Context) ([]snipmodel.Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,parent_id,color,icon,sort_order,deleted,created_at_ms,updated_at_ms FROM folders ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []snipmodel.Folder
	for rows.Next() {
		var f snipmodel.Folder
		var id string
		var parent sql.NullString
		var created, updated int64
		if err := rows.Scan(&id, &f.Name, &parent, &f.Color, &f.Icon, &f.SortOrder, &f.Deleted, &created, &updated); err != nil {
			return nil, err
		}
		f.ID, err = uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		if parent.Valid {
			value, err := uuid.Parse(parent.String)
			if err != nil {
				return nil, err
			}
			f.ParentID = &value
		}
		f.CreatedAt, f.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
		result = append(result, f)
	}
	return result, rows.Err()
}
func (s *Store) allSnips(ctx context.Context) ([]snipmodel.Snip, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,type,title,content,folder_id,content_hash,blob_ref,pinned,favorite,deleted,created_at_ms,updated_at_ms FROM snips ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []snipmodel.Snip
	for rows.Next() {
		value, err := scanSnip(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

type snipSyncSnapshot struct {
	Snip   snipmodel.Snip
	Labels []string
}

func (s *Store) allLabels(ctx context.Context) (map[uuid.UUID][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT snip_id,label FROM snip_labels ORDER BY snip_id,label COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[uuid.UUID][]string)
	for rows.Next() {
		var raw, label string
		if err := rows.Scan(&raw, &label); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, err
		}
		result[id] = append(result[id], label)
	}
	return result, rows.Err()
}

// PrepareSyncOps signs the current local read model into a durable outbox. It
// runs off the capture path; a crash before this scan leaves clips in SQLite
// and the next scan recovers them. folderID nil means the full library.
// SyncScope narrows a sync to one folder or one clip. The zero value is the
// whole library. A clip scope also carries the clip's folder, so the folder
// exists on other devices before the clip lands in it.
type SyncScope struct {
	Folder *uuid.UUID
	Snip   *uuid.UUID
}

func folderDescendants(folders []snipmodel.Folder, root uuid.UUID) map[uuid.UUID]bool {
	selected := map[uuid.UUID]bool{root: true}
	for changed := true; changed; {
		changed = false
		for _, folder := range folders {
			if !selected[folder.ID] && folder.ParentID != nil && selected[*folder.ParentID] {
				selected[folder.ID] = true
				changed = true
			}
		}
	}
	return selected
}

func includeFolderAncestors(selected map[uuid.UUID]bool, folders []snipmodel.Folder) {
	parents := make(map[uuid.UUID]*uuid.UUID, len(folders))
	for _, folder := range folders {
		parents[folder.ID] = folder.ParentID
	}
	for id := range selected {
		seen := map[uuid.UUID]bool{id: true}
		for parent := parents[id]; parent != nil && !seen[*parent]; parent = parents[*parent] {
			selected[*parent] = true
			seen[*parent] = true
		}
	}
}

func (s *Store) PrepareSyncOps(ctx context.Context, deviceID uuid.UUID, private ed25519.PrivateKey, scope SyncScope) (int, error) {
	folderID := scope.Folder
	if deviceID == uuid.Nil || len(private) != ed25519.PrivateKeySize {
		return 0, errors.New("store: invalid sync device")
	}
	folders, err := s.allFolders(ctx)
	if err != nil {
		return 0, err
	}
	snips, err := s.allSnips(ctx)
	if err != nil {
		return 0, err
	}
	labelsBySnip, err := s.allLabels(ctx)
	if err != nil {
		return 0, err
	}
	var snipFolder *uuid.UUID
	if scope.Snip != nil {
		found := false
		for _, snip := range snips {
			if snip.ID == *scope.Snip {
				found, snipFolder = true, snip.FolderID
				break
			}
		}
		if !found {
			return 0, ErrNotFound
		}
	}
	var selectedFolders map[uuid.UUID]bool
	var selectedDescendants map[uuid.UUID]bool
	if folderID != nil {
		selectedDescendants = folderDescendants(folders, *folderID)
		selectedFolders = folderDescendants(folders, *folderID)
		includeFolderAncestors(selectedFolders, folders)
	} else if scope.Snip != nil && snipFolder != nil {
		selectedFolders = map[uuid.UUID]bool{*snipFolder: true}
		includeFolderAncestors(selectedFolders, folders)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollbackSyncTx(tx)
	var max int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(lamport),0) FROM sync_ops`).Scan(&max); err != nil {
		return 0, err
	}
	clock := op.NewClock(deviceID)
	clock.Observe(uint64(max))
	entropy := ulid.Monotonic(rand.Reader, 0)
	count := 0
	appendOp := func(entity uuid.UUID, fingerprint string, kind op.Kind, fields op.Fields, blobRef string, when time.Time, scope *uuid.UUID) error {
		var observed string
		err := tx.QueryRowContext(ctx, `SELECT fingerprint FROM sync_observed WHERE entity_id=?`, entity.String()).Scan(&observed)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if observed == fingerprint {
			return nil
		}
		item := op.New(deviceID, clock, kind, entity, fields, blobRef, when, entropy)
		if err := item.Sign(private); err != nil {
			return err
		}
		var folder any
		if scope != nil {
			folder = scope.String()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_ops(id,device_id,entity_id,folder_id,lamport,wire,published) VALUES(?,?,?,?,?,?,0)`, item.ID.String(), deviceID.String(), entity.String(), folder, item.Lamport, item.CanonicalBytes()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_observed(entity_id,fingerprint) VALUES(?,?) ON CONFLICT(entity_id) DO UPDATE SET fingerprint=excluded.fingerprint`, entity.String(), fingerprint); err != nil {
			return err
		}
		count++
		return nil
	}
	for _, folder := range folders {
		if scope.Snip != nil && snipFolder == nil {
			continue
		}
		if selectedFolders != nil && !selectedFolders[folder.ID] {
			continue
		}
		fingerprint, err := syncFingerprint(folder)
		if err != nil {
			return 0, err
		}
		var old string
		if err := tx.QueryRowContext(ctx, `SELECT fingerprint FROM sync_observed WHERE entity_id=?`, folder.ID.String()).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		kind := op.KindFolderRename
		if old == "" {
			kind = op.KindFolderCreate
		}
		fields := op.Fields{Title: &folder.Name}
		if folder.ParentID != nil {
			fields.FolderID = folder.ParentID
		}
		if folder.Deleted {
			kind = op.KindFolderTrash
			yes := true
			fields = op.Fields{Deleted: &yes}
		}
		if err := appendOp(folder.ID, fingerprint, kind, fields, "", folder.UpdatedAt, &folder.ID); err != nil {
			return 0, err
		}
	}
	for _, snip := range snips {
		if folderID != nil && (snip.FolderID == nil || !selectedDescendants[*snip.FolderID]) {
			continue
		}
		if scope.Snip != nil && snip.ID != *scope.Snip {
			continue
		}
		labels := labelsBySnip[snip.ID]
		if labels == nil {
			labels = []string{}
		}
		fingerprint, err := syncFingerprint(snipSyncSnapshot{Snip: snip, Labels: labels})
		if err != nil {
			return 0, err
		}
		var old string
		if err := tx.QueryRowContext(ctx, `SELECT fingerprint FROM sync_observed WHERE entity_id=?`, snip.ID.String()).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		kind := op.KindEdit
		when := snip.UpdatedAt
		if old == "" {
			kind = op.KindCreate
			when = snip.CreatedAt
		}
		folder := uuid.Nil
		if snip.FolderID != nil {
			folder = *snip.FolderID
		}
		fields := op.Fields{Title: &snip.Title, Content: &snip.Content, Type: &snip.Type, FolderID: &folder, Pinned: &snip.Pinned, Favorite: &snip.Favorite}
		encodedLabels, err := json.Marshal(labels)
		if err != nil {
			return 0, err
		}
		labelValue := string(encodedLabels)
		fields.Labels = &labelValue
		no := false
		fields.Deleted = &no
		blobRef := snip.BlobRef
		if snip.Deleted {
			kind = op.KindTrash
			yes := true
			fields = op.Fields{Deleted: &yes}
			blobRef = ""
		}
		if err := appendOp(snip.ID, fingerprint, kind, fields, blobRef, when, snip.FolderID); err != nil {
			return 0, err
		}
	}
	return count, tx.Commit()
}

func (s *Store) PendingSyncOps(ctx context.Context, folderID *uuid.UUID) ([]op.Op, error) {
	var allowed map[uuid.UUID]bool
	if folderID != nil {
		folders, err := s.allFolders(ctx)
		if err != nil {
			return nil, err
		}
		allowed = folderDescendants(folders, *folderID)
		includeFolderAncestors(allowed, folders)
	}
	query := `SELECT wire,folder_id FROM sync_ops WHERE published=0 ORDER BY lamport`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []op.Op
	for rows.Next() {
		var wire []byte
		var scope sql.NullString
		if err := rows.Scan(&wire, &scope); err != nil {
			return nil, err
		}
		if folderID != nil {
			id, err := uuid.Parse(scope.String)
			if !scope.Valid || err != nil || !allowed[id] {
				return nil, errors.New("finish the previous pending sync before syncing one folder")
			}
		}
		item, err := op.DecodeOp(wire)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// SyncStatus is what the UI shows about sync: the last finished run, its
// error if it failed, and how many signed ops still wait for upload.
type SyncStatus struct {
	LastSyncAt string `json:"lastSyncAt"`
	LastError  string `json:"lastError"`
	Pending    int    `json:"pending"`
}

// RecordSyncRun stores the outcome of one sync attempt. A failure keeps the
// last successful time so the UI can say when data was last safe.
func (s *Store) RecordSyncRun(ctx context.Context, at time.Time, runErr error) error {
	message := ""
	if runErr != nil {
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

func (s *Store) GetSyncStatus(ctx context.Context) (SyncStatus, error) {
	var status SyncStatus
	rows, err := s.db.QueryContext(ctx, `SELECT key,value FROM sync_meta WHERE key IN ('last_sync_at','last_sync_error')`)
	if err != nil {
		return status, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return status, err
		}
		if key == "last_sync_at" {
			status.LastSyncAt = value
		} else {
			status.LastError = value
		}
	}
	if err := rows.Err(); err != nil {
		return status, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sync_ops WHERE published=0`).Scan(&status.Pending)
	return status, err
}

func (s *Store) SyncCursor(ctx context.Context, deviceID uuid.UUID) (syncproto.Cursor, error) {
	var cursor syncproto.Cursor
	err := s.db.QueryRowContext(ctx, `SELECT seq,digest,lamport FROM sync_cursors WHERE device_id=?`, deviceID.String()).Scan(&cursor.Seq, &cursor.Digest, &cursor.Lamport)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	return cursor, err
}
func upsertCursor(ctx context.Context, tx *sql.Tx, deviceID uuid.UUID, cursor syncproto.Cursor) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sync_cursors(device_id,seq,digest,lamport) VALUES(?,?,?,?) ON CONFLICT(device_id) DO UPDATE SET seq=excluded.seq,digest=excluded.digest,lamport=excluded.lamport`, deviceID.String(), cursor.Seq, cursor.Digest, cursor.Lamport)
	return err
}
func (s *Store) MarkPublished(ctx context.Context, deviceID uuid.UUID, items []op.Op, cursor syncproto.Cursor) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackSyncTx(tx)
	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `UPDATE sync_ops SET published=1 WHERE id=? AND device_id=?`, item.ID.String(), deviceID.String()); err != nil {
			return err
		}
	}
	if err := upsertCursor(ctx, tx, deviceID, cursor); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) HasImageAsset(ctx context.Context, ref string) (bool, error) {
	var present int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM snip_assets WHERE content_hash=?`, ref).Scan(&present)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ApplyPulled stores verified operations and the remote cursor in one commit.
// The caller supplies decrypted image assets after Vault.GetBlob verifies them.
func (s *Store) ApplyPulled(ctx context.Context, deviceID uuid.UUID, incoming []op.Op, cursor syncproto.Cursor, assets map[string][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackSyncTx(tx)
	touched := make(map[uuid.UUID]struct{}, len(incoming))
	for _, item := range incoming {
		touched[item.Entity] = struct{}{}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO sync_ops(id,device_id,entity_id,folder_id,lamport,wire,published) VALUES(?,?,?,?,?,?,1)`, item.ID.String(), item.DeviceID.String(), item.Entity.String(), nil, item.Lamport, item.CanonicalBytes()); err != nil {
			return err
		}
	}
	for ref, bytes := range assets {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO snip_assets(content_hash,mime,bytes) VALUES(?,?,?)`, ref, "image/png", bytes); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT wire FROM sync_ops ORDER BY lamport,device_id,id`)
	if err != nil {
		return err
	}
	state := op.NewState(nil)
	for rows.Next() {
		var wire []byte
		if err := rows.Scan(&wire); err != nil {
			rows.Close()
			return err
		}
		item, err := op.DecodeOp(wire)
		if err != nil {
			rows.Close()
			return err
		}
		if err := state.Apply(item); err != nil {
			rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	// Insert parents before children. Staging every new child at the root would
	// violate the sibling-name index when another branch also has "Design".
	folderState := state.Folders()
	byID := make(map[uuid.UUID]snipmodel.Folder, len(folderState))
	for _, folder := range folderState {
		byID[folder.ID] = folder
	}
	ordered := make([]snipmodel.Folder, 0, len(folderState))
	visiting := make(map[uuid.UUID]bool)
	visited := make(map[uuid.UUID]bool)
	var visit func(uuid.UUID) error
	visit = func(id uuid.UUID) error {
		if visited[id] {
			return nil
		}
		if visiting[id] {
			return errors.New("store: folder parent cycle")
		}
		folder, exists := byID[id]
		if !exists {
			return nil
		}
		visiting[id] = true
		if folder.ParentID != nil {
			if err := visit(*folder.ParentID); err != nil {
				return err
			}
		}
		visiting[id] = false
		visited[id] = true
		ordered = append(ordered, folder)
		return nil
	}
	for _, folder := range folderState {
		if err := visit(folder.ID); err != nil {
			return err
		}
	}
	for _, folder := range ordered {
		if _, relevant := touched[folder.ID]; !relevant {
			continue
		}
		if folder.Name == "" {
			continue
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO folders(id,name,parent_id,deleted,created_at_ms,updated_at_ms) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,parent_id=excluded.parent_id,deleted=excluded.deleted,updated_at_ms=excluded.updated_at_ms`, folder.ID.String(), folder.Name, nullableUUID(folder.ParentID), folder.Deleted, folder.CreatedAt.UnixMilli(), folder.UpdatedAt.UnixMilli())
		if err != nil {
			return fmt.Errorf("store: apply folder: %w", err)
		}
		fingerprint, err := syncFingerprint(folder)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_observed(entity_id,fingerprint) VALUES(?,?) ON CONFLICT(entity_id) DO UPDATE SET fingerprint=excluded.fingerprint`, folder.ID.String(), fingerprint); err != nil {
			return err
		}
	}
	for _, snip := range state.Snips() {
		if _, relevant := touched[snip.ID]; !relevant {
			continue
		}
		if !snip.Type.Valid() {
			continue
		}
		if snip.CreatedAt.IsZero() {
			snip.CreatedAt = time.Now().UTC()
		}
		if snip.UpdatedAt.IsZero() {
			snip.UpdatedAt = snip.CreatedAt
		}
		if snip.BlobRef != "" {
			snip.ContentHash = snip.BlobRef
		} else {
			digest := sha256.Sum256([]byte(snip.Content))
			snip.ContentHash = "sha256:" + hex.EncodeToString(digest[:])
		}
		folder := snip.FolderID
		if folder != nil && *folder == uuid.Nil {
			folder = nil
			snip.FolderID = nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO snips(id,type,title,content,folder_id,content_hash,blob_ref,pinned,favorite,deleted,created_at_ms,updated_at_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET type=excluded.type,title=excluded.title,content=excluded.content,folder_id=excluded.folder_id,content_hash=excluded.content_hash,blob_ref=excluded.blob_ref,pinned=excluded.pinned,favorite=excluded.favorite,deleted=excluded.deleted,updated_at_ms=excluded.updated_at_ms`, snip.ID.String(), snip.Type, snip.Title, snip.Content, nullableUUID(folder), snip.ContentHash, snip.BlobRef, snip.Pinned, snip.Favorite, snip.Deleted, snip.CreatedAt.UnixMilli(), snip.UpdatedAt.UnixMilli())
		if err != nil {
			return fmt.Errorf("store: apply clip: %w", err)
		}
		if snip.Deleted {
			if _, err := tx.ExecContext(ctx, `DELETE FROM inline_shortcuts WHERE snip_id=? OR EXISTS (SELECT 1 FROM json_each(inline_shortcuts.snip_ids_json) WHERE value=?)`, snip.ID.String(), snip.ID.String()); err != nil {
				return err
			}
		}
		labels := []string{}
		if encoded, ok := state.Labels(snip.ID); ok {
			if err := json.Unmarshal([]byte(encoded), &labels); err != nil {
				return fmt.Errorf("store: invalid synced labels: %w", err)
			}
			if labels == nil {
				labels = []string{}
			}
			if len(labels) > 100 {
				return errors.New("store: too many synced labels")
			}
			for _, label := range labels {
				if label == "" || len([]rune(label)) > 24 {
					return errors.New("store: invalid synced label")
				}
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM snip_labels WHERE snip_id=?`, snip.ID.String()); err != nil {
				return err
			}
			for _, label := range labels {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO snip_labels(snip_id,label) VALUES(?,?)`, snip.ID.String(), label); err != nil {
					return err
				}
			}
		}
		fingerprint, err := syncFingerprint(snipSyncSnapshot{Snip: snip, Labels: labels})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sync_observed(entity_id,fingerprint) VALUES(?,?) ON CONFLICT(entity_id) DO UPDATE SET fingerprint=excluded.fingerprint`, snip.ID.String(), fingerprint); err != nil {
			return err
		}
	}
	if err := upsertCursor(ctx, tx, deviceID, cursor); err != nil {
		return err
	}
	return tx.Commit()
}
