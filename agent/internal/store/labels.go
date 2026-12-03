package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

func (s *Store) ListLabels(ctx context.Context, id uuid.UUID) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT label FROM snip_labels WHERE snip_id=? ORDER BY label COLLATE NOCASE`, id.String())
	if err != nil {
		return nil, fmt.Errorf("store: list labels: %w", err)
	}
	defer rows.Close()
	labels := []string{}
	for rows.Next() {
		var label string
		if err := rows.Scan(&label); err != nil {
			return nil, err
		}
		labels = append(labels, label)
	}
	return labels, rows.Err()
}

func (s *Store) AddLabel(ctx context.Context, id uuid.UUID, label string) error {
	label = strings.TrimSpace(label)
	if label == "" || utf8.RuneCountInString(label) > 24 {
		return errors.New("store: label must be 1-24 characters")
	}
	_, err := s.GetSnip(ctx, id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO snip_labels(snip_id,label) VALUES (?,?)`, id.String(), label)
	return err
}

func (s *Store) RemoveLabel(ctx context.Context, id uuid.UUID, label string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM snip_labels WHERE snip_id=? AND label=?`, id.String(), label)
	return err
}
