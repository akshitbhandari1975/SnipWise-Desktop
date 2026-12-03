package op_test

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/snipwise/pkg/op"
)

func mustULID(t *testing.T, ts time.Time) ulid.ULID {
	t.Helper()
	var id ulid.ULID
	if err := id.SetTime(uint64(ts.UnixMilli())); err != nil {
		t.Fatalf("set ulid time: %v", err)
	}
	return id
}

func TestSignAndVerify(t *testing.T) {
	pub, priv := newKey(t)
	o := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields())

	if err := o.Verify(pub); err == nil {
		t.Fatal("an unsigned op must not verify")
	}
	if err := o.Sign(priv); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := o.Verify(pub); err != nil {
		t.Fatalf("a freshly signed op must verify: %v", err)
	}
}

// TestTamperedFieldFailsVerification walks each mutable field and confirms that
// changing it invalidates the signature. If any of these passed, a hostile
// relay could rewrite history.
func TestTamperedFieldFailsVerification(t *testing.T) {
	pub, priv := newKey(t)

	base := func() op.Op {
		o := mkOp(t, aliceID, 4, snipUUID, op.KindCreate, fullFields())
		o.BlobRef = "sha256:" + repeatHex("ab")
		if err := o.Sign(priv); err != nil {
			t.Fatalf("sign: %v", err)
		}
		return o
	}

	mutations := map[string]func(*op.Op){
		"content": func(o *op.Op) { o.Fields.Content = strPtr("tampered") },
		"title":   func(o *op.Op) { o.Fields.Title = strPtr("tampered") },
		"pinned":  func(o *op.Op) { o.Fields.Pinned = boolPtr(false) },
		"folder": func(o *op.Op) {
			other := uuid.MustParse("99999999-9999-4999-8999-999999999999")
			o.Fields.FolderID = &other
		},
		"lamport":     func(o *op.Op) { o.Lamport = 5 },
		"device":      func(o *op.Op) { o.DeviceID = bobID },
		"entity":      func(o *op.Op) { o.Entity = uuid.MustParse("88888888-8888-4888-8888-888888888888") },
		"kind":        func(o *op.Op) { o.Kind = op.KindTrash },
		"blob ref":    func(o *op.Op) { o.BlobRef = "sha256:" + repeatHex("ff") },
		"timestamp":   func(o *op.Op) { o.TS++ },
		"add a field": func(o *op.Op) { o.Fields.Favorite = boolPtr(true) },
	}

	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			o := base()
			if err := o.Verify(pub); err != nil {
				t.Fatalf("baseline op should verify: %v", err)
			}
			mutate(&o)
			if err := o.Verify(pub); err == nil {
				t.Fatalf("mutating %s did not invalidate the signature", name)
			}
		})
	}
}

func TestWrongKeyFails(t *testing.T) {
	_, priv := newKey(t)
	otherPub, _ := newKey(t)

	o := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields())
	if err := o.Sign(priv); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := o.Verify(otherPub); err == nil {
		t.Fatal("an op must not verify under a different key pair")
	}
}

// TestApplyVerifiedRejectsForgedBatch is the enforcement point for the claim
// that the server cannot forge history.
func TestApplyVerifiedRejectsForgedBatch(t *testing.T) {
	alicePub, alicePriv := newKey(t)
	bobPub, _ := newKey(t)

	keys := map[uuid.UUID]ed25519.PublicKey{
		aliceID: alicePub,
		bobID:   bobPub,
	}
	keyFor := func(id uuid.UUID) (ed25519.PublicKey, error) {
		k, ok := keys[id]
		if !ok {
			return nil, errUnknownDevice
		}
		return k, nil
	}

	good := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields())
	if err := good.Sign(alicePriv); err != nil {
		t.Fatalf("sign: %v", err)
	}

	// A hostile relay cannot sign this, because it does not hold alice's key.
	forged := mkOp(t, aliceID, 2, snipUUID, op.KindEdit, op.Fields{Content: strPtr("injected")})

	st := op.NewState(nil)
	err := st.ApplyVerified([]op.Op{good, forged}, keyFor)
	if err == nil {
		t.Fatal("expected the forged op to be rejected")
	}
	// The whole batch is rejected, so the legitimate op must not be applied
	// either. A half-applied batch is a worse outcome than a rejected one.
	if st.Len() != 0 {
		t.Fatalf("a batch containing a forged op left %d entities behind; it should be rejected whole", st.Len())
	}

	// With the forgery removed, the same batch applies cleanly.
	if err := st.ApplyVerified([]op.Op{good}, keyFor); err != nil {
		t.Fatalf("a legitimate batch should apply: %v", err)
	}
	if st.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", st.Len())
	}
}

// TestApplyVerifiedRejectsUnregisteredDevice stops anyone from injecting
// history by claiming a device id the server has never seen.
func TestApplyVerifiedRejectsUnregisteredDevice(t *testing.T) {
	alicePub, alicePriv := newKey(t)
	_ = alicePub

	o := mkOp(t, uuid.MustParse("deadbeef-0000-4000-8000-000000000000"), 1, snipUUID, op.KindCreate, fullFields())
	if err := o.Sign(alicePriv); err != nil {
		t.Fatalf("sign: %v", err)
	}

	st := op.NewState(nil)
	err := st.ApplyVerified([]op.Op{o}, func(uuid.UUID) (ed25519.PublicKey, error) {
		return nil, errUnknownDevice
	})
	if err == nil {
		t.Fatal("expected an op from an unregistered device to be rejected")
	}
}

var errUnknownDevice = errUnknown("device not registered")

type errUnknown string

func (e errUnknown) Error() string { return string(e) }

func repeatHex(b string) string {
	out := make([]byte, 0, 64)
	for len(out) < 64 {
		out = append(out, b[0])
	}
	return string(out)
}
