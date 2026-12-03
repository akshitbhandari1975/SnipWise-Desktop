package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

var ErrFolderNotFound = errors.New("store: folder not found")

func (s *Store) CreateFolder(ctx context.Context, name string, parentID *uuid.UUID) (snipmodel.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 48 {
		return snipmodel.Folder{}, errors.New("store: folder name must be 1-48 characters")
	}
	if strings.ContainsAny(name, `/\`) || strings.EqualFold(name, "Unfiled") {
		return snipmodel.Folder{}, errors.New("store: folder name cannot contain slashes or be Unfiled")
	}
	if parentID != nil {
		var exists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM folders WHERE id=? AND deleted=0)`, parentID.String()).Scan(&exists); err != nil {
			return snipmodel.Folder{}, fmt.Errorf("store: check parent folder: %w", err)
		}
		if !exists {
			return snipmodel.Folder{}, ErrFolderNotFound
		}
	}
	now := time.Now().UTC()
	folder := snipmodel.Folder{ID: uuid.New(), Name: name, ParentID: parentID, CreatedAt: now, UpdatedAt: now}
	_, err := s.db.ExecContext(ctx, `INSERT INTO folders (id,name,parent_id,created_at_ms,updated_at_ms) VALUES (?,?,?,?,?)`,
		folder.ID.String(), name, nullableUUID(parentID), now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return snipmodel.Folder{}, fmt.Errorf("store: create folder: %w", err)
	}
	return folder, nil
}

func (s *Store) ListFolders(ctx context.Context) ([]snipmodel.Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,parent_id,color,icon,sort_order,deleted,created_at_ms,updated_at_ms
		FROM folders WHERE deleted=0 ORDER BY sort_order, name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("store: list folders: %w", err)
	}
	defer rows.Close()
	folders := make([]snipmodel.Folder, 0)
	for rows.Next() {
		var f snipmodel.Folder
		var id string
		var parent sql.NullString
		var created, updated int64
		if err := rows.Scan(&id, &f.Name, &parent, &f.Color, &f.Icon, &f.SortOrder, &f.Deleted, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: scan folder: %w", err)
		}
		f.ID, err = uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("store: invalid folder id: %w", err)
		}
		if parent.Valid {
			pid, err := uuid.Parse(parent.String)
			if err != nil {
				return nil, fmt.Errorf("store: invalid parent id: %w", err)
			}
			f.ParentID = &pid
		}
		f.CreatedAt = time.UnixMilli(created).UTC()
		f.UpdatedAt = time.UnixMilli(updated).UTC()
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate folders: %w", err)
	}
	return folders, nil
}

func (s *Store) RenameFolder(ctx context.Context, id uuid.UUID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 48 {
		return errors.New("store: folder name must be 1-48 characters")
	}
	if strings.ContainsAny(name, `/\`) || strings.EqualFold(name, "Unfiled") {
		return errors.New("store: folder name cannot contain slashes or be Unfiled")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE folders SET name=?, updated_at_ms=? WHERE id=? AND deleted=0`, name, time.Now().UTC().UnixMilli(), id.String())
	if err != nil {
		return fmt.Errorf("store: rename folder: %w", err)
	}
	return requireAffected(result, ErrFolderNotFound)
}
