package op

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/snipwise/pkg/snipmodel"
)

// Wire format constants. formatVersion is bumped only for a breaking change;
// old versions stay decodable so that a device which has not upgraded can
// still verify ops written by one that has.
const (
	magic         = "SNOP"
	formatVersion = 1

	// blobPrefix is the only accepted blob address scheme.
	blobPrefix = "sha256:"

	sigLen = 64 // Ed25519 signature length
)

// Canonical header layout, in bytes:
//
//	 0..3   magic          "SNOP"
//	 4      version        0x01
//	 5..20  id             ULID, raw 16 bytes
//	21..36  device_id      UUID, raw 16 bytes
//	37..44  lamport        uint64 big-endian
//	45..52  ts             int64 big-endian, milliseconds since epoch
//	53      kind           uint8
//	54..69  entity         UUID, raw 16 bytes
//	70      field mask     uint8, bit i => FieldOrder()[i] is present
//	71..    present fields, in FieldOrder() sequence
//	 ..     blob_ref        uvarint length, then UTF-8 bytes
//
// Every field is big-endian and every length is a uvarint, so the encoding is
// byte-identical on any platform and any Go version. Do not "simplify" this
// into JSON: signatures are computed over these bytes, and a reordering in a
// future refactor would silently invalidate every op ever written.
const canonicalHeaderLen = 71

// Decode errors.
var (
	ErrBadMagic     = errors.New("op: bad magic")
	ErrBadVersion   = errors.New("op: unsupported format version")
	ErrTruncated    = errors.New("op: truncated encoding")
	ErrBadUTF8      = errors.New("op: string field is not valid UTF-8")
	ErrFieldMask    = errors.New("op: field mask references an unknown field")
	ErrBadSignature = errors.New("op: signature is not 64 bytes")
)

// CanonicalBytes returns the deterministic serialization of o, signature
// included.
//
// Determinism is the whole point of this function. Two calls on an equal Op
// always return equal slices, and two devices that build the same logical op
// produce the same bytes, so one device's signature verifies on the other.
func (o Op) CanonicalBytes() []byte {
	buf := make([]byte, 0, canonicalHeaderLen+64)

	var scratch [binary.MaxVarintLen64]byte

	// header
	buf = append(buf, magic...)
	buf = append(buf, formatVersion)
	buf = append(buf, o.ID[:]...)
	buf = append(buf, o.DeviceID[:]...)

	buf = binary.BigEndian.AppendUint64(buf, o.Lamport)
	buf = binary.BigEndian.AppendUint64(buf, uint64(o.TS))
	buf = append(buf, uint8(o.Kind))
	buf = append(buf, o.Entity[:]...)

	// presence mask
	var mask uint8
	for i, f := range fieldSeq {
		if _, ok := o.Fields.Get(f); ok {
			mask |= 1 << uint(i)
		}
	}
	buf = append(buf, mask)

	// present fields, canonical order
	for _, f := range fieldSeq {
		v, ok := o.Fields.Get(f)
		if !ok {
			continue
		}
		switch f {
		case FieldTitle:
			buf = appendString(buf, v.(string), scratch[:])
		case FieldContent:
			buf = appendString(buf, v.(string), scratch[:])
		case FieldType:
			buf = append(buf, uint8(v.(snipmodel.SnipType)))
		case FieldFolderID:
			id := v.(uuid.UUID)
			buf = append(buf, id[:]...)
		case FieldPinned:
			buf = appendBounded(buf, v.(bool))
		case FieldFavorite:
			buf = appendBounded(buf, v.(bool))
		case FieldDeleted:
			buf = appendBounded(buf, v.(bool))
		case FieldLabels:
			buf = appendString(buf, v.(string), scratch[:])
		}
	}

	// blob ref
	buf = appendString(buf, o.BlobRef, scratch[:])

	// signature, verbatim
	buf = append(buf, o.Sig...)

	return buf
}

// appendString writes a uvarint length followed by the UTF-8 bytes.
func appendString(dst []byte, s string, scratch []byte) []byte {
	n := binary.PutUvarint(scratch, uint64(len(s)))
	dst = append(dst, scratch[:n]...)
	return append(dst, s...)
}

// appendBounded writes a bool as exactly one byte. Encoding it as a single
// byte rather than Go's string form keeps the wire format stable and keeps
// decoders from having to special-case "true"/"false"/"1".
func appendBounded(dst []byte, b bool) []byte {
	if b {
		return append(dst, 1)
	}
	return append(dst, 0)
}

