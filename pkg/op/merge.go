package op

import (
	"crypto/ed25519"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/snipwise/pkg/snipmodel"
)

// Clock is a Lamport counter scoped to one device.
//
// It is the only source of ordering in the system. Wall-clock time is carried
// on each op for display but never consulted when resolving conflicts, so two
// devices with badly wrong clocks still converge.
type Clock struct {
	mu      sync.Mutex
	lamport uint64
	device  uuid.UUID
}

// NewClock returns a clock for the given device, starting at zero.
func NewClock(device uuid.UUID) *Clock {
	return &Clock{device: device}
}

// Device returns the device id this clock stamps onto ops.
func (c *Clock) Device() uuid.UUID { return c.device }

// Next advances and returns the counter. Every op this device authors must get
// its Lamport from here and nowhere else.
func (c *Clock) Next() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lamport++
	return c.lamport
}

// Observe merges a remote counter into the local one, so that ops this device
// writes afterwards sort after everything it has seen.
func (c *Clock) Observe(remote uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if remote > c.lamport {
		c.lamport = remote
	}
}

// Current returns the counter without advancing it.
func (c *Clock) Current() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lamport
}

// conflictError reports two ops from the same device claiming the same
// (lamport, field) with different values. A well-behaved device cannot produce
// this, because its clock is monotonic and each counter is handed out once.
// Seeing it means a bug or a replay, so it is surfaced rather than resolved
// arbitrarily.
type conflictError struct {
	Entity   uuid.UUID
	Field    Field
	Incoming ulid.ULID
	Held     ulid.ULID
}

func (e *conflictError) Error() string {
	return fmt.Sprintf(
		"op: unresolvable conflict on %s of entity %s: ops %s and %s claim the same lamport with different values",
		e.Field, e.Entity, e.Incoming, e.Held,
	)
}

// Stamp is the ordering key for one field of one entity.
type Stamp struct {
	Lamport uint64
	Device  uuid.UUID
}

// After reports whether s sorts strictly after other. Lamport dominates;
// device id breaks ties so that every device computes the same winner without
// coordination.
func (s Stamp) After(other Stamp) bool {
	if s.Lamport != other.Lamport {
		return s.Lamport > other.Lamport
	}
	return s.Device.String() > other.Device.String()
}

// entity is the merged per-snip state held by a State.
type entity struct {
	isFolder bool
	fields   Fields
	stamps   map[Field]Stamp
	// author records which op last won each field, so a conflict can name both
	// sides instead of just the incoming one.
	author map[Field]ulid.ULID

	// blobRef is merged with the same rule as a field, but tracked separately
	// because it is a top-level op field rather than a snip attribute.
	blobRef   string
	blobStamp Stamp
	blobSet   bool

	createdAt time.Time
	updatedAt time.Time
}

// deviceProgress tracks which lamport counters have been observed from one
// device, so drops can be detected.
type deviceProgress struct {
	max     uint64
	present map[uint64]struct{}
}

// State is the folded read model produced by applying ops.
//
// It is deliberately not a database. The agent persists ops and folds them into
// SQLite; State is the pure in-memory merge used by the sync engine, the IPC
// layer, and every test that needs to reason about convergence.
type State struct {
	entities  map[uuid.UUID]*entity
	seen      map[ulid.ULID]struct{}
	perDevice map[uuid.UUID]*deviceProgress
	clock     *Clock
}

// NewState returns an empty state. clock may be nil when the state is only
// used for verification and gap analysis, never for authoring.
func NewState(clock *Clock) *State {
	return &State{
		entities:  make(map[uuid.UUID]*entity),
		seen:      make(map[ulid.ULID]struct{}),
		perDevice: make(map[uuid.UUID]*deviceProgress),
		clock:     clock,
	}
}

