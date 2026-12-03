//go:build windows

package desktop

// Native notification surfaces (the capture toast and the pal's speech
// bubble) are drawn in Go into premultiplied RGBA and shown through
// UpdateLayeredWindow. Plain GDI painting gave jagged region corners, no
// shadow and fixed pixel sizes that shrank on high-DPI screens; a layered
// bitmap gives anti-aliased edges, soft shadows, fades and per-monitor
// scaling with no new dependency.

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// notice is the only thing a surface can display: fixed, content-free copy
// chosen by the app layer. Clip content never reaches this package's text.
type notice struct{ Title, Body string }

var (
	uiFontsOnce           sync.Once
	uiRegular, uiSemibold *opentype.Font

	monitorFromPoint = user32.NewProc("MonitorFromPoint")
	getDpiForMonitor = syscall.NewLazyDLL("shcore.dll").NewProc("GetDpiForMonitor")
)

// The system UI font is read from the Windows font directory at runtime so
// the bundle carries no font license; a bitmap face is the last resort.
func loadUIFonts() {
	uiFontsOnce.Do(func() {
		dir := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		uiRegular = parseFontFile(filepath.Join(dir, "segoeui.ttf"))
		uiSemibold = parseFontFile(filepath.Join(dir, "seguisb.ttf"))
		if uiSemibold == nil {
			uiSemibold = uiRegular
		}
	})
}

func parseFontFile(path string) *opentype.Font {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil
	}
	return parsed
}

func uiFace(semibold bool, sizePx float64) font.Face {
	loadUIFonts()
	source := uiRegular
	if semibold {
		source = uiSemibold
	}
	if source == nil {
		return basicfont.Face7x13
	}
	face, err := opentype.NewFace(source, &opentype.FaceOptions{Size: sizePx, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return basicfont.Face7x13
	}
	return face
}

// monitorAt returns the work area and DPI scale of the monitor nearest a
// screen point. Scale 1 means 96 DPI.
func monitorAt(x, y int32) (rect, float64) {
	monitor, _, _ := monitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, 2) // MONITOR_DEFAULTTONEAREST
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	work := rect{}
	if monitor != 0 {
		if ok, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			work = info.Work
		}
	}
	if work.Right <= work.Left {
		w, _, _ := getSystemMetrics.Call(smCXScreen)
		h, _, _ := getSystemMetrics.Call(smCYScreen)
		work = rect{0, 0, int32(w), int32(h)}
	}
	scale := 1.0
	var dpiX, dpiY uint32
	if monitor != 0 && getDpiForMonitor.Find() == nil {
		if hr, _, _ := getDpiForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY))); hr == 0 && dpiX > 0 {
			scale = float64(dpiX) / 96
		}
	}
	return work, scale
}

// Surface palette: near-black charcoal without a purple cast, matching the
// app's dark theme, with the pal's coral as the single accent.
var (
	noticeFill   = color.NRGBA{0x1C, 0x1D, 0x20, 0xF5}
	noticeBorder = color.NRGBA{0xFF, 0xFF, 0xFF, 0x1C}
	noticeTitle  = color.NRGBA{0xF5, 0xF5, 0xF4, 0xFF}
	noticeBody   = color.NRGBA{0xA7, 0xAA, 0xB0, 0xFF}
	noticeAccent = color.NRGBA{0xFF, 0x74, 0x52, 0xFF}
	noticeShadow = color.NRGBA{0, 0, 0, 0x60}
)

type bubbleTail int

const (
	tailNone bubbleTail = iota
	tailLeft
	tailRight
)

