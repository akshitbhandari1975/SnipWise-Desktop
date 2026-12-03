package store

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

func TestInlineShortcutsStayLocalAndFollowLiveClips(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	settings, err := s.GetSettings(ctx)
	if err != nil || !settings.InlineEnabled {
		t.Fatalf("inline should start on: %+v %v", settings, err)
	}
	now := time.Now().UTC()
	first := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Greeting", Content: "Hello there", ContentHash: "sha256:greeting", CreatedAt: now, UpdatedAt: now}
	second := first
	second.ID, second.Title, second.Content, second.ContentHash = uuid.New(), "Reply", "Thank you", "sha256:reply"
	for _, clip := range []snipmodel.Snip{first, second} {
		if err := s.SaveCaptured(ctx, clip); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetInlineShortcut(ctx, first.ID, ";Intro"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetInlineShortcut(ctx, second.ID, "INTRO"); err == nil {
		t.Fatal("duplicate alias accepted")
	}
	if err := s.SetInlineShortcut(ctx, second.ID, "with space"); err == nil {
		t.Fatal("invalid alias accepted")
	}
	clip, found, err := s.LookupInlineShortcut(ctx, "intro")
	if err != nil || !found || clip.Content != first.Content || clip.Type != snipmodel.SnipTypeText || clip.ID != first.ID.String() {
		t.Fatalf("lookup=%+v %v %v", clip, found, err)
	}
	if err := s.TrashSnip(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.LookupInlineShortcut(ctx, "intro"); err != nil || found {
		t.Fatalf("trashed clip expanded: %v %v", found, err)
	}
	if err := s.SetInlineShortcut(ctx, second.ID, "intro"); err != nil {
		t.Fatalf("trashed alias was not released: %v", err)
	}
}

func TestInlineShortcutsAcceptEveryClipType(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	ids := make(map[snipmodel.SnipType]uuid.UUID)
	for _, clipType := range []snipmodel.SnipType{snipmodel.SnipTypeText, snipmodel.SnipTypeCode, snipmodel.SnipTypeLink, snipmodel.SnipTypeColor, snipmodel.SnipTypeImage} {
		id := uuid.New()
		ids[clipType] = id
		clip := snipmodel.Snip{ID: id, Type: clipType, Title: clipType.String(), Content: "https://example.com", ContentHash: id.String(), CreatedAt: now, UpdatedAt: now}
		if clipType == snipmodel.SnipTypeImage {
			clip.Content = ""
			clip.BlobRef = clip.ContentHash
			var asset bytes.Buffer
			if err := png.Encode(&asset, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
				t.Fatal(err)
			}
			err = s.SaveCapturedImage(ctx, clip, asset.Bytes())
		} else {
			err = s.SaveCaptured(ctx, clip)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetInlineShortcut(ctx, id, clipType.String()); err != nil {
			t.Fatalf("%s: %v", clipType, err)
		}
		got, found, err := s.LookupInlineShortcut(ctx, clipType.String())
		if err != nil || !found || got.ID != id.String() || got.Type != clipType {
			t.Fatalf("%s: %+v %v %v", clipType, got, found, err)
		}
	}
	order := []uuid.UUID{ids[snipmodel.SnipTypeImage], ids[snipmodel.SnipTypeColor], ids[snipmodel.SnipTypeText]}
	if err := s.SetInlineShortcutClips(ctx, ids[snipmodel.SnipTypeText], "combo", order); err != nil {
		t.Fatal(err)
	}
	group, found, err := s.LookupInlineShortcut(ctx, "combo")
	if err != nil || !found || len(group.Items) != 3 || group.Items[0].Type != snipmodel.SnipTypeImage || group.Items[1].Type != snipmodel.SnipTypeColor || group.Items[2].Type != snipmodel.SnipTypeText {
		t.Fatalf("ordered group: %+v %v %v", group, found, err)
	}
	if err := s.SetInlineShortcut(ctx, ids[snipmodel.SnipTypeText], "renamed"); err != nil {
		t.Fatal(err)
	}
	group, found, err = s.LookupInlineShortcut(ctx, "renamed")
	if err != nil || !found || len(group.Items) != 3 {
		t.Fatalf("rename lost group: %+v %v %v", group, found, err)
	}
	if err := s.SetInlineShortcutClips(ctx, ids[snipmodel.SnipTypeText], "bad", []uuid.UUID{ids[snipmodel.SnipTypeText], ids[snipmodel.SnipTypeText]}); err == nil {
		t.Fatal("duplicate group member accepted")
	}
	if err := s.TrashSnip(ctx, ids[snipmodel.SnipTypeColor]); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.LookupInlineShortcut(ctx, "renamed"); err != nil || found {
		t.Fatalf("shortcut with a deleted member must be removed: %v %v", found, err)
	}
}

func TestInlineShortcutMigrationKeepsExistingAlias(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "snipwise.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	clip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Existing", Content: "saved", ContentHash: "sha256:existing", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCaptured(ctx, clip); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `ALTER TABLE inline_shortcuts DROP COLUMN snip_ids_json`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO inline_shortcuts(snip_id,alias) VALUES(?,?)`, clip.ID.String(), "existing"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `PRAGMA user_version=10`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, found, err := s.LookupInlineShortcut(ctx, "existing")
	if err != nil || !found || len(got.Items) != 1 || got.Items[0].ID != clip.ID.String() {
		t.Fatalf("migrated shortcut: %+v %v %v", got, found, err)
	}
}

func TestCleanupRemovesShortcutWithExpiredMember(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	owner := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Current", Content: "current", ContentHash: "sha256:current", CreatedAt: now, UpdatedAt: now}
	old := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Old", Content: "old", ContentHash: "sha256:old", CreatedAt: now.AddDate(0, -2, 0), UpdatedAt: now.AddDate(0, -2, 0)}
	for _, clip := range []snipmodel.Snip{owner, old} {
		if err := s.SaveCaptured(ctx, clip); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetInlineShortcutClips(ctx, owner.ID, "group", []uuid.UUID{owner.ID, old.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CleanupHistory(ctx, "1m", now); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.LookupInlineShortcut(ctx, "group"); err != nil || found {
		t.Fatalf("expired group remained: %v %v", found, err)
	}
}
