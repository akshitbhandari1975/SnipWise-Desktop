package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Settings are device-local. No clipboard content or user preference leaves
// the agent through the cloud control plane.
type Settings struct {
	Theme         string `json:"theme"`
	Shortcut      string `json:"shortcut"`
	Retention     string `json:"retention"`
	StartAtLogin  bool   `json:"startAtLogin"`
	MascotEnabled bool   `json:"mascotEnabled"`
	MascotCorner  string `json:"mascotCorner"`
	SyncMode      string `json:"syncMode"`
	SoundEnabled  bool   `json:"soundEnabled"`
	// PasteOnPick makes Enter or a double-click in the dock paste the clip
	// into the app that was in front when the dock opened, like Win+V.
	PasteOnPick        bool   `json:"pasteOnPick"`
	InlineEnabled      bool   `json:"inlineEnabled"`
	InlineExcludedApps string `json:"inlineExcludedApps"`
}

func DefaultSettings() Settings {
	return Settings{Theme: "system", Shortcut: "auto", Retention: "never", StartAtLogin: true, MascotEnabled: true, MascotCorner: "bottom-right", SyncMode: "manual", SoundEnabled: true, PasteOnPick: true, InlineEnabled: true}
}

func (settings Settings) Validate() error {
	switch settings.Theme {
	case "light", "dark", "system":
	default:
		return errors.New("settings: invalid theme")
	}
	switch settings.Retention {
	case "never", "1y", "6m", "1m":
	default:
		return errors.New("settings: invalid cleanup period")
	}
	if !ValidShortcut(settings.Shortcut) {
		return errors.New("settings: invalid shortcut")
	}
	if !ValidMascotPlacement(settings.MascotCorner) {
		return errors.New("settings: invalid mascot placement")
	}
	switch settings.SyncMode {
	case "manual", "automatic":
	default:
		return errors.New("settings: invalid sync mode")
	}
	if len(settings.InlineExcludedApps) > 512 {
		return errors.New("settings: inline exclusion list is too long")
	}
	return nil
}

// ValidMascotPlacement accepts the four original corners and the free
// placements the pal writes when dropped: "sit:<x>", "hang:<x>:<rope>" and
// "free:<x>:<y>", with fractions in [0,1] and a rope of 18–220 DIPs.
func ValidMascotPlacement(value string) bool {
	switch value {
	case "top-left", "top-right", "bottom-left", "bottom-right":
		return true
	}
	parts := strings.Split(value, ":")
	inRange := func(text string, low, high float64) bool {
		v, err := strconv.ParseFloat(text, 64)
		return err == nil && v >= low && v <= high
	}
	switch {
	case len(parts) == 2 && parts[0] == "sit":
		return inRange(parts[1], 0, 1)
	case len(parts) == 3 && parts[0] == "hang":
		return inRange(parts[1], 0, 1) && inRange(parts[2], 18, 220)
	case len(parts) == 3 && parts[0] == "free":
		return inRange(parts[1], 0, 1) && inRange(parts[2], 0, 1)
	}
	return false
}

// ValidShortcut accepts a restrained set of system-wide chords. The native
// adapter still has to claim the chord; another app may already own it.
func ValidShortcut(chord string) bool {
	if chord == "auto" {
		return true
	}
	var parts []string
	for _, part := range []string{"Ctrl+", "Alt+", "Shift+", "Win+"} {
		if len(chord) >= len(part) && chord[:len(part)] == part {
			parts = append(parts, part)
			chord = chord[len(part):]
		}
	}
	if len(parts) == 0 || (len(chord) != 1 || chord[0] < 'A' || chord[0] > 'Z') {
		return false
	}
	// A single modifier can collide with ordinary app shortcuts. Require a
	// system key or two non-system modifiers.
	return len(parts) >= 2 || parts[0] == "Win+"
}

func (s *Store) GetSettings(ctx context.Context) (Settings, error) {
	settings := DefaultSettings()
	err := s.db.QueryRowContext(ctx, `SELECT theme, shortcut, retention, start_at_login, mascot_enabled, mascot_corner, sync_mode, sound_enabled, paste_on_pick, inline_enabled, inline_excluded_apps FROM local_settings WHERE id=1`).
		Scan(&settings.Theme, &settings.Shortcut, &settings.Retention, &settings.StartAtLogin, &settings.MascotEnabled, &settings.MascotCorner, &settings.SyncMode, &settings.SoundEnabled, &settings.PasteOnPick, &settings.InlineEnabled, &settings.InlineExcludedApps)
	if err != nil {
		// sql.ErrNoRows is kept distinct from a malformed or inaccessible DB.
		if errors.Is(err, sql.ErrNoRows) {
			return DefaultSettings(), nil
		}
		return Settings{}, fmt.Errorf("store: read settings: %w", err)
	}
	return settings, settings.Validate()
}

func (s *Store) SaveSettings(ctx context.Context, settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO local_settings (id,theme,shortcut,retention,start_at_login,mascot_enabled,mascot_corner,sync_mode,sound_enabled,paste_on_pick,inline_enabled,inline_excluded_apps)
		VALUES (1,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET theme=excluded.theme,
		shortcut=excluded.shortcut,retention=excluded.retention,start_at_login=excluded.start_at_login,
		mascot_enabled=excluded.mascot_enabled,mascot_corner=excluded.mascot_corner,sync_mode=excluded.sync_mode,sound_enabled=excluded.sound_enabled,paste_on_pick=excluded.paste_on_pick,inline_enabled=excluded.inline_enabled,inline_excluded_apps=excluded.inline_excluded_apps`,
		settings.Theme, settings.Shortcut, settings.Retention, settings.StartAtLogin, settings.MascotEnabled, settings.MascotCorner, settings.SyncMode, settings.SoundEnabled, settings.PasteOnPick, settings.InlineEnabled, settings.InlineExcludedApps)
	if err != nil {
		return fmt.Errorf("store: save settings: %w", err)
	}
	return nil
}

// CleanupHistory removes expired ordinary clips and assets no longer used by
// any live clip. Pinned and favorite clips are deliberate keeps. It returns
// the number of removed rows for user feedback.
func (s *Store) CleanupHistory(ctx context.Context, retention string, now time.Time) (removed int64, err error) {
	var cutoff time.Time
	switch retention {
	case "never":
		return 0, nil
	case "1y":
		cutoff = now.AddDate(-1, 0, 0)
	case "6m":
		cutoff = now.AddDate(0, -6, 0)
	case "1m":
		cutoff = now.AddDate(0, -1, 0)
	default:
		return 0, errors.New("store: invalid cleanup period")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin history cleanup: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("store: rollback history cleanup: %w", rollbackErr))
		}
	}()
	if _, err := tx.ExecContext(ctx, `DELETE FROM inline_shortcuts WHERE EXISTS (
		SELECT 1 FROM json_each(inline_shortcuts.snip_ids_json) AS member
		JOIN snips AS clip ON clip.id=member.value
		WHERE clip.deleted=0 AND clip.pinned=0 AND clip.favorite=0 AND clip.created_at_ms < ?
	)`, cutoff.UnixMilli()); err != nil {
		return 0, fmt.Errorf("store: remove shortcuts with expired clips: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM snips WHERE deleted=0 AND pinned=0 AND favorite=0 AND created_at_ms < ?`, cutoff.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("store: remove expired clips: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: count expired clips: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM snip_assets WHERE content_hash NOT IN
		(SELECT blob_ref FROM snips WHERE deleted=0 AND blob_ref <> '')`); err != nil {
		return 0, fmt.Errorf("store: remove orphan assets: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit history cleanup: %w", err)
	}
	return count, nil
}
