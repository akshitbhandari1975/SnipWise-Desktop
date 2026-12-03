package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/png"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

var ErrNotFound = errors.New("store: snip not found")

// SnipQuery is a local read filter. The server never receives these terms.
type SnipQuery struct {
	Text         string
	Type         snipmodel.SnipType
	FolderID     *uuid.UUID
	PinnedOnly   bool
	FavoriteOnly bool
	Limit        int
	Offset       int
}

// SaveCaptured commits the materialized snip and its FTS entry atomically.
// Binary image assets are rejected until the image transcoder and asset store
// land; storing a text placeholder would silently lose the original image.
func (s *Store) SaveCaptured(ctx context.Context, snip snipmodel.Snip) error {
	if snip.ID == uuid.Nil || !snip.Type.Valid() || snip.Type == snipmodel.SnipTypeImage || snip.ContentHash == "" || snip.Content == "" {
		return errors.New("store: invalid text capture")
	}
	if snip.CreatedAt.IsZero() {
		return errors.New("store: capture timestamp is required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO snips
		(id,type,title,content,folder_id,content_hash,blob_ref,pinned,favorite,deleted,created_at_ms,updated_at_ms)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		snip.ID.String(), snip.Type, snip.Title, snip.Content, nullableUUID(snip.FolderID),
		snip.ContentHash, snip.BlobRef, snip.Pinned, snip.Favorite, snip.Deleted,
		snip.CreatedAt.UnixMilli(), snip.UpdatedAt.UnixMilli(),
	)
	if err != nil {
		return fmt.Errorf("store: save capture: %w", err)
	}
	return nil
}

// SaveCapturedImage keeps the asset and its searchable snip in one SQLite
// transaction. An interrupted write cannot leave a broken image card behind.
func (s *Store) SaveCapturedImage(ctx context.Context, snip snipmodel.Snip, imageBytes []byte) (err error) {
	if snip.ID == uuid.Nil || snip.Type != snipmodel.SnipTypeImage || snip.ContentHash == "" || snip.BlobRef != snip.ContentHash || len(imageBytes) == 0 || snip.CreatedAt.IsZero() {
		return errors.New("store: invalid image capture")
	}
	if _, err := png.DecodeConfig(bytes.NewReader(imageBytes)); err != nil {
		return fmt.Errorf("store: invalid PNG asset: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin image capture: %w", err)
	}
	defer func() {
		if err != nil {
			if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
				err = errors.Join(err, rollbackErr)
			}
		}
	}()
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO snip_assets (content_hash,mime,bytes) VALUES (?,?,?)`, snip.ContentHash, "image/png", imageBytes); err != nil {
		return fmt.Errorf("store: save image asset: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO snips (id,type,title,content,folder_id,content_hash,blob_ref,pinned,favorite,deleted,created_at_ms,updated_at_ms)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, snip.ID.String(), snip.Type, snip.Title, snip.Content, nullableUUID(snip.FolderID), snip.ContentHash, snip.BlobRef, snip.Pinned, snip.Favorite, snip.Deleted, snip.CreatedAt.UnixMilli(), snip.UpdatedAt.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: save image snip: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: commit image capture: %w", err)
	}
	return nil
}

func (s *Store) GetImageAsset(ctx context.Context, id uuid.UUID) ([]byte, error) {
	var png []byte
	err := s.db.QueryRowContext(ctx, `SELECT a.bytes FROM snips AS s JOIN snip_assets AS a ON a.content_hash=s.blob_ref
		WHERE s.id=? AND s.deleted=0 AND s.type=?`, id.String(), snipmodel.SnipTypeImage).Scan(&png)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: read image asset: %w", err)
	}
	return png, nil
}

func (s *Store) LatestContentHash(ctx context.Context) (string, error) {
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT content_hash FROM snips
		WHERE deleted=0 ORDER BY created_at_ms DESC, rowid DESC LIMIT 1`).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: latest content hash: %w", err)
	}
	return hash, nil
}

func (s *Store) GetSnip(ctx context.Context, id uuid.UUID) (snipmodel.Snip, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,type,title,content,folder_id,content_hash,blob_ref,pinned,favorite,deleted,created_at_ms,updated_at_ms
		FROM snips WHERE id=?`, id.String())
	snip, err := scanSnip(row)
	if errors.Is(err, sql.ErrNoRows) {
		return snipmodel.Snip{}, ErrNotFound
	}
	return snip, err
}

// ListSnips returns newest first, with FTS prefix matching when Text is set.
// Query terms are parameterized and quoted as FTS tokens, not SQL fragments.
func (s *Store) ListSnips(ctx context.Context, q SnipQuery) ([]snipmodel.Snip, error) {
	limit := q.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	var where []string
	where = append(where, "s.deleted=0")
	var args []any
	if q.Type.Valid() {
		where = append(where, "s.type=?")
		args = append(args, q.Type)
	}
	if q.FolderID != nil {
		where = append(where, "s.folder_id=?")
		args = append(args, q.FolderID.String())
	}
	if q.PinnedOnly {
		where = append(where, "s.pinned=1")
	}
	if q.FavoriteOnly {
		where = append(where, "s.favorite=1")
	}
	if strings.TrimSpace(q.Text) != "" {
		match := ftsPrefixQuery(q.Text)
		if match == "" {
			return []snipmodel.Snip{}, nil
		}
		where = append(where, "s.rowid IN (SELECT rowid FROM snips_fts WHERE snips_fts MATCH ?)")
		args = append(args, match)
	}
	args = append(args, limit, q.Offset)
	query := `SELECT s.id,s.type,s.title,s.content,s.folder_id,s.content_hash,s.blob_ref,s.pinned,s.favorite,s.deleted,s.created_at_ms,s.updated_at_ms
		FROM snips s WHERE ` + strings.Join(where, " AND ") + ` ORDER BY s.created_at_ms DESC, s.rowid DESC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list snips: %w", err)
	}
	defer rows.Close()
	result := make([]snipmodel.Snip, 0, limit)
	for rows.Next() {
		snip, err := scanSnip(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, snip)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate snips: %w", err)
	}
	return result, nil
}

