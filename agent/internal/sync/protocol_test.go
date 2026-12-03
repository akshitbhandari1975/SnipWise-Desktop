package sync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

func TestTwoDevicesConvergeAndRejectTampering(t *testing.T) {
	ctx := context.Background()
	fs := LocalFS{Root: t.TempDir()}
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
	vaultID := uuid.New()
	a := Vault{ID: vaultID, Key: key, DeviceID: aID, PrivateKey: aPriv, TrustedKeys: trusted, Store: fs}
	b := Vault{ID: vaultID, Key: key, DeviceID: bID, PrivateKey: bPriv, TrustedKeys: trusted, Store: fs}
	entity := uuid.New()
	clockA, clockB := op.NewClock(aID), op.NewClock(bID)
	entropy := ulid.Monotonic(rand.Reader, 0)
	title, content, typ := "Example", "private text", snipmodel.SnipTypeText
	created := op.New(aID, clockA, op.KindCreate, entity, op.Fields{Title: &title, Content: &content, Type: &typ}, "", time.Now(), entropy)
	if err := created.Sign(aPriv); err != nil {
		t.Fatal(err)
	}
	aCursor, err := a.Publish(ctx, []op.Op{created})
	if err != nil {
		t.Fatal(err)
	}
	if retryCursor, err := a.Publish(ctx, []op.Op{created}); err != nil || retryCursor != aCursor {
		t.Fatalf("committed publish retry: %+v %v", retryCursor, err)
	}
	segmentBytes, err := fs.Get(ctx, a.segmentKey(aID, 1))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(segmentBytes, []byte(content)) {
		t.Fatal("plaintext leaked to storage")
	}
	image := []byte("private image bytes")
	ref, err := a.PutBlob(ctx, image)
	if err != nil {
		t.Fatal(err)
	}
	gotImage, err := b.GetBlob(ctx, ref)
	if err != nil || !bytes.Equal(gotImage, image) {
		t.Fatalf("image sync: %v", err)
	}
	otherVault := b
	otherVault.Key = [32]byte{1}
	if _, err := otherVault.GetBlob(ctx, ref); err == nil {
		t.Fatal("wrong vault key decrypted blob")
	}
	team := b
	orgID := uuid.New()
	team.OrganizationID = &orgID
	if team.prefix() == b.prefix() {
		t.Fatal("team and personal vaults share a namespace")
	}
	if _, err := team.GetBlob(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("team vault accessed personal asset: %v", err)
	}
	team.Store = NewDriveStore(nil, nil)
	if _, _, err := team.PullDevice(ctx, aID, Cursor{}); err == nil {
		t.Fatal("team vault accepted personal Drive storage")
	}
	remote, seenA, err := b.PullDevice(ctx, aID, Cursor{})
	if err != nil || len(remote) != 1 || seenA != aCursor {
		t.Fatalf("pull A: ops=%d cursor=%+v err=%v", len(remote), seenA, err)
	}
	clockB.Observe(remote[0].Lamport)
	newTitle := "Renamed offline"
	renamed := op.New(bID, clockB, op.KindRename, entity, op.Fields{Title: &newTitle}, "", time.Now(), entropy)
	if err := renamed.Sign(bPriv); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Publish(ctx, []op.Op{renamed}); err != nil {
		t.Fatal(err)
	}
	bOps, _, err := a.PullDevice(ctx, bID, Cursor{})
	if err != nil || len(bOps) != 1 {
		t.Fatalf("pull B: ops=%d err=%v", len(bOps), err)
	}
	stateA, stateB := op.NewState(nil), op.NewState(nil)
	if err := stateA.ApplyAll(append([]op.Op{created}, bOps...)); err != nil {
		t.Fatal(err)
	}
	if err := stateB.ApplyAll(append(remote, renamed)); err != nil {
		t.Fatal(err)
	}
	if stateA.Snips()[0].Title != newTitle || stateB.Snips()[0].Title != newTitle {
		t.Fatal("devices did not converge")
	}
	if again, _, err := b.PullDevice(ctx, aID, seenA); err != nil || len(again) != 0 {
		t.Fatalf("replay: %d ops, %v", len(again), err)
	}

	// An unrelated organization vault cannot decrypt personal history, even
	// when it is pointed at the same object store and knows the device keys.
	if _, _, err := otherVault.PullDevice(ctx, aID, Cursor{}); err == nil {
		t.Fatal("wrong vault key decrypted history")
	}
	if _, _, err := b.PullDevice(ctx, aID, Cursor{Seq: 2}); err == nil {
		t.Fatal("head rollback went undetected")
	}

	path, err := fs.path(a.segmentKey(aID, 1))
	if err != nil {
		t.Fatal(err)
	}
	segmentBytes[len(segmentBytes)-5] ^= 1
	if err := os.WriteFile(path, segmentBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.PullDevice(ctx, aID, Cursor{}); err == nil {
		t.Fatal("tampered segment accepted")
	}
}

func TestLocalFSRejectsTraversalAndImmutableRewrite(t *testing.T) {
	fs := LocalFS{Root: t.TempDir()}
	ctx := context.Background()
	if err := fs.Put(ctx, "../outside", []byte("x")); err == nil {
		t.Fatal("accepted traversal")
	}
	key := "vaults/v/segments/d/0001.bin"
	if err := fs.Put(ctx, key, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, key, []byte("second")); err == nil {
		t.Fatal("overwrote immutable segment")
	}
	if _, err := fs.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing object: %v", err)
	}
}

type failHeadOnce struct {
	ObjectStore
	failed bool
}

func (s *failHeadOnce) Put(ctx context.Context, key string, data []byte) error {
	if strings.Contains(key, "/heads/") && !s.failed {
		s.failed = true
		return errors.New("simulated disconnect")
	}
	return s.ObjectStore.Put(ctx, key, data)
}

func TestPublishResumesAfterHeadFailure(t *testing.T) {
	ctx := context.Background()
	fs := LocalFS{Root: t.TempDir()}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := uuid.New()
	v := Vault{ID: uuid.New(), Key: [32]byte{1}, DeviceID: device, PrivateKey: priv, TrustedKeys: map[uuid.UUID]ed25519.PublicKey{device: pub}, Store: &failHeadOnce{ObjectStore: fs}}
	title := "recoverable"
	o := op.New(device, op.NewClock(device), op.KindCreate, uuid.New(), op.Fields{Title: &title}, "", time.Now(), ulid.Monotonic(rand.Reader, 0))
	if err := o.Sign(priv); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Publish(ctx, []op.Op{o}); err == nil {
		t.Fatal("expected interrupted head commit")
	}
	if _, err := v.Publish(ctx, []op.Op{o}); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	got, _, err := v.PullDevice(ctx, device, Cursor{})
	if err != nil || len(got) != 1 {
		t.Fatalf("pull after retry: %d ops, %v", len(got), err)
	}
}
