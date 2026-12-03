package op_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/snipwise/pkg/op"
	"github.com/snipwise/pkg/snipmodel"
)

func TestClockIsMonotonic(t *testing.T) {
	c := op.NewClock(aliceID)
	for want := uint64(1); want <= 5; want++ {
		if got := c.Next(); got != want {
			t.Fatalf("Next() = %d, want %d", got, want)
		}
	}
	if got := c.Current(); got != 5 {
		t.Fatalf("Current() = %d, want 5", got)
	}
}

func TestClockObserveJumpsForward(t *testing.T) {
	c := op.NewClock(aliceID)
	c.Next() // 1
	c.Observe(100)
	if got := c.Next(); got != 101 {
		t.Fatalf("Next() after observing 100 = %d, want 101", got)
	}
	// Observing a lower value must not rewind the clock.
	c.Observe(3)
	if got := c.Current(); got != 101 {
		t.Fatalf("clock rewound to %d after observing a stale value", got)
	}
}

// TestConcurrentEditsToDifferentFieldsBothSurvive is the case per-field LWW
// exists for: two users rename and pin the same snip, neither clobbers the
// other.
func TestConcurrentEditsToDifferentFieldsBothSurvive(t *testing.T) {
	st := op.NewState(nil)

	rename := mkOp(t, aliceID, 10, snipUUID, op.KindRename, op.Fields{Title: strPtr("renamed by alice")})
	pin := mkOp(t, bobID, 10, snipUUID, op.KindPin, op.Fields{Pinned: boolPtr(true)})

	if err := st.ApplyAll([]op.Op{rename, pin}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	snips := st.Snips()
	if len(snips) != 1 {
		t.Fatalf("got %d snips, want 1", len(snips))
	}
	if snips[0].Title != "renamed by alice" {
		t.Errorf("title = %q, want the rename to survive", snips[0].Title)
	}
	if !snips[0].Pinned {
		t.Error("pinned = false, want the pin to survive")
	}
}

// TestHigherLamportWinsTheSameField covers the ordinary conflict.
func TestHigherLamportWinsTheSameField(t *testing.T) {
	st := op.NewState(nil)

	old := mkOp(t, aliceID, 3, snipUUID, op.KindCreate, op.Fields{Content: strPtr("v1")})
	neu := mkOp(t, bobID, 9, snipUUID, op.KindEdit, op.Fields{Content: strPtr("v2")})

	if err := st.ApplyAll([]op.Op{old, neu}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := st.Snips()[0].Content; got != "v2" {
		t.Fatalf("content = %q, want v2 (higher lamport wins)", got)
	}
}

// TestTieBreaksOnDeviceIDAndConverges proves both devices reach the same answer
// without talking to each other, in either delivery order.
func TestTieBreaksOnDeviceIDAndConverges(t *testing.T) {
	a := mkOp(t, aliceID, 5, snipUUID, op.KindEdit, op.Fields{Content: strPtr("from alice")})
	b := mkOp(t, bobID, 5, snipUUID, op.KindEdit, op.Fields{Content: strPtr("from bob")})

	// bob's uuid sorts after alice's, so bob wins the tie.
	forward := op.NewState(nil)
	if err := forward.ApplyAll([]op.Op{a, b}); err != nil {
		t.Fatalf("apply forward: %v", err)
	}
	reverse := op.NewState(nil)
	if err := reverse.ApplyAll([]op.Op{b, a}); err != nil {
		t.Fatalf("apply reverse: %v", err)
	}

	fw := forward.Snips()[0].Content
	rv := reverse.Snips()[0].Content
	if fw != rv {
		t.Fatalf("devices disagreed: %q vs %q", fw, rv)
	}
	if fw != "from bob" {
		t.Fatalf("content = %q, want the higher device id to win the tie", fw)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	create := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, op.Fields{
		Content: strPtr("hello"),
		Type:    typePtr(snipmodel.SnipTypeText),
	})

	once := op.NewState(nil)
	if err := once.Apply(create); err != nil {
		t.Fatalf("apply: %v", err)
	}

	twice := op.NewState(nil)
	for i := 0; i < 5; i++ {
		if err := twice.Apply(create); err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
	}

	if once.Len() != twice.Len() {
		t.Fatalf("re-applying changed state: %d vs %d entities", once.Len(), twice.Len())
	}
	if got := once.Snips()[0]; got.Content != twice.Snips()[0].Content || got.Type != twice.Snips()[0].Type {
		t.Fatal("re-applying changed the folded value")
	}
}

// TestOrderIndependence folds the same op set in every permutation and
// requires identical results. This is the invariant the whole sync design
// depends on, so it is checked exhaustively rather than by example.
func TestOrderIndependence(t *testing.T) {
	ops := []op.Op{
		mkOp(t, aliceID, 1, snipUUID, op.KindCreate, op.Fields{
			Content: strPtr("v1"),
			Type:    typePtr(snipmodel.SnipTypeText),
		}),
		mkOp(t, bobID, 2, snipUUID, op.KindEdit, op.Fields{Content: strPtr("v2")}),
		mkOp(t, aliceID, 3, snipUUID, op.KindPin, op.Fields{Pinned: boolPtr(true)}),
		mkOp(t, bobID, 4, snipUUID, op.KindMove, op.Fields{FolderID: &folderOne}),
		mkOp(t, aliceID, 5, snipUUID, op.KindEdit, op.Fields{Content: strPtr("v3")}),
	}

	if err := op.ApplyOrderIndependent(ops); err != nil {
		t.Fatalf("fold was order dependent: %v", err)
	}
}

// TestTombstoneWinsAndResurrectionIsExplicit covers the delete semantics:
// delete-wins against older edits, and a strictly newer edit brings the snip
// back.
func TestTombstoneWinsAndResurrectionIsExplicit(t *testing.T) {
	t.Run("delete beats an older edit", func(t *testing.T) {
		st := op.NewState(nil)
		edit := mkOp(t, aliceID, 4, snipUUID, op.KindEdit, op.Fields{Content: strPtr("edited")})
		del := mkOp(t, bobID, 8, snipUUID, op.KindTrash, op.Fields{Deleted: boolPtr(true)})

		if err := st.ApplyAll([]op.Op{edit, del}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if got := len(st.VisibleSnips()); got != 0 {
			t.Fatalf("VisibleSnips() = %d, want 0 for a tombstoned snip", got)
		}
		// The tombstone is retained, not discarded, so it can propagate.
		if got := len(st.Snips()); got != 1 {
			t.Fatalf("Snips() = %d, want the tombstone retained", got)
		}
	})

	t.Run("a newer edit resurrects", func(t *testing.T) {
		st := op.NewState(nil)
		del := mkOp(t, bobID, 8, snipUUID, op.KindTrash, op.Fields{Deleted: boolPtr(true)})
		back := mkOp(t, aliceID, 12, snipUUID, op.KindEdit, op.Fields{Content: strPtr("restored")})

		if err := st.ApplyAll([]op.Op{del, back}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		// Deleted was stamped at lamport 8 and nothing has overwritten it, so
		// the snip is still hidden: resurrection must clear the tombstone
		// explicitly rather than happen by accident.
		if got := len(st.VisibleSnips()); got != 0 {
			t.Fatalf("VisibleSnips() = %d, want 0 until the tombstone is explicitly cleared", got)
		}

		undelete := mkOp(t, aliceID, 13, snipUUID, op.KindEdit, op.Fields{Deleted: boolPtr(false)})
		if err := st.Apply(undelete); err != nil {
			t.Fatalf("apply undelete: %v", err)
		}
		if got := len(st.VisibleSnips()); got != 1 {
			t.Fatalf("VisibleSnips() = %d, want 1 after an explicit undelete", got)
		}
	})
}

// TestGapsDetectsDroppedOps is the observable consequence of treating the relay
// as untrusted: a device can prove ops went missing.
func TestGapsDetectsDroppedOps(t *testing.T) {
	st := op.NewState(nil)
	ops := []op.Op{
		mkOp(t, aliceID, 1, snipUUID, op.KindCreate, op.Fields{Content: strPtr("1")}),
		// 2 and 3 are dropped by the relay
		mkOp(t, aliceID, 4, snipUUID, op.KindEdit, op.Fields{Content: strPtr("4")}),
		mkOp(t, aliceID, 5, snipUUID, op.KindEdit, op.Fields{Content: strPtr("5")}),
	}
	if err := st.ApplyAll(ops); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if !st.HasGaps() {
		t.Fatal("HasGaps() = false, want true after the relay dropped ops 2 and 3")
	}
	gaps := st.Gaps()[aliceID]
	if len(gaps) != 2 || gaps[0] != 2 || gaps[1] != 3 {
		t.Fatalf("Gaps() = %v, want [2 3]", gaps)
	}

	// Filling one hole leaves the other visible; gaps are reported per device
	// until the whole range is covered.
	if err := st.Apply(mkOp(t, aliceID, 2, snipUUID, op.KindEdit, op.Fields{Content: strPtr("2")})); err != nil {
		t.Fatalf("apply filler: %v", err)
	}
	remaining := st.Gaps()[aliceID]
	if len(remaining) != 1 || remaining[0] != 3 {
		t.Fatalf("Gaps() = %v, want [3] after filling op 2", remaining)
	}

	if err := st.Apply(mkOp(t, aliceID, 3, snipUUID, op.KindEdit, op.Fields{Content: strPtr("3")})); err != nil {
		t.Fatalf("apply filler: %v", err)
	}
	if st.HasGaps() {
		t.Fatalf("HasGaps() = true once every counter is covered: %v", st.Gaps())
	}
}

// TestConflictingOpsFromOneDeviceAreRejected covers the impossible case: a
// single device handing out the same lamport twice with different values.
func TestConflictingOpsFromOneDeviceAreRejected(t *testing.T) {
	st := op.NewState(nil)

	first := mkOp(t, aliceID, 6, snipUUID, op.KindEdit, op.Fields{Content: strPtr("one")})
	// Same device, same lamport, different ULID and different value.
	second := first
	second.ID = first.ID
	second.ID = mustULID(t, baseTime.Add(1))
	second.Fields = op.Fields{Content: strPtr("two")}

	if err := st.Apply(first); err != nil {
		t.Fatalf("apply first: %v", err)
	}
	if err := st.Apply(second); err == nil {
		t.Fatal("expected a conflict error for a reused lamport with a different value")
	}
}

func TestApplyRejectsInvalidOps(t *testing.T) {
	st := op.NewState(nil)
	bad := mkOp(t, aliceID, 1, snipUUID, op.KindCreate, op.Fields{})
	if err := st.Apply(bad); err == nil {
		t.Fatal("expected Apply to reject an op carrying no fields")
	}
	if st.Len() != 0 {
		t.Fatal("a rejected op must not create an entity")
	}
}

func TestSnipsSortedNewestFirst(t *testing.T) {
	st := op.NewState(nil)
	older := mkOp(t, aliceID, 1, uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000001"), op.KindCreate,
		op.Fields{Content: strPtr("older"), Type: typePtr(snipmodel.SnipTypeText)})
	newer := mkOp(t, aliceID, 2, uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000002"), op.KindCreate,
		op.Fields{Content: strPtr("newer"), Type: typePtr(snipmodel.SnipTypeText)})

	if err := st.ApplyAll([]op.Op{older, newer}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	snips := st.Snips()
	if len(snips) != 2 {
		t.Fatalf("got %d snips, want 2", len(snips))
	}
	if snips[0].Content != "newer" {
		t.Fatalf("first snip = %q, want the newest first", snips[0].Content)
	}
}

func typePtr(v snipmodel.SnipType) *snipmodel.SnipType { return &v }
