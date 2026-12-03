// Package op defines Snipwise's sync operation format.
//
// An Op is the only thing devices ever exchange. Ops are immutable,
// append-only, and signed; the materialized snip is a local read model folded
// out of them. See PROJECT.md §5 for the design rationale.
//
// Three properties this package must guarantee, in order of importance:
//
//  1. CanonicalBytes is byte-for-byte deterministic. Ed25519 signs bytes, so
//     two devices that construct the same logical op must produce identical
//     bytes or verification fails. Go map iteration order is randomized, so
//     the encoder walks a fixed slice, never a map.
//  2. Apply is idempotent and commutative. A device may receive the same ops
//     twice, or in any order, and converge on the same state.
//  3. Wall-clock time never influences merge outcomes. Ordering comes from the
//     Lamport counter alone, which makes merges immune to clock skew.
package op

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/snipwise/pkg/snipmodel"
)

// Kind is the intent of an op. It exists for human debugging and for cheap
// server-side routing; merge decisions are made from Fields, never from Kind.
type Kind uint8

const (
	KindUnknown      Kind = 0
	KindCreate       Kind = 1
	KindEdit         Kind = 2
	KindTrash        Kind = 3
	KindPin          Kind = 4
	KindMove         Kind = 5
	KindRename       Kind = 6
	KindFolderCreate Kind = 7
	KindFolderRename Kind = 8
	KindFolderTrash  Kind = 9
)

var kindNames = map[Kind]string{
	KindUnknown:      "unknown",
	KindCreate:       "create",
	KindEdit:         "edit",
	KindTrash:        "trash",
	KindPin:          "pin",
	KindMove:         "move",
	KindRename:       "rename",
	KindFolderCreate: "folder_create",
	KindFolderRename: "folder_rename",
	KindFolderTrash:  "folder_trash",
}

func (k Kind) String() string {
	if name, ok := kindNames[k]; ok {
		return name
	}
	return fmt.Sprintf("Kind(%d)", uint8(k))
}

// Valid reports whether k is a known, non-zero intent.
func (k Kind) Valid() bool { return k >= KindCreate && k <= KindFolderTrash }

// Field identifies one mergeable attribute of a snip. Values are stable wire
// encodings and must never be reused.
type Field uint8

const (
	FieldTitle Field = iota + 1
	FieldContent
	FieldType
	FieldFolderID
	FieldPinned
	FieldFavorite
	FieldDeleted
	FieldLabels
)

// fieldName is used in error messages and in the human-readable op dump.
var fieldName = map[Field]string{
	FieldTitle:    "title",
	FieldContent:  "content",
	FieldType:     "type",
	FieldFolderID: "folder_id",
	FieldPinned:   "pinned",
	FieldFavorite: "favorite",
	FieldDeleted:  "deleted",
	FieldLabels:   "labels",
}

func (f Field) String() string {
	if name, ok := fieldName[f]; ok {
		return name
	}
	return fmt.Sprintf("Field(%d)", uint8(f))
}

// Fields is a partial update to a snip. A nil pointer means "this op says
// nothing about that field", which is what makes ops compose: two devices
// editing different fields of the same snip never conflict.
//
// Pointers are used rather than a map so that field values are statically
// typed. A snip's `pinned` can never accidentally arrive as the string "true".
type Fields struct {
	Title    *string
	Content  *string
	Type     *snipmodel.SnipType
	FolderID *uuid.UUID
	Pinned   *bool
	Favorite *bool
	Deleted  *bool
	Labels   *string // canonical JSON string array; app metadata stays encrypted
}

// fieldSeq is the canonical field order used by the encoder.
//
// This is a slice, not a map, and that is load-bearing: Go randomizes map
// iteration order, so a map-driven encoder would emit different bytes on each
// call and every signature would fail to verify. Keep new fields appended
// here so existing encodings stay stable.
var fieldSeq = []Field{
	FieldTitle,
	FieldContent,
	FieldType,
	FieldFolderID,
	FieldPinned,
	FieldFavorite,
	FieldDeleted,
	FieldLabels,
}

