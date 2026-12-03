package sync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/snipwise/pkg/op"
	"golang.org/x/crypto/chacha20poly1305"
)

const maxSegmentBytes = 8 << 20

// Vault is an isolated encryption and storage namespace. The trusted device
// roster must come from pairing (personal) or authorized membership (team).
// No remote object is allowed to add a key to this roster.
type Vault struct {
	ID uuid.UUID
	// OrganizationID is nil for a personal vault. Team vaults use a separate
	// namespace and must be backed by team-authorized storage.
	OrganizationID *uuid.UUID
	Key            [chacha20poly1305.KeySize]byte
	DeviceID       uuid.UUID
	PrivateKey     ed25519.PrivateKey
	TrustedKeys    map[uuid.UUID]ed25519.PublicKey
	Store          ObjectStore
}

// Cursor must be committed alongside the locally applied ops. A stored cursor
// prevents a provider from silently rolling a device's head backwards.
type Cursor struct {
	Seq     uint64
	Digest  string
	Lamport uint64
}

type head struct {
	Version  int       `json:"version"`
	VaultID  uuid.UUID `json:"vault_id"`
	DeviceID uuid.UUID `json:"device_id"`
	Seq      uint64    `json:"seq"`
	Digest   string    `json:"digest"`
	Lamport  uint64    `json:"lamport"`
	Sig      []byte    `json:"sig,omitempty"`
}

