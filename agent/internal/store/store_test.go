package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/snipmodel"
)

func TestCapturePersistsAndIndexesOffline(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "snipwise.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	snip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "Launch notes", Content: "Offline clipboard search survives a restart", ContentHash: "sha256:test", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCaptured(ctx, snip); err != nil {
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
	results, err := s.ListSnips(ctx, SnipQuery{Text: "clipbo"})
	if err != nil || len(results) != 1 || results[0].ID != snip.ID {
		t.Fatalf("FTS after reopen: results=%+v err=%v", results, err)
	}
	hash, err := s.LatestContentHash(ctx)
	if err != nil || hash != snip.ContentHash {
		t.Fatalf("latest hash=%q err=%v", hash, err)
	}
	if err := s.SetPinned(ctx, snip.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFavorite(ctx, snip.ID, true); err != nil {
		t.Fatal(err)
	}
	results, err = s.ListSnips(ctx, SnipQuery{PinnedOnly: true, FavoriteOnly: true, Text: `"offline" OR "missing"`})
	if err != nil || len(results) != 0 {
		t.Fatalf("query punctuation must stay literal: results=%+v err=%v", results, err)
	}
	results, err = s.ListSnips(ctx, SnipQuery{PinnedOnly: true, FavoriteOnly: true, Text: "offline"})
	if err != nil || len(results) != 1 {
		t.Fatalf("pin/favorite filter: results=%+v err=%v", results, err)
	}
	if err := s.RenameSnip(ctx, snip.ID, "Release research"); err != nil {
		t.Fatal(err)
	}
	results, err = s.ListSnips(ctx, SnipQuery{Text: "release"})
	if err != nil || len(results) != 1 || results[0].Title != "Release research" {
		t.Fatalf("renamed title not searchable: results=%+v err=%v", results, err)
	}
	if err := s.RenameSnip(ctx, snip.ID, "  "); err == nil {
		t.Fatal("blank rename accepted")
	}
	if err := s.TrashSnip(ctx, snip.ID); err != nil {
		t.Fatal(err)
	}
	results, err = s.ListSnips(ctx, SnipQuery{})
	if err != nil || len(results) != 0 {
		t.Fatalf("trashed snip leaked into listing: results=%+v err=%v", results, err)
	}
}

func TestImageAssetIsAtomicAndPrivateToVisibleSnip(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	id := uuid.New()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	png := encoded.Bytes()
	snip := snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeImage, Title: "Screenshot", Content: "2 × 2 image", ContentHash: "sha256:picture", BlobRef: "sha256:picture", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCapturedImage(ctx, snip, png); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetImageAsset(ctx, id)
	if err != nil || !bytes.Equal(got, png) {
		t.Fatalf("asset=%v err=%v", got, err)
	}
	if err := s.TrashSnip(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetImageAsset(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("trashed asset exposed: %v", err)
	}
	bad := snip
	bad.ID = uuid.New()
	bad.BlobRef = "sha256:other"
	if err := s.SaveCapturedImage(ctx, bad, png); err == nil {
		t.Fatal("mismatched asset ref accepted")
	}
}

func TestFoldersAndMove(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	folder, err := s.CreateFolder(ctx, " Ideas ", nil)
	if err != nil || folder.Name != "Ideas" {
		t.Fatalf("create folder=%+v err=%v", folder, err)
	}
	if _, err := s.CreateFolder(ctx, "ideas", nil); err == nil {
		t.Fatal("case-insensitive duplicate folder accepted")
	}
	now := time.Now().UTC()
	snip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeLink, Title: "A link", Content: "https://example.com", ContentHash: "sha256:link", CreatedAt: now, UpdatedAt: now}
	if err := s.SaveCaptured(ctx, snip); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveSnip(ctx, snip.ID, &folder.ID); err != nil {
		t.Fatal(err)
	}
	results, err := s.ListSnips(ctx, SnipQuery{FolderID: &folder.ID})
	if err != nil || len(results) != 1 || results[0].FolderID == nil || *results[0].FolderID != folder.ID {
		t.Fatalf("folder query=%+v err=%v", results, err)
	}
	if err := s.RenameFolder(ctx, folder.ID, "References"); err != nil {
		t.Fatal(err)
	}
	folders, err := s.ListFolders(ctx)
	if err != nil || len(folders) != 1 || folders[0].Name != "References" {
		t.Fatalf("folders=%+v err=%v", folders, err)
	}
	if err := s.SetPinned(ctx, uuid.New(), true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing snip error=%v", err)
	}
}

func TestInvalidImagePlaceholderRejected(t *testing.T) {
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "snipwise.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	err = s.SaveCaptured(context.Background(), snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeImage, Title: "Image", Content: "placeholder", ContentHash: "sha256:image", CreatedAt: now, UpdatedAt: now})
	if err == nil {
		t.Fatal("image without an asset must not be stored")
	}
}