func (s *Store) SetPinned(ctx context.Context, id uuid.UUID, pinned bool) error {
	return s.updateFlag(ctx, id, "pinned", pinned)
}

func (s *Store) SetFavorite(ctx context.Context, id uuid.UUID, favorite bool) error {
	return s.updateFlag(ctx, id, "favorite", favorite)
}

func (s *Store) RenameSnip(ctx context.Context, id uuid.UUID, title string) error {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 120 || strings.ContainsAny(title, "\r\n\x00") {
		return errors.New("store: clip name must be 1–120 characters on one line")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE snips SET title=?, updated_at_ms=? WHERE id=? AND deleted=0`, title, time.Now().UTC().UnixMilli(), id.String())
	if err != nil {
		return fmt.Errorf("store: rename snip: %w", err)
	}
	return requireAffected(result, ErrNotFound)
}

func (s *Store) TrashSnip(ctx context.Context, id uuid.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			slog.Warn("could not roll back clip deletion transaction", slog.Any("err", rollbackErr))
		}
	}()
	result, err := tx.ExecContext(ctx, `UPDATE snips SET deleted=1,updated_at_ms=? WHERE id=?`, time.Now().UTC().UnixMilli(), id.String())
	if err != nil {
		return err
	}
	if err := requireAffected(result, ErrNotFound); err != nil {
		return err
	}
	// A shortcut containing this clip cannot safely expand only part of its
	// sequence after the clip is deleted.
	if _, err := tx.ExecContext(ctx, `DELETE FROM inline_shortcuts WHERE snip_id=? OR EXISTS (SELECT 1 FROM json_each(inline_shortcuts.snip_ids_json) WHERE value=?)`, id.String(), id.String()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) updateFlag(ctx context.Context, id uuid.UUID, field string, value bool) error {
	// Only methods in this file supply field; no user input enters this SQL.
	result, err := s.db.ExecContext(ctx, `UPDATE snips SET `+field+`=?, updated_at_ms=? WHERE id=?`, value, time.Now().UTC().UnixMilli(), id.String())
	if err != nil {
		return fmt.Errorf("store: update snip: %w", err)
	}
	return requireAffected(result, ErrNotFound)
}

func (s *Store) MoveSnip(ctx context.Context, id uuid.UUID, folderID *uuid.UUID) error {
	result, err := s.db.ExecContext(ctx, `UPDATE snips SET folder_id=?, updated_at_ms=? WHERE id=?`, nullableUUID(folderID), time.Now().UTC().UnixMilli(), id.String())
	if err != nil {
		return fmt.Errorf("store: move snip: %w", err)
	}
	return requireAffected(result, ErrNotFound)
}

type snipScanner interface{ Scan(dest ...any) error }

func scanSnip(row snipScanner) (snipmodel.Snip, error) {
	var snip snipmodel.Snip
	var id string
	var folder sql.NullString
	var created, updated int64
	if err := row.Scan(&id, &snip.Type, &snip.Title, &snip.Content, &folder, &snip.ContentHash, &snip.BlobRef, &snip.Pinned, &snip.Favorite, &snip.Deleted, &created, &updated); err != nil {
		return snipmodel.Snip{}, err
	}
	var err error
	snip.ID, err = uuid.Parse(id)
	if err != nil {
		return snipmodel.Snip{}, fmt.Errorf("store: invalid snip id: %w", err)
	}
	if folder.Valid {
		fid, err := uuid.Parse(folder.String)
		if err != nil {
			return snipmodel.Snip{}, fmt.Errorf("store: invalid folder id: %w", err)
		}
		snip.FolderID = &fid
	}
	snip.CreatedAt = time.UnixMilli(created).UTC()
	snip.UpdatedAt = time.UnixMilli(updated).UTC()
	return snip, nil
}

func ftsPrefixQuery(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(words) > 16 {
		words = words[:16]
	}
	for i, word := range words {
		words[i] = `"` + word + `"*`
	}
	return strings.Join(words, " AND ")
}

func nullableUUID(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

func requireAffected(result sql.Result, missing error) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return missing
	}
	return nil
}
