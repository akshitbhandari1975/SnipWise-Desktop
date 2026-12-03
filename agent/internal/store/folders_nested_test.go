package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	syncproto "github.com/snipwise/agent/internal/sync"
	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

func TestNestedFoldersAndScopedSync(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	root, err := s.CreateFolder(ctx, "Snipwise", nil)
	if err != nil {
		t.Fatal(err)
	}
	design, err := s.CreateFolder(ctx, "Design", &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateFolder(ctx, "Media and Socials", &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFolder(ctx, "Design", &root.ID); err == nil {
		t.Fatal("duplicate sibling accepted")
	}
	if _, err := s.CreateFolder(ctx, "Design", nil); err != nil {
		t.Fatalf("same name at root: %v", err)
	}
	if _, err := s.CreateFolder(ctx, "Child", &uuid.UUID{}); err == nil {
		t.Fatal("missing parent accepted")
	}
	if _, err := s.CreateFolder(ctx, "A/B", nil); err == nil {
		t.Fatal("path separator accepted")
	}

	now := time.Now().UTC()
	snip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Design note", Content: "Typography", ContentHash: "sha256:design-note", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCaptured(ctx, snip); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveSnip(ctx, snip.ID, &design.ID); err != nil {
		t.Fatal(err)
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := uuid.New()
	prepared, err := s.PrepareSyncOps(ctx, deviceID, private, SyncScope{Folder: &root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if prepared != 4 {
		t.Fatalf("prepared %d ops, want root, both children and clip", prepared)
	}
	pending, err := s.PendingSyncOps(ctx, &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 4 {
		t.Fatalf("pending %d ops, want 4", len(pending))
	}
	var childParent bool
	for _, item := range pending {
		if item.Kind == op.KindFolderCreate && item.Entity == design.ID && item.Fields.FolderID != nil && *item.Fields.FolderID == root.ID {
			childParent = true
		}
	}
	if !childParent {
		t.Fatal("child folder parent missing from signed op")
	}
	if _, err := s.PrepareSyncOps(ctx, deviceID, private, SyncScope{}); err != nil {
		t.Fatal(err)
	}
	allOps, err := s.PendingSyncOps(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(ctx, filepath.Join(t.TempDir(), "other.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.ApplyPulled(ctx, deviceID, allOps, syncproto.Cursor{Seq: 1}, nil); err != nil {
		t.Fatalf("apply nested folders: %v", err)
	}
	got, err := other.ListFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("downloaded %d folders, want 4", len(got))
	}
}
