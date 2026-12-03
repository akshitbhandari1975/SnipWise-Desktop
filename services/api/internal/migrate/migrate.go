// Package migrate applies the control-plane schema when the API starts.
//
// Migrations are authored and checked with Atlas in infra/atlas/migrations;
// sql/ holds byte-identical copies (a test enforces it) so the API binary can
// bring any empty or older database up to date by itself. That removes the
// manual "run migrations against the right branch" step that left the test
// build failing sign-in, and lets a hosted API deploy without a release job.
package migrate

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed sql/*.sql
var files embed.FS

// lockKey serializes migrations across API instances (an arbitrary constant).
const lockKey = 7_386_210_451

// Versions lists the embedded migrations in the order they apply.
func Versions() ([]string, error) {
	entries, err := fs.ReadDir(files, "sql")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Apply runs every embedded migration the database has not recorded yet, each
// in its own transaction, and returns the ones it applied.
func Apply(ctx context.Context, pool *pgxpool.Pool) (applied []string, err error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: acquire connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return nil, fmt.Errorf("migrate: lock: %w", err)
	}
	defer func() {
		if _, unlockErr := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockKey); unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("migrate: unlock: %w", unlockErr))
		}
	}()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS snipwise_schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return nil, fmt.Errorf("migrate: bookkeeping table: %w", err)
	}
	if err := adoptAtlasHistory(ctx, conn.Conn()); err != nil {
		return nil, err
	}
	done := map[string]bool{}
	rows, err := conn.Query(ctx, "SELECT version FROM snipwise_schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: read history: %w", err)
	}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return nil, err
		}
		done[version] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	names, err := Versions()
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		version := strings.SplitN(name, "_", 2)[0]
		if done[version] {
			continue
		}
		body, err := files.ReadFile("sql/" + name)
		if err != nil {
			return applied, err
		}
		if err := pgx.BeginFunc(ctx, conn.Conn(), func(tx pgx.Tx) error {
			// No arguments: pgx uses the simple protocol, so a file may hold
			// several statements.
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO snipwise_schema_migrations (version) VALUES ($1)", version)
			return err
		}); err != nil {
			return applied, fmt.Errorf("migrate: %s: %w", name, err)
		}
		applied = append(applied, name)
	}
	return applied, nil
}

// adoptAtlasHistory records versions a database already received through
// `atlas migrate apply`, so they are not applied a second time.
func adoptAtlasHistory(ctx context.Context, conn *pgx.Conn) error {
	var table *string
	if err := conn.QueryRow(ctx, "SELECT to_regclass('atlas_schema_revisions.atlas_schema_revisions')::text").Scan(&table); err != nil {
		return fmt.Errorf("migrate: inspect atlas history: %w", err)
	}
	if table == nil {
		return nil
	}
	_, err := conn.Exec(ctx, `INSERT INTO snipwise_schema_migrations (version)
		SELECT version FROM atlas_schema_revisions.atlas_schema_revisions WHERE applied = total
		ON CONFLICT (version) DO NOTHING`)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("migrate: adopt atlas history: %w", err)
	}
	return nil
}
