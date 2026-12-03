package op_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

// TestCanonicalBytesAreDeterministic is the most important test in this
// package.
//
// Ed25519 signs bytes, so if the encoder ever emitted fields in a
// non-deterministic order every signature would fail to verify on the peer
// device. Go randomizes map iteration order, which is exactly the bug this
// guards against: the encoder walks a fixed slice instead.
func TestCanonicalBytesAreDeterministic(t *testing.T) {
	o := mkOp(t, aliceID, 42, snipUUID, op.KindCreate, fullFields())
	o.BlobRef = "sha256:" + strings.Repeat("ab", 32)

	first := o.CanonicalBytes()
	for i := 0; i < 1000; i++ {
		got := o.CanonicalBytes()
		if !bytes.Equal(got, first) {
			t.Fatalf("encoding %d differs from the first encoding\n first: %x\n  this: %x", i, first, got)
		}
	}
}

// TestTwoDevicesProduceIdenticalBytes is the cross-device half of the same
// guarantee: two devices that build the same logical op must agree on the
// bytes, or one cannot verify the other's signature.
func TestTwoDevicesProduceIdenticalBytes(t *testing.T) {
	// Deliberately different authoring devices and clocks; the op content is
	// what must serialize identically.
	a := mkOp(t, aliceID, 7, snipUUID, op.KindCreate, fullFields())
	b := mkOp(t, aliceID, 7, snipUUID, op.KindCreate, fullFields())

	if !bytes.Equal(a.CanonicalBytes(), b.CanonicalBytes()) {
		t.Fatal("identical ops encoded to different bytes")
	}
	if !op.Equal(a, b) {
		t.Fatal("op.Equal disagreed with byte comparison")
	}
}

// TestRoundTrip checks that decoding is the exact inverse of encoding,
// including the difference between an absent field and a zero-valued one.
func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		op   op.Op
	}{
		{"all fields", mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields())},
		{"title only", mkOp(t, aliceID, 2, snipUUID, op.KindRename, op.Fields{Title: strPtr("x")})},
		{"empty content string", mkOp(t, aliceID, 3, snipUUID, op.KindEdit, op.Fields{Content: strPtr("")})},
		{"pinned false", mkOp(t, aliceID, 4, snipUUID, op.KindEdit, op.Fields{Pinned: boolPtr(false)})},
		{"tombstone", mkOp(t, aliceID, 5, snipUUID, op.KindTrash, op.Fields{Deleted: boolPtr(true)})},
		{
			"unicode content",
			mkOp(t, bobID, 6, snipUUID, op.KindCreate, op.Fields{Content: strPtr("héllo 🌟 مرحبا")}),
		},
		{
			"folder moved to root",
			mkOp(t, bobID, 7, snipUUID, op.KindMove, op.Fields{FolderID: &uuid.Nil}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.op
			decoded, err := op.DecodeOp(o.CanonicalBytes())
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !bytes.Equal(decoded.CanonicalBytes(), o.CanonicalBytes()) {
				t.Fatalf("round trip changed the encoding\n want: %x\n  got: %x",
					o.CanonicalBytes(), decoded.CanonicalBytes())
			}
		})
	}
}

// TestRoundTripPreservesSignature is the case the golden test exists for: a
// signed op must survive transport and re-verify on the far side.
func TestRoundTripPreservesSignature(t *testing.T) {
	pub, priv := newKey(t)

	o := mkOp(t, aliceID, 99, snipUUID, op.KindCreate, fullFields())
	o.BlobRef = "sha256:" + strings.Repeat("cd", 32)
	if err := o.Sign(priv); err != nil {
		t.Fatalf("sign: %v", err)
	}

	decoded, err := op.DecodeOp(o.CanonicalBytes())
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := decoded.Verify(pub); err != nil {
		t.Fatalf("signature did not survive the round trip: %v", err)
	}
	if !decoded.Signed() {
		t.Fatal("Signed() reported false for a signed op")
	}
}

