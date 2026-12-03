package desktop

import "testing"

func TestIslandExpansionFitsWorkArea(t *testing.T) {
	for _, work := range [][2]float64{{1920, 1040}, {640, 450}, {320, 240}} {
		edgeW, edgeH := islandSize("edge", false, work[0], work[1])
		peekW, peekH := islandSize("peek", false, work[0], work[1])
		openW, openH := islandSize("open", false, work[0], work[1])
		previewW, previewH := islandSize("open", true, work[0], work[1])
		if edgeW > peekW || edgeH >= peekH || peekW >= openW || peekH >= openH {
			t.Fatal("states do not grow from the same top anchor")
		}
		if openW != previewW || previewH < openH || previewW > work[0] || previewH > work[1] {
			t.Fatal("preview exceeds work area")
		}
	}
}
func TestIslandOutlineKeepsCornersOutsideHitRegion(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 2} {
		for _, size := range [][2]int{{144, 5}, {208, 32}, {920, 278}, {920, 570}} {
			w, h := int(float64(size[0])*scale), int(float64(size[1])*scale)
			points := islandOutline(w, h, scale)
			if len(points) < 40 || points[0].X != 0 || points[1].X != int32(w) {
				t.Fatal("missing top shoulders")
			}
			for _, p := range points {
				if p.X < 0 || p.X > int32(w) || p.Y < 0 || p.Y > int32(h) {
					t.Fatalf("outline out of bounds: %+v", p)
				}
			}
		}
	}
}