// DecodeOp parses the output of CanonicalBytes.
//
// It is strict on purpose: an op that does not round-trip exactly is a
// correctness bug or a tampering attempt, and silently accepting a partial
// parse would let a malformed op merge garbage into a device's state.
func DecodeOp(b []byte) (Op, error) {
	var o Op

	if len(b) < canonicalHeaderLen {
		return o, fmt.Errorf("%w: got %d bytes, need at least %d", ErrTruncated, len(b), canonicalHeaderLen)
	}
	if string(b[0:4]) != magic {
		return o, fmt.Errorf("%w: %q", ErrBadMagic, b[0:4])
	}
	if b[4] != formatVersion {
		return o, fmt.Errorf("%w: %d", ErrBadVersion, b[4])
	}

	copy(o.ID[:], b[5:21])
	copy(o.DeviceID[:], b[21:37])
	o.Lamport = binary.BigEndian.Uint64(b[37:45])
	o.TS = int64(binary.BigEndian.Uint64(b[45:53]))
	o.Kind = Kind(b[53])
	copy(o.Entity[:], b[54:70])
	mask := b[70]

	rest := b[canonicalHeaderLen:]

	// fields, in canonical order
	for i, f := range fieldSeq {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		var err error
		rest, err = o.Fields.decodeField(f, rest)
		if err != nil {
			return Op{}, err
		}
	}

	// blob ref
	ref, rest, err := readString(rest)
	if err != nil {
		return Op{}, err
	}
	o.BlobRef = ref

	// everything left is the signature
	o.Sig = append([]byte(nil), rest...)

	if err := o.Validate(); err != nil {
		return Op{}, err
	}
	return o, nil
}

// decodeField consumes the wire bytes for one present field and returns the
// remainder.
func (f *Fields) decodeField(field Field, b []byte) ([]byte, error) {
	switch field {
	case FieldTitle:
		s, rest, err := readString(b)
		if err != nil {
			return nil, err
		}
		f.Title = &s
		return rest, nil

	case FieldContent:
		s, rest, err := readString(b)
		if err != nil {
			return nil, err
		}
		f.Content = &s
		return rest, nil

	case FieldType:
		if len(b) < 1 {
			return nil, fmt.Errorf("%w: reading field %s", ErrTruncated, field)
		}
		t := snipmodel.SnipType(b[0])
		if !t.Valid() {
			return nil, fmt.Errorf("%w: %d", ErrInvalidType, uint8(t))
		}
		f.Type = &t
		return b[1:], nil

	case FieldFolderID:
		if len(b) < 16 {
			return nil, fmt.Errorf("%w: reading field %s", ErrTruncated, field)
		}
		var id uuid.UUID
		copy(id[:], b[:16])
		f.FolderID = &id
		return b[16:], nil

	case FieldPinned:
		v, rest, err := readBool(b, field)
		if err != nil {
			return nil, err
		}
		f.Pinned = &v
		return rest, nil

	case FieldFavorite:
		v, rest, err := readBool(b, field)
		if err != nil {
			return nil, err
		}
		f.Favorite = &v
		return rest, nil

	case FieldDeleted:
		v, rest, err := readBool(b, field)
		if err != nil {
			return nil, err
		}
		f.Deleted = &v
		return rest, nil
	case FieldLabels:
		s, rest, err := readString(b)
		if err != nil {
			return nil, err
		}
		f.Labels = &s
		return rest, nil

	default:
		return nil, fmt.Errorf("%w: %d", ErrFieldMask, uint8(field))
	}
}

// readBool reads a single byte that must be 0 or 1.
func readBool(b []byte, field Field) (bool, []byte, error) {
	if len(b) < 1 {
		return false, nil, fmt.Errorf("%w: reading field %s", ErrTruncated, field)
	}
	switch b[0] {
	case 0:
		return false, b[1:], nil
	case 1:
		return true, b[1:], nil
	default:
		return false, nil, fmt.Errorf("op: field %s: want 0 or 1, got %d", field, b[0])
	}
}

// readString reads a uvarint length followed by that many bytes, validates
// UTF-8, and returns the string plus the remainder of the buffer.
func readString(b []byte) (s string, rest []byte, err error) {
	n, consumed := binary.Uvarint(b)
	if consumed <= 0 {
		return "", nil, fmt.Errorf("%w: reading string length", ErrTruncated)
	}
	b = b[consumed:]
	if uint64(len(b)) < n {
		return "", nil, fmt.Errorf("%w: string wants %d bytes, have %d", ErrTruncated, n, len(b))
	}
	if !utf8.Valid(b[:n]) {
		return "", nil, ErrBadUTF8
	}
	return string(b[:n]), b[n:], nil
}

// validateBlobRef enforces the single accepted address format. Being strict
// here is what stops a malicious peer from steering a device into fetching
// from an unexpected scheme.
func validateBlobRef(ref string) error {
	if len(ref) != len(blobPrefix)+64 {
		return fmt.Errorf("%w: %q has length %d", ErrBadBlobRef, ref, len(ref))
	}
	if ref[:len(blobPrefix)] != blobPrefix {
		return fmt.Errorf("%w: %q", ErrBadBlobRef, ref)
	}
	if _, err := hex.DecodeString(ref[len(blobPrefix):]); err != nil {
		return fmt.Errorf("%w: %q is not hex", ErrBadBlobRef, ref)
	}
	return nil
}

// ValidateBlobRef is the exported form of the address check, for callers that
// receive blob references outside of an op. An empty reference is valid and
// means the op carries no blob.
func ValidateBlobRef(ref string) error {
	if ref == "" {
		return nil
	}
	return validateBlobRef(ref)
}

// ULIDFromBytes builds a ULID from its 16-byte wire form.
func ULIDFromBytes(b []byte) (ulid.ULID, error) {
	var id ulid.ULID
	if len(b) != 16 {
		return id, fmt.Errorf("%w: ulid wants 16 bytes, got %d", ErrTruncated, len(b))
	}
	copy(id[:], b)
	return id, nil
}