// renderNotice draws one notice card. The returned image includes a shadow
// margin; tail adds a speech-bubble pointer on that side. Coordinates are
// computed in DIPs and multiplied by scale.
func renderNotice(n notice, scale float64, tail bubbleTail) *image.RGBA {
	s := func(v float64) float64 { return v * scale }
	titleFace := uiFace(true, s(13.5))
	bodyFace := uiFace(false, s(12))
	textW := math.Max(float64(font.MeasureString(titleFace, n.Title).Ceil()), float64(font.MeasureString(bodyFace, n.Body).Ceil()))
	icon := s(24)
	padX, padY, gap := s(12), s(11), s(10)
	cardW := math.Min(math.Max(padX+icon+gap+textW+s(20), s(196)), s(340))
	cardH := s(56)
	margin := s(16)
	tailSize := s(11)
	left := margin
	if tail == tailLeft {
		left += tailSize
	}
	width := int(math.Ceil(cardW + 2*margin + tailSize*boolF(tail != tailNone)))
	height := int(math.Ceil(cardH + 2*margin))
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	x0, y0, x1, y1 := left, margin, left+cardW, margin+cardH
	radius := s(14)
	card := func(x, y float64) float64 { return roundedRectDistance(x, y, x0, y0, x1, y1, radius) }
	cy := (y0 + y1) / 2
	tailShape := func(x, y float64) float64 { return math.Inf(1) }
	switch tail {
	case tailLeft:
		tailShape = triangleDistance(x0+s(6), cy-tailSize*0.8, x0+s(6), cy+tailSize*0.8, x0-tailSize, cy)
	case tailRight:
		tailShape = triangleDistance(x1-s(6), cy-tailSize*0.8, x1-s(6), cy+tailSize*0.8, x1+tailSize, cy)
	}
	shape := func(x, y float64) float64 { return math.Min(card(x, y), tailShape(x, y)) }

	// Soft drop shadow, then a hairline border ring, then the fill.
	blur, offset := s(12), s(4)
	paint(canvas, func(x, y float64) float64 {
		d := shape(x, y-offset)
		if d <= 0 {
			return 1
		}
		t := math.Min(d/blur, 1)
		return (1 - t) * (1 - t)
	}, noticeShadow, false)
	paint(canvas, shape, noticeBorder, true)
	paint(canvas, func(x, y float64) float64 { return shape(x, y) + math.Max(s(1), 1) }, noticeFill, true)

	// Accent disc with a check mark.
	ix, iy := x0+padX+icon/2, cy
	paint(canvas, func(x, y float64) float64 { return math.Hypot(x-ix, y-iy) - icon/2 }, noticeAccent, true)
	stroke := s(1.9)
	check := func(x, y float64) float64 {
		a := segmentDistance(x, y, ix-s(5), iy+s(0.5), ix-s(1.5), iy+s(4))
		b := segmentDistance(x, y, ix-s(1.5), iy+s(4), ix+s(5.5), iy-s(4))
		return math.Min(a, b) - stroke/2
	}
	paint(canvas, check, color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}, true)

	textX := x0 + padX + icon + gap
	maxText := int(x1 - s(14) - textX)
	drawText(canvas, titleFace, fitText(titleFace, n.Title, maxText), textX, y0+padY+s(13), noticeTitle)
	drawText(canvas, bodyFace, fitText(bodyFace, n.Body, maxText), textX, y0+padY+s(30), noticeBody)
	return canvas
}

func boolF(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

// paint composites a color over the canvas. With sdf=true, shape returns a
// signed distance (negative inside) and edges get one pixel of anti-aliasing;
// otherwise shape returns coverage in [0,1] directly.
func paint(canvas *image.RGBA, shape func(x, y float64) float64, c color.NRGBA, sdf bool) {
	b := canvas.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			v := shape(float64(x)+0.5, float64(y)+0.5)
			coverage := v
			if sdf {
				coverage = 0.5 - v
			}
			if coverage <= 0 {
				continue
			}
			blendPixel(canvas, x, y, c, math.Min(coverage, 1))
		}
	}
}