// FieldOrder returns the canonical encoding order. Exported for tests and for
// documentation generators that need to describe the wire format.
func FieldOrder() []Field { return append([]Field(nil), fieldSeq...) }

// Get returns the value for f and whether it is present.
func (f Fields) Get(field Field) (any, bool) {
	switch field {
	case FieldTitle:
		if f.Title != nil {
			return *f.Title, true
		}
	case FieldContent:
		if f.Content != nil {
			return *f.Content, true
		}
	case FieldType:
		if f.Type != nil {
			return *f.Type, true
		}
	case FieldFolderID:
		if f.FolderID != nil {
			return *f.FolderID, true
		}
	case FieldPinned:
		if f.Pinned != nil {
			return *f.Pinned, true
		}
	case FieldFavorite:
		if f.Favorite != nil {
			return *f.Favorite, true
		}
	case FieldDeleted:
		if f.Deleted != nil {
			return *f.Deleted, true
		}
	case FieldLabels:
		if f.Labels != nil {
			return *f.Labels, true
		}
	}
	return nil, false
}

// Set stores v into f, which must be one of the pointer fields.
func (f *Fields) Set(field Field, v any) error {
	switch field {
	case FieldTitle:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("field %s: want string, got %T", field, v)
		}
		f.Title = &s
	case FieldContent:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("field %s: want string, got %T", field, v)
		}
		f.Content = &s
	case FieldType:
		t, ok := v.(snipmodel.SnipType)
		if !ok {
			return fmt.Errorf("field %s: want snipmodel.SnipType, got %T", field, v)
		}
		f.Type = &t
	case FieldFolderID:
		id, ok := v.(uuid.UUID)
		if !ok {
			return fmt.Errorf("field %s: want uuid.UUID, got %T", field, v)
		}
		f.FolderID = &id
	case FieldPinned:
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("field %s: want bool, got %T", field, v)
		}
		f.Pinned = &b
	case FieldFavorite:
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("field %s: want bool, got %T", field, v)
		}
		f.Favorite = &b
	case FieldDeleted:
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("field %s: want bool, got %T", field, v)
		}
		f.Deleted = &b
	case FieldLabels:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("field %s: want string, got %T", field, v)
		}
		f.Labels = &s
	default:
		return fmt.Errorf("unknown field %d", uint8(field))
	}
	return nil
}

// Op is a single immutable, signed mutation.
//
// Lamport is the causal clock and is the only input to merge ordering. TS is
// wall-clock milliseconds carried for display and for the server's date filters;
// it must never be used to decide who wins.
type Op struct {
	ID       ulid.ULID
	DeviceID uuid.UUID
	Lamport  uint64
	TS       int64
	Kind     Kind
	Entity   uuid.UUID
	Fields   Fields
	// BlobRef is "" or a "sha256:<hex>" content address. Blobs live outside
	// the op stream so that identical images are stored once across all of a
	// user's devices.
	BlobRef string
	// Sig is an Ed25519 signature over CanonicalBytes of this op with Sig
	// itself excluded. 64 bytes once signed, nil before.
	Sig []byte
}

// Time returns TS as a time.Time in UTC.
func (o Op) Time() time.Time { return time.UnixMilli(o.TS).UTC() }

// String renders the op for logs. It never includes field values: snip content
// must not reach a log sink, per PROJECT.md §10.1.
func (o Op) String() string {
	fields := make([]string, 0, len(fieldSeq))
	for _, f := range fieldSeq {
		if _, ok := o.Fields.Get(f); ok {
			fields = append(fields, f.String())
		}
	}
	return fmt.Sprintf(
		"op{id=%s device=%s lamport=%d kind=%s entity=%s fields=[%s] blob=%s signed=%t}",
		o.ID, o.DeviceID, o.Lamport, o.Kind, o.Entity,
		strings.Join(fields, ","), o.BlobRef, len(o.Sig) > 0,
	)
}