// Apply folds one op into the state.
//
// It is idempotent and order-independent: the result depends only on the set of
// ops applied, never on the order they arrived in or how many times. That is
// the property the whole sync design rests on, so the merge tests assert it
// directly instead of inferring it.
func (s *State) Apply(o Op) error {
	if err := o.Validate(); err != nil {
		return err
	}
	if _, dup := s.seen[o.ID]; dup {
		return nil
	}
	s.seen[o.ID] = struct{}{}

	if s.clock != nil {
		s.clock.Observe(o.Lamport)
	}
	s.trackProgress(o)

	e, ok := s.entities[o.Entity]
	if !ok {
		e = &entity{
			stamps: make(map[Field]Stamp),
			author: make(map[Field]ulid.ULID),
		}
		s.entities[o.Entity] = e
	}
	isFolderOp := o.Kind >= KindFolderCreate
	if ok && e.isFolder != isFolderOp {
		return fmt.Errorf("op: entity %s changes type", o.Entity)
	}
	e.isFolder = isFolderOp

	candidate := Stamp{Lamport: o.Lamport, Device: o.DeviceID}

	for _, f := range fieldSeq {
		value, has := o.Fields.Get(f)
		if !has {
			continue
		}
		existing, stamped := e.stamps[f]
		switch {
		case !stamped || candidate.After(existing):
			if err := e.fields.Set(f, value); err != nil {
				return fmt.Errorf("op %s: %w", o.ID, err)
			}
			e.stamps[f] = candidate
			e.author[f] = o.ID
		case candidate == existing && !sameValue(e, f, value):
			return &conflictError{
				Entity:   o.Entity,
				Field:    f,
				Incoming: o.ID,
				Held:     e.author[f],
			}
		}
	}

	// Blob ref merges by the same rule, tracked outside Fields.
	if o.BlobRef != "" {
		if !e.blobSet || candidate.After(e.blobStamp) {
			e.blobRef = o.BlobRef
			e.blobStamp = candidate
			e.blobSet = true
		}
	}

	if o.Kind == KindCreate || o.Kind == KindFolderCreate {
		if e.createdAt.IsZero() || o.Time().Before(e.createdAt) {
			e.createdAt = o.Time()
		}
	}
	if o.Time().After(e.updatedAt) {
		e.updatedAt = o.Time()
	}
	return nil
}

// ApplyAll folds a batch, stopping at the first error.
func (s *State) ApplyAll(ops []Op) error {
	for _, o := range ops {
		if err := s.Apply(o); err != nil {
			return err
		}
	}
	return nil
}

// ApplyVerified folds a batch only if every op in it verifies against the
// public key registered for its device.
//
// Verification happens up front, before any state changes, so a batch
// containing a single forged op is rejected whole rather than leaving the
// state half-applied. This is the enforcement point for PROJECT.md §5.3.
func (s *State) ApplyVerified(ops []Op, keyFor func(deviceID uuid.UUID) (ed25519.PublicKey, error)) error {
	if err := verifyAll(ops, keyFor); err != nil {
		return err
	}
	return s.ApplyAll(ops)
}

// trackProgress records a lamport for gap detection.
func (s *State) trackProgress(o Op) {
	p, ok := s.perDevice[o.DeviceID]
	if !ok {
		p = &deviceProgress{present: make(map[uint64]struct{})}
		s.perDevice[o.DeviceID] = p
	}
	p.present[o.Lamport] = struct{}{}
	if o.Lamport > p.max {
		p.max = o.Lamport
	}
}

// Gaps returns, per device, the lamport counters never observed between 1 and
// the highest seen.
//
// A non-empty result means the relay dropped ops. This is the observable
// consequence of PROJECT.md §5.3: the server may drop, and a device can prove
// it happened, but it cannot forge.
func (s *State) Gaps() map[uuid.UUID][]uint64 {
	out := make(map[uuid.UUID][]uint64, len(s.perDevice))
	for device, p := range s.perDevice {
		var missing []uint64
		for i := uint64(1); i <= p.max; i++ {
			if _, ok := p.present[i]; !ok {
				missing = append(missing, i)
			}
		}
		if len(missing) > 0 {
			out[device] = missing
		}
	}
	return out
}

// HasGaps reports whether any device has missing counters.
func (s *State) HasGaps() bool { return len(s.Gaps()) > 0 }

// Len returns the number of entities holding any merged field, tombstoned ones
// included. Tombstones are retained so a delete propagates to devices that have
// been offline; they are filtered at read time, not here.
func (s *State) Len() int { return len(s.entities) }

