package cloud

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/account"
	"github.com/snipwise/agent/internal/store"
	syncproto "github.com/snipwise/agent/internal/sync"
	"github.com/snipwise/pkg/snipmodel"
)

type testIdentity struct {
	user, device uuid.UUID
	private      ed25519.PrivateKey
	key          [32]byte
	trusted      map[uuid.UUID]ed25519.PublicKey
}

func (i testIdentity) Status(context.Context) (account.Status, error) {
	return account.Status{SignedIn: true, UserID: i.user.String(), DeviceID: i.device.String(), DeviceReady: true}, nil
}
func (i testIdentity) VaultMaterial(context.Context) (uuid.UUID, uuid.UUID, ed25519.PrivateKey, [32]byte, error) {
	return i.user, i.device, i.private, i.key, nil
}
func (i testIdentity) Devices(context.Context) (map[uuid.UUID]ed25519.PublicKey, error) {
	return i.trusted, nil
}

func TestTwoDesktopLibrariesSyncEncryptedClipsAndFolder(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	remote := syncproto.LocalFS{Root: filepath.Join(root, "drive")}
	user := uuid.New()
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	aID, bID := uuid.New(), uuid.New()
	aPub, aPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	bPub, bPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trusted := map[uuid.UUID]ed25519.PublicKey{aID: aPub, bID: bPub}
	aStore, err := store.Open(ctx, filepath.Join(root, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer aStore.Close()
	bStore, err := store.Open(ctx, filepath.Join(root, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bStore.Close()
	a := &Engine{Local: aStore, Account: testIdentity{user, aID, aPriv, key, trusted}}
	b := &Engine{Local: bStore, Account: testIdentity{user, bID, bPriv, key, trusted}}
	folder, err := aStore.CreateFolder(ctx, "Ideas", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	textID := uuid.New()
	clip := snipmodel.Snip{ID: textID, Type: snipmodel.SnipTypeText, Title: "Private note", Content: "never send this to SnipWise API", ContentHash: "sha256:local-text", FolderID: &folder.ID, CreatedAt: now, UpdatedAt: now}
	if err := aStore.SaveCaptured(ctx, clip); err != nil {
		t.Fatal(err)
	}
	if err := aStore.AddLabel(ctx, textID, "launch"); err != nil {
		t.Fatal(err)
	}
	imageID := uuid.New()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.NRGBA{R: 250, G: 25, B: 40, A: 255})
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, img); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(pngBytes.Bytes())
	ref := "sha256:" + hex.EncodeToString(digest[:])
	imageClip := snipmodel.Snip{ID: imageID, Type: snipmodel.SnipTypeImage, Title: "Tiny image", Content: "2 × 2 image", ContentHash: ref, BlobRef: ref, FolderID: &folder.ID, CreatedAt: now, UpdatedAt: now}
	if err := aStore.SaveCapturedImage(ctx, imageClip, pngBytes.Bytes()); err != nil {
		t.Fatal(err)
	}
	backlog, err := aStore.SyncBacklog(ctx)
	if err != nil || backlog.Clips != 2 || backlog.Folders != 1 {
		t.Fatalf("backlog before sync=%+v err=%v", backlog, err)
	}
	_, pendingFirst, err := aStore.SyncBacklogPage(ctx, 0, 2)
	if err != nil || len(pendingFirst) != 2 || pendingFirst[0].Title != "Ideas" {
		t.Fatalf("first pending page=%+v err=%v", pendingFirst, err)
	}
	_, pendingLast, err := aStore.SyncBacklogPage(ctx, 2, 2)
	if err != nil || len(pendingLast) != 1 || pendingLast[0].EntityKind != "clip" {
		t.Fatalf("last pending page=%+v err=%v", pendingLast, err)
	}
	first, err := a.RunWithStorage(ctx, Scope{}, remote)
	if err != nil {
		t.Fatal(err)
	}
	if first.Uploaded != 3 {
		t.Fatalf("uploaded=%d, want folder and two clips", first.Uploaded)
	}
	if first.UploadedClips != 2 || first.UploadedFolders != 1 || len(first.Items) != 3 {
		t.Fatalf("uploaded history=%+v", first)
	}
	backlog, err = aStore.SyncBacklog(ctx)
	if err != nil || backlog.Clips != 0 || backlog.Folders != 0 {
		t.Fatalf("backlog after sync=%+v err=%v", backlog, err)
	}
	second, err := b.RunWithStorage(ctx, Scope{}, remote)
	if err != nil {
		t.Fatal(err)
	}
	if second.Downloaded != 3 {
		t.Fatalf("downloaded=%d", second.Downloaded)
	}
	if second.DownloadedClips != 2 || second.DownloadedFolders != 1 || len(second.Items) != 3 {
		t.Fatalf("downloaded history=%+v", second)
	}
	folders, err := bStore.ListFolders(ctx)
	if err != nil || len(folders) != 1 || folders[0].Name != "Ideas" {
		t.Fatalf("folders=%+v err=%v", folders, err)
	}
	got, err := bStore.GetSnip(ctx, textID)
	if err != nil || got.Content != clip.Content || got.FolderID == nil || *got.FolderID != folder.ID {
		t.Fatalf("restored text=%+v err=%v", got, err)
	}
	labels, err := bStore.ListLabels(ctx, textID)
	if err != nil || len(labels) != 1 || labels[0] != "launch" {
		t.Fatalf("synced labels=%v err=%v", labels, err)
	}
	asset, err := bStore.GetImageAsset(ctx, imageID)
	if err != nil || !bytes.Equal(asset, pngBytes.Bytes()) {
		t.Fatalf("restored image err=%v", err)
	}
	if err := bStore.RenameSnip(ctx, textID, "Edited on device B"); err != nil {
		t.Fatal(err)
	}
	if err := bStore.AddLabel(ctx, textID, "reviewed"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunWithStorage(ctx, Scope{}, remote); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RunWithStorage(ctx, Scope{}, remote); err != nil {
		t.Fatal(err)
	}
	got, err = aStore.GetSnip(ctx, textID)
	if err != nil || got.Title != "Edited on device B" {
		t.Fatalf("round trip=%+v err=%v", got, err)
	}
	labels, err = aStore.ListLabels(ctx, textID)
	if err != nil || len(labels) != 2 {
		t.Fatalf("round-trip labels=%v err=%v", labels, err)
	}
	if again, err := a.RunWithStorage(ctx, Scope{}, remote); err != nil || again.Uploaded != 0 {
		t.Fatalf("idle device A sync=%+v err=%v", again, err)
	}
	if again, err := b.RunWithStorage(ctx, Scope{}, remote); err != nil || again.Uploaded != 0 {
		t.Fatalf("idle device B sync=%+v err=%v", again, err)
	}
	// The object store must contain ciphertext, never the captured text.
	err = filepath.WalkDir(remote.Root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(clip.Content)) {
			t.Fatalf("plaintext in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestManualWholeFolderLeavesOtherClipsLocal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	remote := syncproto.LocalFS{Root: filepath.Join(root, "drive")}
	user := uuid.New()
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	aID, bID := uuid.New(), uuid.New()
	aPub, aPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	bPub, bPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trusted := map[uuid.UUID]ed25519.PublicKey{aID: aPub, bID: bPub}
	aStore, err := store.Open(ctx, filepath.Join(root, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer aStore.Close()
	bStore, err := store.Open(ctx, filepath.Join(root, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bStore.Close()
	a := &Engine{Local: aStore, Account: testIdentity{user, aID, aPriv, key, trusted}}
	b := &Engine{Local: bStore, Account: testIdentity{user, bID, bPriv, key, trusted}}
	one, err := aStore.CreateFolder(ctx, "Selected", nil)
	if err != nil {
		t.Fatal(err)
	}
	two, err := aStore.CreateFolder(ctx, "Private", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, f := range []snipmodel.Folder{one, two} {
		clip := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: f.Name, Content: f.Name + " content", ContentHash: uuid.NewString(), FolderID: &f.ID, CreatedAt: now, UpdatedAt: now}
		if err := aStore.SaveCaptured(ctx, clip); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := a.RunWithStorage(ctx, Scope{Folder: &one.ID}, remote); err != nil || result.Uploaded != 2 {
		t.Fatalf("folder sync=%+v err=%v", result, err)
	}
	if _, err := b.RunWithStorage(ctx, Scope{}, remote); err != nil {
		t.Fatal(err)
	}
	folders, err := bStore.ListFolders(ctx)
	if err != nil || len(folders) != 1 || folders[0].Name != "Selected" {
		t.Fatalf("remote folders=%+v err=%v", folders, err)
	}
	clips, err := bStore.ListSnips(ctx, store.SnipQuery{Limit: 10})
	if err != nil || len(clips) != 1 || clips[0].Title != "Selected" {
		t.Fatalf("remote clips=%+v err=%v", clips, err)
	}
	if result, err := a.RunWithStorage(ctx, Scope{}, remote); err != nil || result.Uploaded != 2 {
		t.Fatalf("later full sync=%+v err=%v", result, err)
	}
	if _, err := b.RunWithStorage(ctx, Scope{}, remote); err != nil {
		t.Fatal(err)
	}
	clips, err = bStore.ListSnips(ctx, store.SnipQuery{Limit: 10})
	if err != nil || len(clips) != 2 {
		t.Fatalf("full library clips=%+v err=%v", clips, err)
	}
}

func TestSingleClipSyncCarriesItsFolderOnly(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	remote := syncproto.LocalFS{Root: filepath.Join(root, "drive")}
	user := uuid.New()
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	aID, bID := uuid.New(), uuid.New()
	aPub, aPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	bPub, bPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trusted := map[uuid.UUID]ed25519.PublicKey{aID: aPub, bID: bPub}
	aStore, err := store.Open(ctx, filepath.Join(root, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer aStore.Close()
	bStore, err := store.Open(ctx, filepath.Join(root, "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bStore.Close()
	a := &Engine{Local: aStore, Account: testIdentity{user, aID, aPriv, key, trusted}}
	b := &Engine{Local: bStore, Account: testIdentity{user, bID, bPriv, key, trusted}}
	folder, err := aStore.CreateFolder(ctx, "Work", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	chosen := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "chosen", Content: "chosen content", ContentHash: uuid.NewString(), FolderID: &folder.ID, CreatedAt: now, UpdatedAt: now}
	sibling := snipmodel.Snip{ID: uuid.New(), Type: snipmodel.SnipTypeText, Title: "sibling", Content: "sibling content", ContentHash: uuid.NewString(), FolderID: &folder.ID, CreatedAt: now, UpdatedAt: now}
	for _, clip := range []snipmodel.Snip{chosen, sibling} {
		if err := aStore.SaveCaptured(ctx, clip); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := a.RunWithStorage(ctx, Scope{Snip: &chosen.ID}, remote); err != nil || result.Uploaded != 2 {
		t.Fatalf("clip sync=%+v err=%v (want the clip and its folder)", result, err)
	}
	if _, err := b.RunWithStorage(ctx, Scope{}, remote); err != nil {
		t.Fatal(err)
	}
	clips, err := bStore.ListSnips(ctx, store.SnipQuery{Limit: 10})
	if err != nil || len(clips) != 1 || clips[0].Title != "chosen" {
		t.Fatalf("remote clips=%+v err=%v", clips, err)
	}
	folders, err := bStore.ListFolders(ctx)
	if err != nil || len(folders) != 1 || folders[0].Name != "Work" {
		t.Fatalf("remote folders=%+v err=%v", folders, err)
	}
	missing := uuid.New()
	if _, err := a.RunWithStorage(ctx, Scope{Snip: &missing}, remote); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown clip err=%v, want ErrNotFound", err)
	}
}

func TestSyncStatusRecordsOutcome(t *testing.T) {
	ctx := context.Background()
	local, err := store.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	e := &Engine{Local: local}
	if _, err := e.Run(ctx, Scope{}); err == nil {
		t.Fatal("run without Drive should fail")
	}
	status, err := local.GetSyncStatus(ctx)
	if err != nil || status.LastError == "" || status.LastSyncAt != "" {
		t.Fatalf("status after failure=%+v err=%v", status, err)
	}
	if err := local.RecordSyncRun(ctx, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	status, err = local.GetSyncStatus(ctx)
	if err != nil || status.LastError != "" || status.LastSyncAt == "" {
		t.Fatalf("status after success=%+v err=%v", status, err)
	}
}
