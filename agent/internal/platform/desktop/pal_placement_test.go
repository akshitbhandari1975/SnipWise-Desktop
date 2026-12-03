//go:build windows

package desktop

import (
	"testing"

	"github.com/snipwise/agent/internal/store"
)

func TestPalPlacementRoundTripsAndStaysValid(t *testing.T) {
	for _, value := range []string{"top-left", "top-right", "bottom-left", "bottom-right", "sit:0.2500", "hang:0.5000:140", "free:0.3000:0.6000"} {
		placed := parsePalPlacement(value)
		if !store.ValidMascotPlacement(placed.String()) {
			t.Fatalf("%q -> %q is not a valid stored placement", value, placed.String())
		}
	}
	if got := parsePalPlacement("hang:0.5:999"); got.rope != palRopeMax {
		t.Fatalf("rope should clamp to %v, got %v", palRopeMax, got.rope)
	}
	if got := parsePalPlacement("nonsense"); got.mode != palSit {
		t.Fatalf("unknown placements fall back to sitting, got %v", got.mode)
	}
}

func TestDropPlacementFollowsTheScreenEdges(t *testing.T) {
	work := rect{0, 0, 1920, 1040}
	nearTop := placementForDrop(400, 120, work, 1)
	if nearTop.mode != palHang || nearTop.rope < 100 || nearTop.rope > 120 {
		t.Fatalf("near the top it hangs with a string to the drop point, got %+v", nearTop)
	}
	if shortRope := placementForDrop(400, 20, work, 1); shortRope.rope != palRopeMin {
		t.Fatalf("very close to the top the string is the minimum, got %+v", shortRope)
	}
	if sits := placementForDrop(1500, 1010, work, 1); sits.mode != palSit {
		t.Fatalf("near the bottom it sits, got %+v", sits)
	}
	if floats := placementForDrop(900, 600, work, 1); floats.mode != palFree || floats.y < 0.5 || floats.y > 0.65 {
		t.Fatalf("in the middle it floats where dropped, got %+v", floats)
	}
}
