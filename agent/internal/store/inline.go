package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

type InlineShortcut struct {
	SnipID  string   `json:"snipId"`
	Alias   string   `json:"alias"`
	SnipIDs []string `json:"snipIds"`
}

type InlineItem struct {
	ID      string
	Type    snipmodel.SnipType
	Content string
}

type InlineClip struct {
	ID      string
	Type    snipmodel.SnipType
	Content string
	Items   []InlineItem
}

const maxInlineClips = 5

func validInlineAlias(alias string) bool {
	if len(alias) == 0 || len(alias) > 32 {
		return false
	}
	for _, c := range alias {
		valid := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
		if !valid {
			return false
		}
	}
	return true
}

func normalizeInlineIDs(owner uuid.UUID, raw []uuid.UUID) ([]string, error) {
	if len(raw) == 0 {
		raw = []uuid.UUID{owner}
	}
	if len(raw) > maxInlineClips {
		return nil, errors.New("inline shortcut can contain at most five clips")
	}
	seen := make(map[uuid.UUID]bool, len(raw))
	ids := make([]string, 0, len(raw))
	for _, id := range raw {
		if id == uuid.Nil || seen[id] {
			return nil, errors.New("inline shortcut contains a repeated or invalid clip")
		}
		seen[id] = true
		ids = append(ids, id.String())
	}
	if !seen[owner] {
		return nil, errors.New("inline shortcut must include its original clip")
	}
	return ids, nil
}

func decodeInlineIDs(owner, encoded string) ([]string, error) {
	var ids []string
	if err := json.Unmarshal([]byte(encoded), &ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		ids = []string{owner}
	}
	if len(ids) > maxInlineClips {
		return nil, errors.New("invalid inline shortcut clip list")
	}
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		if _, err := uuid.Parse(raw); err != nil || seen[raw] {
			return nil, errors.New("invalid inline shortcut clip reference")
		}
		seen[raw] = true
	}
	if !seen[owner] {
		return nil, errors.New("inline shortcut owner is missing")
	}
	return ids, nil
}

// SetInlineShortcut keeps a group's existing clip order when editing its name.
func (s *Store) SetInlineShortcut(ctx context.Context, id uuid.UUID, alias string) error {
	return s.SetInlineShortcutClips(ctx, id, alias, nil)
}

// SetInlineShortcutClips saves an ordered local shortcut. A nil list keeps the
// current sequence when renaming an existing shortcut.
func (s *Store) SetInlineShortcutClips(ctx context.Context, owner uuid.UUID, alias string, rawIDs []uuid.UUID) error {
	alias = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(alias, ";")))
	if alias == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM inline_shortcuts WHERE snip_id=?`, owner.String())
		return err
	}
	if !validInlineAlias(alias) {
		return errors.New("inline shortcut must be 1–32 letters, numbers, _ or -")
	}
	if rawIDs == nil {
		var encoded string
		err := s.db.QueryRowContext(ctx, `SELECT snip_ids_json FROM inline_shortcuts WHERE snip_id=?`, owner.String()).Scan(&encoded)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			ids, err := decodeInlineIDs(owner.String(), encoded)
			if err != nil {
				return err
			}
			for _, raw := range ids {
				rawIDs = append(rawIDs, uuid.MustParse(raw))
			}
		}
	}
	ids, err := normalizeInlineIDs(owner, rawIDs)
	if err != nil {
		return err
	}
	if _, err := s.inlineItems(ctx, ids); err != nil {
		return err
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO inline_shortcuts(snip_id,alias,snip_ids_json) VALUES(?,?,?) ON CONFLICT(snip_id) DO UPDATE SET alias=excluded.alias,snip_ids_json=excluded.snip_ids_json`, owner.String(), alias, string(encoded))
	if err != nil {
		return fmt.Errorf("shortcut already in use or unavailable: %w", err)
	}
	return nil
}

func (s *Store) inlineItems(ctx context.Context, ids []string) ([]InlineItem, error) {
	result := make([]InlineItem, 0, len(ids))
	textRunes := 0
	for _, id := range ids {
		item := InlineItem{ID: id}
		err := s.db.QueryRowContext(ctx, `SELECT type,content FROM snips WHERE id=? AND deleted=0`, id).Scan(&item.Type, &item.Content)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("store: inline clip: %w", err)
		}
		if !item.Type.Valid() {
			return nil, errors.New("unsupported inline clip type")
		}
		if item.Type == snipmodel.SnipTypeImage {
			var available bool
			if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM snips n JOIN snip_assets a ON a.content_hash=n.blob_ref WHERE n.id=?)`, id).Scan(&available); err != nil {
				return nil, err
			}
			if !available {
				return nil, errors.New("inline image asset is unavailable")
			}
		} else {
			textRunes += utf8.RuneCountInString(item.Content)
			if item.Content == "" || textRunes > 4000 {
				return nil, errors.New("inline text is empty or exceeds 4,000 characters")
			}
		}
		result = append(result, item)
	}
	return result, nil
}

func (s *Store) ListInlineShortcuts(ctx context.Context) ([]InlineShortcut, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.snip_id,i.alias,i.snip_ids_json FROM inline_shortcuts i JOIN snips s ON s.id=i.snip_id WHERE s.deleted=0 ORDER BY i.alias`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]InlineShortcut, 0)
	for rows.Next() {
		var item InlineShortcut
		var encoded string
		if err := rows.Scan(&item.SnipID, &item.Alias, &encoded); err != nil {
			return nil, err
		}
		item.SnipIDs, err = decodeInlineIDs(item.SnipID, encoded)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// LookupInlineShortcut reads every saved clip at expansion time. A missing
// member prevents a partial insertion.
func (s *Store) LookupInlineShortcut(ctx context.Context, alias string) (InlineClip, bool, error) {
	var owner, encoded string
	err := s.db.QueryRowContext(ctx, `SELECT i.snip_id,i.snip_ids_json FROM inline_shortcuts i JOIN snips s ON s.id=i.snip_id WHERE i.alias=? AND s.deleted=0`, alias).Scan(&owner, &encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return InlineClip{}, false, nil
	}
	if err != nil {
		return InlineClip{}, false, err
	}
	ids, err := decodeInlineIDs(owner, encoded)
	if err != nil {
		return InlineClip{}, false, err
	}
	items, err := s.inlineItems(ctx, ids)
	if err != nil {
		return InlineClip{}, false, err
	}
	return InlineClip{ID: items[0].ID, Type: items[0].Type, Content: items[0].Content, Items: items}, true, nil
}
