package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

func TestSettingsPersistAndCleanupPreservesSavedClips(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "snipwise.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := s.GetSettings(ctx)
	if err != nil || defaults != DefaultSettings() {
		t.Fatalf("defaults=%+v err=%v", defaults, err)
	}
	settings := DefaultSettings()
	settings.Theme, settings.Shortcut, settings.Retention, settings.StartAtLogin = "dark", "Ctrl+Alt+V", "1m", false
	settings.MascotCorner, settings.SyncMode = "top-left", "automatic"
	if err := s.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, -2, 0)
	for _, keep := range []bool{false, true} {
		snip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Old text", Content: "Old clipboard content", ContentHash: uuid.NewString(), CreatedAt: old, UpdatedAt: old, Pinned: keep}
		if err := s.SaveCaptured(ctx, snip); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.GetSettings(ctx)
	if err != nil || got != settings {
		t.Fatalf("persisted settings=%+v err=%v", got, err)
	}
	removed, err := s.CleanupHistory(ctx, settings.Retention, now)
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	clips, err := s.ListSnips(ctx, SnipQuery{})
	if err != nil || len(clips) != 1 || !clips[0].Pinned {
		t.Fatalf("remaining clips=%+v err=%v", clips, err)
	}
	if err := s.SaveSettings(ctx, Settings{Theme: "purple", Shortcut: "auto", Retention: "never"}); err == nil {
		t.Fatal("invalid theme accepted")
	}
}

func TestNewInstallEnablesInlineButPreservesExplicitOff(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "defaults.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	settings, err := s.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.InlineEnabled {
		t.Fatal("new installation must enable inline shortcuts")
	}
	settings.InlineEnabled = false
	if err = s.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	settings, err = s.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.InlineEnabled {
		t.Fatal("explicitly disabled setting was overridden")
	}
}
