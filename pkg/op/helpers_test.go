package op_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

// fixtures shared across the test files in this package.

var (
	aliceID   = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	bobID     = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	snipUUID  = uuid.MustParse("33333333-3333-4333-8333-333333333333")
	folderOne = uuid.MustParse("44444444-4444-4444-8444-444444444444")

	baseTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

// fullFields sets every field the encoder knows about, so tests exercise the
// whole field mask rather than the easy path.
func fullFields() op.Fields {
	t := snipmodel.SnipTypeCode
	return op.Fields{
		Title:    strPtr("deploy runbook"),
		Content:  strPtr("kubectl rollout restart deploy/api"),
		Type:     &t,
		FolderID: &folderOne,
		Pinned:   boolPtr(true),
		Favorite: boolPtr(false),
		Deleted:  boolPtr(false),
	}
}

// mkOp builds an op deterministically enough for assertions.
//
// The ULID timestamp comes from baseTime and the entropy half is derived from
// the lamport, so two ops with different lamports always get different ids.
// That matters: State dedupes by op id, so colliding ids would silently make
// every op after the first a no-op and quietly invalidate the merge tests.
func mkOp(t *testing.T, device uuid.UUID, lamport uint64, entity uuid.UUID, kind op.Kind, fields op.Fields) op.Op {
	t.Helper()
	var id ulid.ULID
	if err := id.SetTime(uint64(baseTime.UnixMilli())); err != nil {
		t.Fatalf("set ulid time: %v", err)
	}
	binary.BigEndian.PutUint64(id[6:], fnv1a(device, lamport))
	return op.Op{
		ID:       id,
		DeviceID: device,
		Lamport:  lamport,
		TS:       baseTime.Add(time.Duration(lamport) * time.Second).UnixMilli(),
		Kind:     kind,
		Entity:   entity,
		Fields:   fields,
	}
}

// newKey returns a fresh Ed25519 keypair.
// fnv1a derives op-id entropy from the (device, lamport) pair.
//
// Keying on the pair rather than the lamport alone is required: a lamport is
// only unique within one device, so two devices both at counter 5 would
// otherwise collide and State would treat the second op as a duplicate.
func fnv1a(device uuid.UUID, lamport uint64) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for _, b := range device {
		h ^= uint64(b)
		h *= prime64
	}
	for i := 0; i < 8; i++ {
		h ^= (lamport >> (8 * i)) & 0xff
		h *= prime64
	}
	return h
}

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return pub, priv
}