func TestDecodeRejectsMalformed(t *testing.T) {
	good := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields()).CanonicalBytes()

	t.Run("empty", func(t *testing.T) {
		if _, err := op.DecodeOp(nil); err == nil {
			t.Fatal("expected an error for empty input")
		}
	})
	t.Run("bad magic", func(t *testing.T) {
		bad := append([]byte(nil), good...)
		copy(bad, "SNOPX"[0:4])
		bad[0] = 'X'
		if _, err := op.DecodeOp(bad); err == nil {
			t.Fatal("expected an error for bad magic")
		}
	})
	t.Run("unknown version", func(t *testing.T) {
		bad := append([]byte(nil), good...)
		bad[4] = 99
		if _, err := op.DecodeOp(bad); err == nil {
			t.Fatal("expected an error for an unsupported version")
		}
	})
	t.Run("truncated", func(t *testing.T) {
		if _, err := op.DecodeOp(good[:len(good)-3]); err == nil {
			t.Fatal("expected an error for truncated input")
		}
	})
	t.Run("trailing garbage", func(t *testing.T) {
		bad := append(append([]byte(nil), good...), 0xde, 0xad)
		if _, err := op.DecodeOp(bad); err == nil {
			t.Fatal("expected an error for trailing bytes")
		}
	})
}

func TestValidateRejects(t *testing.T) {
	valid := func() op.Op { return mkOp(t, aliceID, 1, snipUUID, op.KindCreate, fullFields()) }

	t.Run("no fields", func(t *testing.T) {
		o := valid()
		o.Fields = op.Fields{}
		if err := o.Validate(); err == nil {
			t.Fatal("expected an error for an op carrying no fields")
		}
	})
	t.Run("zero lamport", func(t *testing.T) {
		o := valid()
		o.Lamport = 0
		if err := o.Validate(); err == nil {
			t.Fatal("expected an error for a zero lamport")
		}
	})
	t.Run("unknown kind", func(t *testing.T) {
		o := valid()
		o.Kind = 200
		if err := o.Validate(); err == nil {
			t.Fatal("expected an error for an unknown kind")
		}
	})
	t.Run("unknown snip type", func(t *testing.T) {
		o := valid()
		bad := snipmodel.SnipType(77)
		o.Fields.Type = &bad
		if err := o.Validate(); err == nil {
			t.Fatal("expected an error for an unknown snip type")
		}
	})
	t.Run("tombstone bundled with content", func(t *testing.T) {
		// A delete that also sets content is ambiguous: it would resurrect the
		// snip on whichever device wins the content field.
		o := valid()
		o.Kind = op.KindTrash
		o.Fields = op.Fields{Deleted: boolPtr(true), Content: strPtr("gone")}
		if err := o.Validate(); err == nil {
			t.Fatal("expected an error for a tombstone that sets another field")
		}
	})
	t.Run("bogus blob ref", func(t *testing.T) {
		for _, ref := range []string{
			"http://evil.example/x",
			"sha256:nothex",
			"sha256:abc", // too short
			strings.Repeat("z", 71),
		} {
			o := valid()
			o.BlobRef = ref
			if err := o.Validate(); err == nil {
				t.Fatalf("expected an error for blob ref %q", ref)
			}
		}
	})
}

func TestBlobRefValidation(t *testing.T) {
	valid := "sha256:" + hex.EncodeToString(bytes.Repeat([]byte{0xAB}, 32))
	if err := op.ValidateBlobRef(valid); err != nil {
		t.Fatalf("expected %q to validate: %v", valid, err)
	}
	if err := op.ValidateBlobRef(""); err != nil {
		t.Fatalf("empty blob ref should be allowed: %v", err)
	}
}

// TestStringOmitsContent guards PROJECT.md §10.1: snip content must never reach
// a log sink, so the debug representation lists field names and nothing more.
func TestStringOmitsContent(t *testing.T) {
	const secret = "sk-live-DO-NOT-LOG-THIS"
	o := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, op.Fields{
		Title:   strPtr(secret),
		Content: strPtr(secret),
	})

	got := o.String()
	if strings.Contains(got, secret) {
		t.Fatalf("String() leaked field content: %s", got)
	}
	if !strings.Contains(got, "title") || !strings.Contains(got, "content") {
		t.Fatalf("String() should still name the fields present: %s", got)
	}
}
