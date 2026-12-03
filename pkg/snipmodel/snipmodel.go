// Package snipmodel holds Snipwise's domain types.
//
// It is deliberately dependency-light and free of sync, storage, and transport
// concerns. Both the agent and the cloud services import it, which is the point:
// PROJECT.md §4.3 requires that the domain model cannot drift between them.
package snipmodel

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// SnipType is the auto-detected classification of a captured clipboard item.
//
// It is a closed set. Every value is assigned a stable wire encoding in
// pkg/op, so these numbers are part of the sync format and must never be
// reused or renumbered.
type SnipType uint8

const (
	SnipTypeUnknown SnipType = 0
	SnipTypeText    SnipType = 1
	SnipTypeCode    SnipType = 2
	SnipTypeLink    SnipType = 3
	SnipTypeColor   SnipType = 4
	SnipTypeImage   SnipType = 5
)

var snipTypeNames = map[SnipType]string{
	SnipTypeUnknown: "unknown",
	SnipTypeText:    "text",
	SnipTypeCode:    "code",
	SnipTypeLink:    "link",
	SnipTypeColor:   "color",
	SnipTypeImage:   "image",
}

func (t SnipType) String() string {
	if name, ok := snipTypeNames[t]; ok {
		return name
	}
	return fmt.Sprintf("SnipType(%d)", uint8(t))
}

// Valid reports whether t is a known, non-zero type.
func (t SnipType) Valid() bool {
	return t >= SnipTypeText && t <= SnipTypeImage
}

// AllSnipTypes returns every valid type in wire-encoding order. Callers that
// render filter chips or a legend should iterate this rather than hardcoding a
// list, so a new type cannot be added in one place and forgotten in another.
func AllSnipTypes() []SnipType {
	return []SnipType{SnipTypeText, SnipTypeCode, SnipTypeLink, SnipTypeColor, SnipTypeImage}
}

// Snip is a captured clipboard item, as materialized from the op log.
//
// This is a read model. It is never the thing that is transmitted: devices
// exchange Op values (see pkg/op) and fold them into this shape locally.
type Snip struct {
	ID       uuid.UUID
	Type     SnipType
	Title    string
	Content  string
	FolderID *uuid.UUID
	Pinned   bool
	Favorite bool
	Deleted  bool

	ContentHash string
	BlobRef     string

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Visible reports whether the snip should appear in normal UI listings.
// Tombstoned snips are retained for sync and audit but are never shown.
func (s Snip) Visible() bool { return !s.Deleted }

// Folder is a user-defined grouping for snips. Folders may nest via ParentID.
type Folder struct {
	ID        uuid.UUID
	Name      string
	ParentID  *uuid.UUID
	Color     string
	Icon      string
	SortOrder int
	Deleted   bool

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Device is a paired machine. The public key is what lets the server verify
// that an op was authored by the device it claims to come from; the server
// never receives, and must never be able to derive, any private key material.
type Device struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Name      string
	OS        string
	PublicKey []byte
	LastSeen  time.Time
	RevokedAt *time.Time
}
