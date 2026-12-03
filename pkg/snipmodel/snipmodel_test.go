package snipmodel_test

import (
	"testing"

	"github.com/snipwise/pkg/snipmodel"
)

func TestSnipTypeValid(t *testing.T) {
	valid := map[snipmodel.SnipType]bool{
		snipmodel.SnipTypeText:  true,
		snipmodel.SnipTypeCode:  true,
		snipmodel.SnipTypeLink:  true,
		snipmodel.SnipTypeColor: true,
		snipmodel.SnipTypeImage: true,
	}
	for _, typ := range []snipmodel.SnipType{
		snipmodel.SnipTypeUnknown, 0, 6, 99, 255,
	} {
		if typ.Valid() {
			t.Errorf("SnipType(%d).Valid() = true, want false", uint8(typ))
		}
	}
	for typ := range valid {
		if !typ.Valid() {
			t.Errorf("SnipType(%d).Valid() = false, want true", uint8(typ))
		}
	}
}

// TestAllSnipTypesMatchesWireOrder pins the enumeration order, because these
// numbers are part of the sync wire format and the UI's filter-chip order.
func TestAllSnipTypesMatchesWireOrder(t *testing.T) {
	all := snipmodel.AllSnipTypes()
	if len(all) != 5 {
		t.Fatalf("AllSnipTypes() returned %d types, want 5", len(all))
	}
	for i := 1; i < len(all); i++ {
		if uint8(all[i-1]) >= uint8(all[i]) {
			t.Fatalf("AllSnipTypes() is not in ascending wire order: %v", all)
		}
	}
}

func TestSnipTypeString(t *testing.T) {
	if got := snipmodel.SnipTypeCode.String(); got != "code" {
		t.Errorf("String() = %q, want %q", got, "code")
	}
	// An unknown value must not panic and must still be debuggable.
	if got := snipmodel.SnipType(200).String(); got != "SnipType(200)" {
		t.Errorf("String() = %q, want %q", got, "SnipType(200)")
	}
}

func TestSnipVisible(t *testing.T) {
	if !(snipmodel.Snip{}).Visible() {
		t.Error("a zero-value snip should be visible")
	}
	if (snipmodel.Snip{Deleted: true}).Visible() {
		t.Error("a tombstoned snip must not be visible")
	}
}
