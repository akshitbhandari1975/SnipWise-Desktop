//go:build windows

package desktop

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// palMode is how the pixel pal rests where the user dropped it.
type palMode uint8

const (
	palSit  palMode = iota // standing on the bottom edge of the screen
	palHang                // hanging from the top edge on a string
	palFree                // floating anywhere on screen
)

// palPlacement is stored as a short string in the device settings:
//
//	sit:<x>            x is the pal's center as a fraction of the work area width
//	hang:<x>:<rope>    rope is the string length in DIPs
//	free:<x>:<y>       x and y are fractions of the work area
//
// The original four corner names stay valid so older settings keep working.
type palPlacement struct {
	mode palMode
	x, y float64
	rope float64
}

const (
	palRopeMin = 18.0
	palRopeMax = 220.0
)

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func parsePalPlacement(value string) palPlacement {
	switch value {
	case "top-left":
		return palPlacement{mode: palHang, x: 0, rope: palRopeDIP}
	case "top-right":
		return palPlacement{mode: palHang, x: 1, rope: palRopeDIP}
	case "bottom-left":
		return palPlacement{mode: palSit, x: 0}
	case "bottom-right":
		return palPlacement{mode: palSit, x: 1}
	}
	parts := strings.Split(value, ":")
	number := func(i int) (float64, bool) {
		if i >= len(parts) {
			return 0, false
		}
		v, err := strconv.ParseFloat(parts[i], 64)
		return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	switch {
	case parts[0] == "sit" && len(parts) == 2:
		if x, ok := number(1); ok {
			return palPlacement{mode: palSit, x: clamp01(x)}
		}
	case parts[0] == "hang" && len(parts) == 3:
		x, okX := number(1)
		rope, okR := number(2)
		if okX && okR {
			return palPlacement{mode: palHang, x: clamp01(x), rope: math.Max(palRopeMin, math.Min(palRopeMax, rope))}
		}
	case parts[0] == "free" && len(parts) == 3:
		x, okX := number(1)
		y, okY := number(2)
		if okX && okY {
			return palPlacement{mode: palFree, x: clamp01(x), y: clamp01(y)}
		}
	}
	return palPlacement{mode: palSit, x: 1}
}

func (p palPlacement) String() string {
	switch p.mode {
	case palHang:
		return fmt.Sprintf("hang:%.4f:%.0f", p.x, p.rope)
	case palFree:
		return fmt.Sprintf("free:%.4f:%.4f", p.x, p.y)
	default:
		return fmt.Sprintf("sit:%.4f", p.x)
	}
}

// placementForDrop decides how the pal rests where it was released: near
// the top edge it hangs, and the string reaches down to where it was let go;
// near the bottom it sits; anywhere else it floats. work is the work area
// and scale the DPI scale; the cursor is in screen pixels.
func placementForDrop(cursorX, cursorY float64, work rect, scale float64) palPlacement {
	width := math.Max(1, float64(work.Right-work.Left))
	height := math.Max(1, float64(work.Bottom-work.Top))
	x := clamp01((cursorX - float64(work.Left)) / width)
	fromTop := (cursorY - float64(work.Top)) / scale
	fromBottom := (float64(work.Bottom) - cursorY) / scale
	switch {
	case fromTop < palRopeMax+palGrabDIP:
		// The cursor holds the clip, so the string is as long as the drop depth.
		return palPlacement{mode: palHang, x: x, rope: math.Max(palRopeMin, math.Min(palRopeMax, fromTop-palGrabDIP))}
	case fromBottom < palHeightDIP*1.1:
		return palPlacement{mode: palSit, x: x}
	default:
		return palPlacement{mode: palFree, x: x, y: clamp01((cursorY - float64(work.Top)) / height)}
	}
}