type envelope struct {
	Version    int    `json:"version"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

type segment struct {
	Previous string   `json:"previous"`
	Ops      [][]byte `json:"ops"`
}

func (v Vault) validate() error {
	if v.ID == uuid.Nil || v.DeviceID == uuid.Nil || v.Store == nil {
		return errors.New("sync: vault, device, and storage are required")
	}
	if len(v.PrivateKey) != ed25519.PrivateKeySize {
		return errors.New("sync: device signing key is required")
	}
	if v.Key == ([chacha20poly1305.KeySize]byte{}) {
		return errors.New("sync: vault encryption key is required")
	}
	if v.OrganizationID != nil {
		if *v.OrganizationID == uuid.Nil {
			return errors.New("sync: organization ID is required")
		}
		if _, personalDrive := v.Store.(*DriveStore); personalDrive {
			return errors.New("sync: organization vault cannot use personal Drive storage")
		}
	}
	pub, ok := v.TrustedKeys[v.DeviceID]
	if !ok || !pub.Equal(v.PrivateKey.Public()) {
		return errors.New("sync: local device is not in trusted roster")
	}
	return nil
}

func (v Vault) prefix() string {
	if v.OrganizationID != nil {
		return "orgs/" + v.OrganizationID.String() + "/vaults/" + v.ID.String()
	}
	return "vaults/" + v.ID.String()
}
func (v Vault) headKey(device uuid.UUID) string {
	return v.prefix() + "/heads/" + device.String() + ".json"
}
func (v Vault) segmentKey(device uuid.UUID, seq uint64) string {
	return fmt.Sprintf("%s/segments/%s/%020d.bin", v.prefix(), device, seq)
}

func (h head) signingBytes() ([]byte, error) {
	h.Sig = nil
	return json.Marshal(h)
}

func (v Vault) readHead(ctx context.Context, device uuid.UUID) (head, error) {
	var h head
	pub := v.TrustedKeys[device]
	if len(pub) != ed25519.PublicKeySize {
		return h, errors.New("sync: unknown device")
	}
	b, err := v.Store.Get(ctx, v.headKey(device))
	if err != nil {
		return h, err
	}
	if len(b) > 4096 || json.Unmarshal(b, &h) != nil {
		return h, errors.New("sync: invalid head")
	}
	signed, err := h.signingBytes()
	if err != nil {
		return h, fmt.Errorf("sync: encode head: %w", err)
	}
	if h.Version != 1 || h.VaultID != v.ID || h.DeviceID != device || h.Seq == 0 || len(h.Digest) != 64 || h.Lamport == 0 || !ed25519.Verify(pub, signed, h.Sig) {
		return h, errors.New("sync: head signature or identity invalid")
	}
	return h, nil
}

// Publish writes a single immutable encrypted segment, then its signed head.
// Call only after the local mutation and its durable outbound op are committed.
func (v Vault) Publish(ctx context.Context, ops []op.Op) (Cursor, error) {
	if err := v.validate(); err != nil {
		return Cursor{}, err
	}
	if len(ops) == 0 {
		return Cursor{}, errors.New("sync: empty segment")
	}
	var prior head
	h, err := v.readHead(ctx, v.DeviceID)
	if err == nil {
		prior = h
	} else if !errors.Is(err, ErrNotFound) {
		return Cursor{}, err
	}
	if prior.Seq > 0 && ops[0].Lamport <= prior.Lamport {
		if v.matchesCommitted(ctx, prior, ops) {
			return Cursor{Seq: prior.Seq, Digest: prior.Digest, Lamport: prior.Lamport}, nil
		}
		return Cursor{}, errors.New("sync: pending ops are older than committed head")
	}
	seg := segment{Previous: prior.Digest, Ops: make([][]byte, 0, len(ops))}
	lamport := prior.Lamport
	for _, o := range ops {
		if o.DeviceID != v.DeviceID {
			return Cursor{}, errors.New("sync: foreign op in local segment")
		}
		if err := o.Validate(); err != nil {
			return Cursor{}, err
		}
		if err := o.Verify(v.TrustedKeys[v.DeviceID]); err != nil {
			return Cursor{}, err
		}
		if o.Lamport <= lamport {
			return Cursor{}, errors.New("sync: non-increasing lamport")
		}
		lamport = o.Lamport
		seg.Ops = append(seg.Ops, o.CanonicalBytes())
	}
	plain, err := json.Marshal(seg)
	if err != nil {
		return Cursor{}, err
	}
	if len(plain) > maxSegmentBytes-256 {
		return Cursor{}, errors.New("sync: segment too large")
	}
	seq := prior.Seq + 1
	aead, err := chacha20poly1305.NewX(v.Key[:])
	if err != nil {
		return Cursor{}, err
	}
	segmentKey := v.segmentKey(v.DeviceID, seq)
	wire, err := v.Store.Get(ctx, segmentKey)
	switch {
	case errors.Is(err, ErrNotFound):
		nonce := make([]byte, aead.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return Cursor{}, err
		}
		wire, err = json.Marshal(envelope{Version: 1, Nonce: nonce, Ciphertext: aead.Seal(nil, nonce, plain, v.aad(v.DeviceID, seq))})
		if err != nil {
			return Cursor{}, err
		}
	case err != nil:
		return Cursor{}, err
	default:
		// A previous attempt uploaded the immutable segment but failed to
		// commit its head. Only finish that attempt if its content matches.
		var existing envelope
		if json.Unmarshal(wire, &existing) != nil || existing.Version != 1 || len(existing.Nonce) != aead.NonceSize() {
			return Cursor{}, errors.New("sync: invalid unfinished segment")
		}
		oldPlain, err := aead.Open(nil, existing.Nonce, existing.Ciphertext, v.aad(v.DeviceID, seq))
		if err != nil || !bytes.Equal(oldPlain, plain) {
			return Cursor{}, errors.New("sync: unfinished segment differs from pending ops")
		}
	}
	if len(wire) > maxSegmentBytes {
		return Cursor{}, errors.New("sync: encrypted segment too large")
	}
	digest := sha256.Sum256(wire)
	if err := v.Store.Put(ctx, segmentKey, wire); err != nil {
		return Cursor{}, err
	}
	next := head{Version: 1, VaultID: v.ID, DeviceID: v.DeviceID, Seq: seq, Digest: hex.EncodeToString(digest[:]), Lamport: lamport}
	signed, err := next.signingBytes()
	if err != nil {
		return Cursor{}, err
	}
	next.Sig = ed25519.Sign(v.PrivateKey, signed)
	encoded, err := json.Marshal(next)
	if err != nil {
		return Cursor{}, err
	}
	if err := v.Store.Put(ctx, v.headKey(v.DeviceID), encoded); err != nil {
		return Cursor{}, err
	}
	return Cursor{Seq: seq, Digest: next.Digest, Lamport: lamport}, nil
}

// matchesCommitted handles a lost acknowledgement after the head was written.
// The caller may safely retry the same batch without duplicating an op.
func (v Vault) matchesCommitted(ctx context.Context, h head, ops []op.Op) bool {
	wire, err := v.Store.Get(ctx, v.segmentKey(v.DeviceID, h.Seq))
	if err != nil {
		return false
	}
	digest := sha256.Sum256(wire)
	if hex.EncodeToString(digest[:]) != h.Digest {
		return false
	}
	var env envelope
	if json.Unmarshal(wire, &env) != nil || env.Version != 1 {
		return false
	}
	aead, err := chacha20poly1305.NewX(v.Key[:])
	if err != nil || len(env.Nonce) != aead.NonceSize() {
		return false
	}
	plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, v.aad(v.DeviceID, h.Seq))
	if err != nil {
		return false
	}
	var seg segment
	if json.Unmarshal(plain, &seg) != nil || len(seg.Ops) != len(ops) {
		return false
	}
	for i, o := range ops {
		if o.DeviceID != v.DeviceID || o.Validate() != nil || o.Verify(v.TrustedKeys[v.DeviceID]) != nil || !bytes.Equal(seg.Ops[i], o.CanonicalBytes()) {
			return false
		}
	}
	return true
}

// PullDevice returns verified, decrypted ops since cursor. The caller must
// atomically fold the ops and persist the returned cursor in local SQLite.
func (v Vault) PullDevice(ctx context.Context, device uuid.UUID, cursor Cursor) ([]op.Op, Cursor, error) {
	if err := v.validate(); err != nil {
		return nil, cursor, err
	}
	h, err := v.readHead(ctx, device)
	if errors.Is(err, ErrNotFound) {
		if cursor.Seq != 0 {
			return nil, cursor, errors.New("sync: previously seen head is missing")
		}
		return nil, cursor, nil
	}
	if err != nil {
		return nil, cursor, err
	}
	if h.Seq < cursor.Seq || (h.Seq == cursor.Seq && h.Digest != cursor.Digest) {
		return nil, cursor, errors.New("sync: head rollback or rewrite detected")
	}
	if h.Seq == cursor.Seq {
		return nil, cursor, nil
	}
	aead, err := chacha20poly1305.NewX(v.Key[:])
	if err != nil {
		return nil, cursor, err
	}
	result := make([]op.Op, 0)
	last := cursor
	for seq := cursor.Seq + 1; seq <= h.Seq; seq++ {
		wire, err := v.Store.Get(ctx, v.segmentKey(device, seq))
		if err != nil {
			return nil, cursor, fmt.Errorf("sync: segment %d: %w", seq, err)
		}
		if len(wire) > maxSegmentBytes {
			return nil, cursor, errors.New("sync: oversized segment")
		}
		var env envelope
		if err := json.Unmarshal(wire, &env); err != nil || env.Version != 1 || len(env.Nonce) != aead.NonceSize() {
			return nil, cursor, errors.New("sync: invalid segment envelope")
		}
		plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, v.aad(device, seq))
		if err != nil {
			return nil, cursor, fmt.Errorf("sync: decrypt segment %d: %w", seq, err)
		}
		var seg segment
		if err := json.Unmarshal(plain, &seg); err != nil || seg.Previous != last.Digest || len(seg.Ops) == 0 {
			return nil, cursor, errors.New("sync: broken segment chain")
		}
		for _, raw := range seg.Ops {
			o, err := op.DecodeOp(raw)
			if err != nil {
				return nil, cursor, err
			}
			if o.DeviceID != device {
				return nil, cursor, errors.New("sync: segment author mismatch")
			}
			if err := o.Validate(); err != nil {
				return nil, cursor, err
			}
			if err := o.Verify(v.TrustedKeys[device]); err != nil {
				return nil, cursor, err
			}
			if o.Lamport <= last.Lamport {
				return nil, cursor, errors.New("sync: non-increasing remote lamport")
			}
			last.Lamport = o.Lamport
			result = append(result, o)
		}
		digest := sha256.Sum256(wire)
		last.Seq, last.Digest = seq, hex.EncodeToString(digest[:])
	}
	if last.Digest != h.Digest || last.Lamport != h.Lamport {
		return nil, cursor, errors.New("sync: head does not match segment chain")
	}
	return result, last, nil
}

func (v Vault) aad(device uuid.UUID, seq uint64) []byte {
	aad := make([]byte, 0, 16+16+8+15)
	aad = append(aad, "snipwise-sync-v1"...)
	aad = append(aad, v.ID[:]...)
	aad = append(aad, device[:]...)
	aad = binary.BigEndian.AppendUint64(aad, seq)
	return aad
}