// Errors returned by Validate.
var (
	ErrZeroID        = errors.New("op: id is zero")
	ErrZeroDeviceID  = errors.New("op: device id is zero")
	ErrZeroEntity    = errors.New("op: entity id is zero")
	ErrZeroLamport   = errors.New("op: lamport is zero")
	ErrInvalidKind   = errors.New("op: kind is unknown")
	ErrNoFields      = errors.New("op: carries no fields")
	ErrInvalidType   = errors.New("op: field type is not a known snip type")
	ErrBadBlobRef    = errors.New("op: blob ref must be empty or sha256:<64 hex chars>")
	ErrStampedFields = errors.New("op: tombstone must be the only field it sets")
)

// Validate reports whether the op is internally well-formed.
//
// It checks structure, not authority: use Verify to establish that a
// particular device actually signed it.
func (o Op) Validate() error {
	if o.ID.Compare(ulid.ULID{}) == 0 {
		return ErrZeroID
	}
	if o.DeviceID == uuid.Nil {
		return ErrZeroDeviceID
	}
	if o.Entity == uuid.Nil {
		return ErrZeroEntity
	}
	if o.Lamport == 0 {
		return ErrZeroLamport
	}
	if !o.Kind.Valid() {
		return fmt.Errorf("%w: %d", ErrInvalidKind, uint8(o.Kind))
	}
	if o.Sig != nil && len(o.Sig) != sigLen {
		return fmt.Errorf("%w: got %d bytes", ErrBadSignature, len(o.Sig))
	}
	if o.BlobRef != "" {
		if err := validateBlobRef(o.BlobRef); err != nil {
			return err
		}
	}
	if o.Fields.Type != nil && !o.Fields.Type.Valid() {
		return fmt.Errorf("%w: %d", ErrInvalidType, uint8(*o.Fields.Type))
	}

	set := 0
	for _, f := range fieldSeq {
		if _, ok := o.Fields.Get(f); ok {
			set++
		}
	}
	if set == 0 {
		return ErrNoFields
	}
	if o.Kind >= KindFolderCreate {
		if o.Fields.Content != nil || o.Fields.Type != nil || o.Fields.Pinned != nil || o.Fields.Favorite != nil || o.Fields.Labels != nil || o.BlobRef != "" {
			return errors.New("op: folder operation contains clip fields")
		}
		if o.Kind == KindFolderTrash {
			if o.Fields.Deleted == nil || !*o.Fields.Deleted || set != 1 {
				return ErrStampedFields
			}
		} else if o.Fields.Title == nil || *o.Fields.Title == "" {
			return errors.New("op: folder operation requires a name")
		}
	}

	// A tombstone that also sets content is ambiguous: it would resurrect the
	// snip on a device that wins the content field, which is never intended.
	// Delete and edit are separate ops.
	if o.Fields.Deleted != nil && *o.Fields.Deleted && set > 1 {
		return ErrStampedFields
	}
	return nil
}

// New builds an op, assigning a fresh ULID from the supplied monotonic entropy
// source. Callers pass ulid.Monotonic(rand.Reader, 0) so that ops created inside
// the same millisecond still sort correctly.
func New(device uuid.UUID, clock *Clock, kind Kind, entity uuid.UUID, fields Fields, blobRef string, now time.Time, entropy *ulid.MonotonicEntropy) Op {
	return Op{
		ID:       ulid.MustNew(ulid.Timestamp(now), entropy),
		DeviceID: device,
		Lamport:  clock.Next(),
		TS:       now.UnixMilli(),
		Kind:     kind,
		Entity:   entity,
		Fields:   fields,
		BlobRef:  blobRef,
	}
}
