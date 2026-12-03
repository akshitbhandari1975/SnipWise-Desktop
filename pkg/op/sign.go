package op

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Signing errors.
var (
	ErrNotSigned     = errors.New("op: not signed")
	ErrUnsigned      = errors.New("op: signature is present but empty")
	ErrWrongKeySize  = errors.New("op: ed25519 private key must be 64 bytes")
	ErrBadPubKeySize = errors.New("op: ed25519 public key must be 32 bytes")
)

// SigningBytes returns the exact byte slice a signature covers: the canonical
// encoding with the signature field itself zeroed.
//
// The signature is excluded because it cannot cover itself. Everything else is
// included, so a peer that mutates the lamport counter, the entity, a field
// value, or the blob reference invalidates the signature.
func (o Op) SigningBytes() []byte {
	unsigned := o
	unsigned.Sig = nil
	return unsigned.CanonicalBytes()
}

// Sign attaches an Ed25519 signature produced with priv.
//
// Signing does not mutate the receiver's fields and does not validate; call
// Validate separately if you want a well-formedness check.
func (o *Op) Sign(priv ed25519.PrivateKey) error {
	if len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("%w: got %d", ErrWrongKeySize, len(priv))
	}
	o.Sig = ed25519.Sign(priv, o.SigningBytes())
	return nil
}

// Verify reports whether Sig is a valid signature by pub over the op's
// signing bytes.
//
// This is the check that makes the server an untrusted relay: it may drop or
// replay ops, but it cannot forge one, because only the holder of the device's
// private key can produce a signature that passes here.
func (o Op) Verify(pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: got %d", ErrBadPubKeySize, len(pub))
	}
	if len(o.Sig) == 0 {
		return ErrUnsigned
	}
	if !ed25519.Verify(pub, o.SigningBytes(), o.Sig) {
		return fmt.Errorf("op: signature does not verify for op %s", o.ID)
	}
	return nil
}

// Signed reports whether the op carries a signature.
func (o Op) Signed() bool { return len(o.Sig) > 0 }

// verifyAll checks every op against the public key its DeviceID maps to.
//
// keyFor returns the registered public key for a device. A device with no
// registered key is an error rather than a skip: silently ignoring an op from
// an unknown device would let anyone inject history by claiming an unknown
// device id.
func verifyAll(ops []Op, keyFor func(deviceID uuid.UUID) (ed25519.PublicKey, error)) error {
	for _, o := range ops {
		pub, err := keyFor(o.DeviceID)
		if err != nil {
			return fmt.Errorf("op %s: no public key for device %s: %w", o.ID, o.DeviceID, err)
		}
		if err := o.Verify(pub); err != nil {
			return fmt.Errorf("op %s: %w", o.ID, err)
		}
	}
	return nil
}

// Equal reports whether two ops have identical canonical bytes, signature
// included. Useful in tests and for cheap dedupe on the transport.
func Equal(a, b Op) bool { return bytes.Equal(a.CanonicalBytes(), b.CanonicalBytes()) }
