package desktop

import "math"

func islandSize(mode string, preview bool, workWidth, workHeight float64) (float64, float64) {
	switch mode {
	case "open":
		h := 326.0
		if preview {
			h = 620
		}
		return math.Max(1, math.Min(920, workWidth-24)), math.Max(1, math.Min(h, workHeight-20))
	case "peek":
		return math.Min(208, workWidth), 32
	default:
		return math.Min(144, workWidth), 5
	}
}

type islandPoint struct{ X, Y int32 }

// Concave shoulders attach the rectangle to the screen edge; lower corners
// turn inward. The region excludes invisible corner pixels from hit testing.
func islandOutline(width, height int, scale float64) []islandPoint {
	w, h := float64(width), float64(height)
	shoulder := math.Min(14*scale, math.Min(w/4, h/2))
	radius := math.Min(22*scale, math.Min(w/4, h/2))
	points := []islandPoint{{0, 0}, {int32(width), 0}}
	add := func(x, y float64) { points = append(points, islandPoint{int32(math.Round(x)), int32(math.Round(y))}) }
	for step := 1; step <= 12; step++ {
		angle := float64(step) * math.Pi / 24
		add(w-shoulder*math.Sin(angle), shoulder-shoulder*math.Cos(angle))
	}
	add(w-shoulder, h-radius)
	for step := 1; step <= 12; step++ {
		angle := float64(step) * math.Pi / 24
		add(w-shoulder-radius+radius*math.Cos(angle), h-radius+radius*math.Sin(angle))
	}
	add(shoulder+radius, h)
	for step := 1; step <= 12; step++ {
		angle := float64(step) * math.Pi / 24
		add(shoulder+radius-radius*math.Sin(angle), h-radius+radius*math.Cos(angle))
	}
	add(shoulder, shoulder)
	for step := 1; step <= 12; step++ {
		angle := float64(step) * math.Pi / 24
		add(shoulder*math.Cos(angle), shoulder-shoulder*math.Sin(angle))
	}
	return points
}
