// Package store is the agent's offline SQLite read model. Clipboard content
// never crosses the local IPC boundary or reaches a Snipwise service.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

const schemaVersion = 11

// Store owns one SQLite connection. A single writer and WAL keep the capture
// transaction short and predictable while the UI reads recent rows and FTS.
type Store struct{ db *sql.DB }

// Open opens or creates a database at path. The caller provides a private
// per-user app-data directory; Open never creates a public directory itself.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("store: empty database path")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	closeOnError := func(err error) (*Store, error) { _ = db.Close(); return nil, err }
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			return closeOnError(fmt.Errorf("store: configure database: %w", err))
		}
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return closeOnError(fmt.Errorf("store: read schema version: %w", err))
	}
	if version > schemaVersion {
		return closeOnError(fmt.Errorf("store: database schema %d is newer than supported %d", version, schemaVersion))
	}
	if version == 0 {
		if err := migrateV1(ctx, db); err != nil {
			return closeOnError(err)
		}
		version = 1
	}
	if version == 1 {
		if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS snip_labels (
			snip_id TEXT NOT NULL REFERENCES snips(id) ON DELETE CASCADE,
			label TEXT NOT NULL,
			PRIMARY KEY (snip_id, label)
		)`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate labels: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=2"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 2 {
		if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS snip_assets (
			content_hash TEXT PRIMARY KEY,
			mime TEXT NOT NULL,
			bytes BLOB NOT NULL
		)`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate image assets: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=3"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 3 {
		if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS local_settings (
			id INTEGER PRIMARY KEY CHECK (id=1),
			theme TEXT NOT NULL,
			shortcut TEXT NOT NULL,
			retention TEXT NOT NULL,
			start_at_login INTEGER NOT NULL CHECK (start_at_login IN (0,1))
		)`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate local settings: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=4"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 4 {
		for _, statement := range []string{
			`ALTER TABLE local_settings ADD COLUMN mascot_enabled INTEGER NOT NULL DEFAULT 1 CHECK (mascot_enabled IN (0,1))`,
			`ALTER TABLE local_settings ADD COLUMN mascot_corner TEXT NOT NULL DEFAULT 'bottom-right'`,
			`ALTER TABLE local_settings ADD COLUMN sync_mode TEXT NOT NULL DEFAULT 'manual'`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return closeOnError(fmt.Errorf("store: migrate companion and sync preferences: %w", err))
			}
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=5"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 5 {
		for _, statement := range []string{
			`CREATE TABLE IF NOT EXISTS sync_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS sync_ops (id TEXT PRIMARY KEY, device_id TEXT NOT NULL, entity_id TEXT NOT NULL, folder_id TEXT, lamport INTEGER NOT NULL, wire BLOB NOT NULL, published INTEGER NOT NULL DEFAULT 0 CHECK (published IN (0,1)))`,
			`CREATE INDEX IF NOT EXISTS sync_ops_pending ON sync_ops(published, lamport)`,
			`CREATE TABLE IF NOT EXISTS sync_observed (entity_id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS sync_cursors (device_id TEXT PRIMARY KEY, seq INTEGER NOT NULL, digest TEXT NOT NULL, lamport INTEGER NOT NULL)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return closeOnError(fmt.Errorf("store: migrate sync state: %w", err))
			}
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=6"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 6 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE local_settings ADD COLUMN sound_enabled INTEGER NOT NULL DEFAULT 1 CHECK (sound_enabled IN (0,1))`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate sound preference: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=7"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 7 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE local_settings ADD COLUMN paste_on_pick INTEGER NOT NULL DEFAULT 1 CHECK (paste_on_pick IN (0,1))`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate paste preference: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=8"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 8 {
		for _, statement := range []string{
			`CREATE TABLE IF NOT EXISTS sync_runs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				finished_at_ms INTEGER NOT NULL,
				scope_kind TEXT NOT NULL,
				scope_name TEXT NOT NULL,
				outcome TEXT NOT NULL,
				prepared INTEGER NOT NULL,
				uploaded_ops INTEGER NOT NULL,
				downloaded_ops INTEGER NOT NULL,
				uploaded_clips INTEGER NOT NULL,
				downloaded_clips INTEGER NOT NULL,
				uploaded_folders INTEGER NOT NULL,
				downloaded_folders INTEGER NOT NULL,
				error TEXT NOT NULL DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS sync_run_items (
				run_id INTEGER NOT NULL REFERENCES sync_runs(id) ON DELETE CASCADE,
				direction TEXT NOT NULL,
				entity_kind TEXT NOT NULL,
				entity_id TEXT NOT NULL,
				title TEXT NOT NULL,
				PRIMARY KEY (run_id, direction, entity_kind, entity_id)
			)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return closeOnError(fmt.Errorf("store: migrate sync history: %w", err))
			}
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=9"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 9 {
		for _, statement := range []string{
			`ALTER TABLE local_settings ADD COLUMN inline_enabled INTEGER NOT NULL DEFAULT 0 CHECK (inline_enabled IN (0,1))`,
			`ALTER TABLE local_settings ADD COLUMN inline_excluded_apps TEXT NOT NULL DEFAULT ''`,
			`CREATE TABLE IF NOT EXISTS inline_shortcuts (snip_id TEXT PRIMARY KEY REFERENCES snips(id) ON DELETE CASCADE, alias TEXT NOT NULL COLLATE NOCASE UNIQUE)`,
		} {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return closeOnError(fmt.Errorf("store: migrate inline shortcuts: %w", err))
			}
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=10"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	if version <= 10 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE inline_shortcuts ADD COLUMN snip_ids_json TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return closeOnError(fmt.Errorf("store: migrate inline clip groups: %w", err))
		}
		if _, err := db.ExecContext(ctx, "PRAGMA user_version=11"); err != nil {
			return closeOnError(fmt.Errorf("store: set schema version: %w", err))
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func migrateV1(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin migration: %w", err)
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
				err = errors.Join(err, fmt.Errorf("store: rollback migration: %w", rollbackErr))
			}
		}
	}()
	for _, statement := range schemaV1 {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("store: migrate schema: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
		return fmt.Errorf("store: set schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit migration: %w", err)
	}
	return nil
}