// Snips materializes the merged state into domain read models, newest first.
//
// Field-level (lamport, device) metadata is deliberately not exposed: callers
// get a clean domain object and no way to accidentally couple themselves to
// merge internals.
func (s *State) Snips() []snipmodel.Snip {
	out := make([]snipmodel.Snip, 0, len(s.entities))
	for id, e := range s.entities {
		if e.isFolder {
			continue
		}
		snip := snipmodel.Snip{
			ID:        id,
			CreatedAt: e.createdAt,
			UpdatedAt: e.updatedAt,
			FolderID:  e.fields.FolderID,
			BlobRef:   e.blobRef,
			Content:   deref(e.fields.Content),
			Title:     deref(e.fields.Title),
			Pinned:    derefBool(e.fields.Pinned),
			Favorite:  derefBool(e.fields.Favorite),
			Deleted:   derefBool(e.fields.Deleted),
		}
		if e.fields.Type != nil {
			snip.Type = *e.fields.Type
		}
		out = append(out, snip)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID.String() > out[j].ID.String()
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Folders materializes signed folder metadata so a selected folder can be
// restored with its clips on a fresh device.
func (s *State) Folders() []snipmodel.Folder {
	out := make([]snipmodel.Folder, 0)
	for id, e := range s.entities {
		if !e.isFolder {
			continue
		}
		out = append(out, snipmodel.Folder{ID: id, Name: deref(e.fields.Title), ParentID: e.fields.FolderID,
			Deleted: derefBool(e.fields.Deleted), CreatedAt: e.createdAt, UpdatedAt: e.updatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	return out
}

// Labels returns the winning encrypted label-list field for a clip.
func (s *State) Labels(id uuid.UUID) (string, bool) {
	e, ok := s.entities[id]
	if !ok || e.isFolder || e.fields.Labels == nil {
		return "", false
	}
	return *e.fields.Labels, true
}

// VisibleSnips returns only snips that are not tombstoned, which is what a
// dashboard listing should show.
func (s *State) VisibleSnips() []snipmodel.Snip {
	all := s.Snips()
	out := make([]snipmodel.Snip, 0, len(all))
	for _, s := range all {
		if s.Visible() {
			out = append(out, s)
		}
	}
	return out
}

// ApplyOrderIndependent folds the same ops in every permutation and fails if
// any two runs disagree. It is the cheapest way to keep the commutativity
// guarantee honest as field kinds are added.
func ApplyOrderIndependent(ops []Op) error {
	orders := permutations(len(ops))
	var reference []snipmodel.Snip
	for i, order := range orders {
		st := NewState(nil)
		shuffled := make([]Op, 0, len(ops))
		for _, idx := range order {
			shuffled = append(shuffled, ops[idx])
		}
		if err := st.ApplyAll(shuffled); err != nil {
			return fmt.Errorf("permutation %d: %w", i, err)
		}
		got := st.VisibleSnips()
		if i == 0 {
			reference = got
			continue
		}
		if len(got) != len(reference) {
			return fmt.Errorf("permutation %d: got %d snips, want %d", i, len(got), len(reference))
		}
		for j := range got {
			a, b := got[j], reference[j]
			if a.ID != b.ID || a.Content != b.Content || a.Title != b.Title ||
				a.Pinned != b.Pinned || a.Favorite != b.Favorite || a.Deleted != b.Deleted ||
				a.Type != b.Type || !folderEq(a.FolderID, b.FolderID) || a.BlobRef != b.BlobRef {
				return fmt.Errorf("permutation %d: snip %s differs from the reference fold", i, a.ID)
			}
		}
	}
	return nil
}

// permutations returns index permutations of 0..n-1, capped so the helper stays
// usable as the op count grows.
func permutations(n int) [][]int {
	if n > 6 {
		n = 6
	}
	out := [][]int{}
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	var rec func(k int)
	rec = func(k int) {
		if len(out) >= 720 { // 6!
			return
		}
		if k == n {
			cp := make([]int, n)
			copy(cp, idx)
			out = append(out, cp)
			return
		}
		for i := k; i < n; i++ {
			idx[k], idx[i] = idx[i], idx[k]
			rec(k + 1)
			idx[k], idx[i] = idx[i], idx[k]
		}
	}
	rec(0)
	return out
}

// sameValue reports whether the field already merged into e equals value.
func sameValue(e *entity, f Field, value any) bool {
	existing, ok := e.fields.Get(f)
	if !ok {
		return false
	}
	switch f {
	case FieldFolderID:
		a, b := existing.(uuid.UUID), value.(uuid.UUID)
		return a == b
	case FieldTitle, FieldContent:
		return existing.(string) == value.(string)
	case FieldType:
		return existing.(snipmodel.SnipType) == value.(snipmodel.SnipType)
	default:
		return existing.(bool) == value.(bool)
	}
}

func folderEq(a, b *uuid.UUID) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	default:
		return *a == *b
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefBool(b *bool) bool {
	if b == nil {
		return false
	}
	return *b
}
