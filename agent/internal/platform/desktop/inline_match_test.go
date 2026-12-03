package desktop

import (
	"strings"
	"testing"
)

func TestInlineMatcherBoundariesAndReset(t *testing.T) {
	var m inlineMatcher
	for _, ch := range ";Design_2 " {
		if got := m.feed(ch); ch == ' ' && got != "design_2" {
			t.Fatalf("match=%q", got)
		}
	}
	for _, ch := range ";unknown" {
		m.feed(ch)
	}
	m.reset() // focus moved before the boundary
	if got := m.feed(' '); got != "" {
		t.Fatalf("stale match=%q", got)
	}
	for _, ch := range ";too.long " {
		if got := m.feed(ch); got != "" {
			t.Fatalf("invalid alias matched: %q", got)
		}
	}
	for _, ch := range ";" + strings.Repeat("a", 33) + " " {
		if got := m.feed(ch); got != "" {
			t.Fatalf("oversize alias matched: %q", got)
		}
	}
}

func TestInlineEditableRoleAndSafeChildTypes(t *testing.T) {
	for _, role := range []string{"textbox", "searchbox", "generic textbox"} {
		if !inlineEditableRole(role) {
			t.Fatalf("editable role %q rejected", role)
		}
	}
	for _, role := range []string{"", "button", "password", "generic", "textbox-button"} {
		if inlineEditableRole(role) {
			t.Fatalf("non-editor role %q accepted", role)
		}
	}
	if !inlineCanInheritEditorRole(50033) || inlineCanInheritEditorRole(50000) || inlineCanInheritEditorRole(50004) {
		t.Fatal("editor child type whitelist changed")
	}
}

func TestInlineLegacyTextRequiresFocusedEditableNonSecretControl(t *testing.T) {
	const focusedText = 0x4 | 0x100000
	if !inlineLegacyTextEligible(0x2a, focusedText) {
		t.Fatal("focused editable MSAA text rejected")
	}
	for _, state := range []uint32{
		0x100000, 0x4, focusedText | 0x1, focusedText | 0x40,
		focusedText | 0x8000, focusedText | 0x20000000,
	} {
		if inlineLegacyTextEligible(0x2a, state) {
			t.Fatalf("unsafe MSAA state %#x accepted", state)
		}
	}
	if inlineLegacyTextEligible(0x2b, focusedText) {
		t.Fatal("non-text MSAA role accepted")
	}
}

func TestInlineEditorFocusRequiresExplicitFocusedAndFocusableEvidence(t *testing.T) {
	if !inlineEditorFocusConfirmed(true, true, true, true, false, true) {
		t.Fatal("focusable editor with focused child rejected")
	}
	if !inlineEditorFocusConfirmed(true, true, false, true, true, true) {
		t.Fatal("focused, focusable child of editor rejected")
	}
	for _, evidence := range [][6]bool{
		{false, true, true, true, true, true},
		{true, false, true, true, true, true},
		{true, true, false, true, false, true},
		{true, true, true, false, true, false},
	} {
		if inlineEditorFocusConfirmed(evidence[0], evidence[1], evidence[2], evidence[3], evidence[4], evidence[5]) {
			t.Fatalf("unverified focus evidence accepted: %v", evidence)
		}
	}
}

func TestInlineMSAAClientOnlySupplementsFocusableEditor(t *testing.T) {
	const state = 0x4 | 0x100000
	if !inlineMSAAClientEditorFocusConfirmed(0x0a, state, true, true, true, true) {
		t.Fatal("focused MSAA client plus focusable UIA child and editor rejected")
	}
	for _, input := range []struct {
		role, state                                              uint32
		childFocusable, childKnown, editorFocusable, editorKnown bool
	}{
		{0x2a, state, true, true, true, true},
		{0x0a, 0x100000, true, true, true, true},
		{0x0a, 0x4, true, true, true, true},
		{0x0a, state | 0x1, true, true, true, true},
		{0x0a, state | 0x40, true, true, true, true},
		{0x0a, state | 0x8000, true, true, true, true},
		{0x0a, state | 0x20000000, true, true, true, true},
		{0x0a, state, false, true, true, true},
		{0x0a, state, true, false, true, true},
		{0x0a, state, true, true, false, true},
		{0x0a, state, true, true, true, false},
	} {
		if inlineMSAAClientEditorFocusConfirmed(input.role, input.state, input.childFocusable, input.childKnown, input.editorFocusable, input.editorKnown) {
			t.Fatalf("unsafe MSAA/UIA combination accepted: %+v", input)
		}
	}
}