// blendPixel composites a straight-alpha color over premultiplied RGBA.
func blendPixel(canvas *image.RGBA, x, y int, c color.NRGBA, coverage float64) {
	a := float64(c.A) / 255 * coverage
	i := canvas.PixOffset(x, y)
	p := canvas.Pix[i : i+4 : i+4]
	p[0] = uint8(float64(c.R)*a + float64(p[0])*(1-a) + 0.5)
	p[1] = uint8(float64(c.G)*a + float64(p[1])*(1-a) + 0.5)
	p[2] = uint8(float64(c.B)*a + float64(p[2])*(1-a) + 0.5)
	p[3] = uint8(255*a + float64(p[3])*(1-a) + 0.5)
}

func roundedRectDistance(px, py, x0, y0, x1, y1, r float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	dx := math.Abs(px-cx) - ((x1-x0)/2 - r)
	dy := math.Abs(py-cy) - ((y1-y0)/2 - r)
	return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
}

func segmentDistance(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := ((px-ax)*vx + (py-ay)*vy) / (vx*vx + vy*vy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

// triangleDistance is an approximate signed distance: exact enough at the
// edges for one-pixel anti-aliasing.
func triangleDistance(ax, ay, bx, by, cx, cy float64) func(x, y float64) float64 {
	return func(x, y float64) float64 {
		edge := math.Min(segmentDistance(x, y, ax, ay, bx, by), math.Min(segmentDistance(x, y, bx, by, cx, cy), segmentDistance(x, y, cx, cy, ax, ay)))
		d1 := (x-bx)*(ay-by) - (ax-bx)*(y-by)
		d2 := (x-cx)*(by-cy) - (bx-cx)*(y-cy)
		d3 := (x-ax)*(cy-ay) - (cx-ax)*(y-ay)
		neg := d1 < 0 || d2 < 0 || d3 < 0
		pos := d1 > 0 || d2 > 0 || d3 > 0
		if !neg || !pos {
			return -edge
		}
		return edge
	}
}

func drawText(canvas *image.RGBA, face font.Face, text string, x, baseline float64, c color.NRGBA) {
	d := font.Drawer{Dst: canvas, Src: image.NewUniform(c), Face: face, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(baseline * 64)}}
	d.DrawString(text)
}

// fitText ellipsizes a fixed message that would overflow its card.
func fitText(face font.Face, text string, maxWidth int) string {
	if maxWidth <= 0 || font.MeasureString(face, text).Ceil() <= maxWidth {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		if candidate := string(runes) + "…"; font.MeasureString(face, candidate).Ceil() <= maxWidth {
			return candidate
		}
	}
	return text
}

// presentLayered shows a premultiplied RGBA image on a layered window at a
// screen position, multiplied by a constant alpha for fades.
func presentLayered(hwnd uintptr, img *image.RGBA, x, y int32, alpha byte) {
	b := img.Bounds()
	w, h := int32(b.Dx()), int32(b.Dy())
	if hwnd == 0 || w == 0 || h == 0 {
		return
	}
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return
	}
	defer deleteDC.Call(dc)
	info := bitmapInfo{Header: bitmapHeader{Size: uint32(unsafe.Sizeof(bitmapHeader{})), Width: w, Height: -h, Planes: 1, BitCount: 32, Compression: biRGB}}
	var bits uintptr
	bitmap, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == 0 {
		return
	}
	defer deleteObject.Call(bitmap)
	old, _, _ := selectObject.Call(dc, bitmap)
	defer selectObject.Call(dc, old)
	pixels := unsafe.Slice((*byte)(unsafe.Pointer(bits)), int(w*h*4))
	for row := 0; row < int(h); row++ {
		src := img.Pix[row*img.Stride : row*img.Stride+int(w)*4]
		dst := pixels[row*int(w)*4 : (row+1)*int(w)*4]
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
		}
	}
	pos := point{x, y}
	size := winSize{w, h}
	origin := point{}
	blend := blendFunction{Op: 0, Alpha: alpha, Format: acSrcAlpha}
	updateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)), dc,
		uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
}

// easeOutCubic maps animation progress in [0,1] to an eased value.
func easeOutCubic(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	u := 1 - t
	return 1 - u*u*u
}
