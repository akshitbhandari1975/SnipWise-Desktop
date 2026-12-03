//go:build windows

package desktop

import "testing"

func TestParseShortcut(t *testing.T) {
	for _, test := range []struct {
		name     string
		modifier uintptr
		key      uintptr
	}{
		{"Win+V", modWin, 'V'},
		{"Ctrl+Shift+V", modControl | modShift, 'V'},
		{"Ctrl+Alt+K", modControl | modAlt, 'K'},
	} {
		chord, ok := parseShortcut(test.name)
		if !ok || chord.modifier != test.modifier || chord.key != test.key {
			t.Fatalf("parse %q: %+v ok=%t", test.name, chord, ok)
		}
	}
	for _, invalid := range []string{"", "V", "Ctrl+", "Ctrl+Shift+1", "Ctrl+Shift+vk"} {
		if _, ok := parseShortcut(invalid); ok {
			t.Fatalf("accepted invalid chord %q", invalid)
		}
	}
}

func TestDockPlacementUsesCurrentMonitorCoordinates(t *testing.T) {
	secondary := rect{Left: -1920, Top: 0, Right: 0, Bottom: 1040}
	if x, y := dockPlacement(secondary, 760, 326, "top"); x != -1340 || y != 8 {
		t.Fatalf("top placement on left monitor = %d,%d", x, y)
	}
	if x, y := dockPlacement(secondary, 760, 326, "bottom"); x != -1340 || y != 706 {
		t.Fatalf("bottom placement on left monitor = %d,%d", x, y)
	}
}

func TestExpandedDockStaysOnCurrentMonitor(t *testing.T) {
	work := rect{Left: -1920, Top: 0, Right: 0, Bottom: 1040}
	for _, original := range []rect{
		{Left: -1340, Top: 8, Right: -580, Bottom: 334},
		{Left: -1340, Top: 706, Right: -580, Bottom: 1032},
	} {
		x, y := expandedDockPosition(original, work, 900, 575)
		if x < work.Left+8 || x+900 > work.Right-8 || y < work.Top+8 || y+575 > work.Bottom-8 {
			t.Fatalf("expanded dock escaped secondary monitor: %d,%d", x, y)
		}
	}
}
