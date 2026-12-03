//go:build windows

package desktop

// The pixel pal: a borderless, click-to-drag companion the user can put
// anywhere. Dropped near the top it hangs on a string as long as the drop
// depth, near the bottom it sits, and anywhere else it floats. It reacts after guarded
// captures and speaks short, content-free notices in a speech bubble, which
// replaces the bottom toast while the pal is shown. Everything is drawn into
// premultiplied bitmaps and presented through layered windows, so it scales
// with the monitor's DPI and never activates over the user's app.

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

//go:embed assets/snipwise-pal.png
var palPNG []byte

const (
	palHeightDIP = 112 // character height at 100% scaling
	palMarginDIP = 14
	palRopeDIP   = 30 // string length when hanging from a top corner
	palGrabDIP   = 8  // string length while dangling from the cursor
	palHopRoom   = 18
	// The hole in the clipboard's clip, as a fraction of the sprite's opaque
	// bounds. The string threads through it.
	palHoleX = 0.4766
	palHoleY = 0.125

	wmPalReact      = 0x8020
	wmPalPlace      = 0x8021
	wmPalVisible    = 0x8022
	wmPalSay        = 0x8023
	wmContextMenu   = 0x007B
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmRButtonUp     = 0x0205
	wmMouseMove     = 0x0200
	wmLButtonDblclk = 0x0203
	wsExLayered     = 0x00080000
	ulwAlpha        = 0x00000002
	acSrcAlpha      = 1
	biRGB           = 0
	palMenuSettings = 1
	palMenuHide     = 2
	tpmRightButton  = 0x0002
	tpmReturnCmd    = 0x0100
	tpmNoNotify     = 0x0080

	palTick       = 15 // ms per animation frame
	palHopFor     = 560 * time.Millisecond
	palSwingFor   = 3200 * time.Millisecond
	palBubbleIn   = 160 * time.Millisecond
	palBubbleHold = 2600 * time.Millisecond
	palBubbleOut  = 260 * time.Millisecond
)

var (
	palClassName        = utf16Ptr("SnipWisePixelPal")
	palBubbleClassName  = utf16Ptr("SnipWisePalBubble")
	palWindowProc       = syscall.NewCallback(pixelPalWindowProc)
	createCompatibleDC  = syscall.NewLazyDLL("gdi32.dll").NewProc("CreateCompatibleDC")
	deleteDC            = syscall.NewLazyDLL("gdi32.dll").NewProc("DeleteDC")
	createDIBSection    = syscall.NewLazyDLL("gdi32.dll").NewProc("CreateDIBSection")
	updateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	setCapture          = user32.NewProc("SetCapture")
	createPopupMenu     = user32.NewProc("CreatePopupMenu")
	appendMenuW         = user32.NewProc("AppendMenuW")
	trackPopupMenuEx    = user32.NewProc("TrackPopupMenuEx")
	destroyMenu         = user32.NewProc("DestroyMenu")
	palCurrent          atomic.Pointer[pixelPal]
)

type bitmapHeader struct {
	Size            uint32
	Width           int32
	Height          int32
	Planes          uint16
	BitCount        uint16
	Compression     uint32
	ImageSize       uint32
	XPels           int32
	YPels           int32
	ColorsUsed      uint32
	ColorsImportant uint32
}
type bitmapInfo struct {
	Header bitmapHeader
	Colors [1]uint32
}
type winSize struct{ CX, CY int32 }
type blendFunction struct{ Op, Flags, Alpha, Format byte }

type pixelPal struct {
	hwnd         atomic.Uintptr
	bubble       atomic.Uintptr
	bubbleID     uintptr // the bubble's handle, kept after close for WM_DESTROY
	placement    atomic.Pointer[palPlacement]
	pendingPlace atomic.Pointer[palPlacement]
	visible      atomic.Bool
	pending      atomic.Pointer[notice]
	sprite       *image.NRGBA // cropped to the character's opaque bounds
	onCorner     func(string)
	onOpen       func()
	onSettings   func()
	onHide       func()

	// Fields below are touched only by the pal's message-loop thread.
	pressed     bool
	dragging    bool
	press       point
	last        point
	dragTheta   float64
	hopAt       time.Time
	swingAt     time.Time
	swingAmp    float64
	sayAt       time.Time
	said        notice
	bubbleImg   *image.RGBA
	bubbleScale float64
	bubbleTail  bubbleTail
	scaled      *image.RGBA
	scaledFor   int
	spriteRect  rect // the character's last on-screen bounds, for the bubble
	emote       palEmote
	emoteAt     time.Time
	sleeping    bool
	sleepAt     time.Time
	lastActive  time.Time
}

const (
	palTimerAnim  = 1
	palTimerIdle  = 2
	palTimerSleep = 3
)

// cropOpaque trims the sprite's transparent margin so placement, the
// string's attachment point and the aspect ratio follow the character.
func cropOpaque(src image.Image) *image.NRGBA {
	b := src.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := src.At(x, y).RGBA(); a > 0x8000 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x+1), max(maxY, y+1)
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		minX, minY, maxX, maxY = b.Min.X, b.Min.Y, b.Max.X, b.Max.Y
	}
	out := image.NewNRGBA(image.Rect(0, 0, maxX-minX, maxY-minY))
	xdraw.Draw(out, out.Bounds(), src, image.Pt(minX, minY), xdraw.Src)
	return out
}

func newPixelPal(corner string, onCorner func(string), onOpen, onSettings, onHide func()) *pixelPal {
	decoded, err := png.Decode(bytes.NewReader(palPNG))
	if err != nil {
		return nil
	}
	p := &pixelPal{sprite: cropOpaque(decoded), onCorner: onCorner, onOpen: onOpen, onSettings: onSettings, onHide: onHide}
	initial := parsePalPlacement(corner)
	p.placement.Store(&initial)
	p.visible.Store(true)
	p.lastActive = time.Now()
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		instance, _, _ := getModuleHandleW.Call(0)
		class := wndClass{Style: 0x0008, WndProc: palWindowProc, Instance: instance, ClassName: palClassName} // CS_DBLCLKS
		registerClassW.Call(uintptr(unsafe.Pointer(&class)))
		bubbleClass := wndClass{WndProc: palWindowProc, Instance: instance, ClassName: palBubbleClassName}
		registerClassW.Call(uintptr(unsafe.Pointer(&bubbleClass)))
		hwnd, _, _ := createWindowExW.Call(wsExTool|wsExTopmost|wsExNoActivate|wsExLayered,
			uintptr(unsafe.Pointer(palClassName)), uintptr(unsafe.Pointer(palClassName)), wsPopup,
			0, 0, 1, 1, 0, 0, instance, 0)
		bubble, _, _ := createWindowExW.Call(wsExTool|wsExTopmost|wsExNoActivate|wsExLayered|wsExTransparent,
			uintptr(unsafe.Pointer(palBubbleClassName)), uintptr(unsafe.Pointer(palBubbleClassName)), wsPopup,
			0, 0, 1, 1, 0, 0, instance, 0)
		p.hwnd.Store(hwnd)
		p.bubble.Store(bubble)
		p.bubbleID = bubble
		if hwnd != 0 {
			palCurrent.Store(p)
			p.draw()
			showWindow.Call(hwnd, swShowNoActivate)
			setTimer.Call(hwnd, palTimerIdle, 20000, 0)
		}
		close(ready)
		if hwnd == 0 {
			return
		}
		var msg message
		for {
			result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if result == 0 || result == ^uintptr(0) {
				break
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
		palCurrent.CompareAndSwap(p, nil)
	}()
	<-ready
	if p.hwnd.Load() == 0 {
		return nil
	}
	return p
}

func (p *pixelPal) close() {
	if bubble := p.bubble.Swap(0); bubble != 0 {
		postMessageW.Call(bubble, wmClose, 0, 0)
	}
	if hwnd := p.hwnd.Swap(0); hwnd != 0 {
		postMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

func (p *pixelPal) say(n notice) bool {
	hwnd := p.hwnd.Load()
	if hwnd == 0 || !p.visible.Load() {
		return false
	}
	p.pending.Store(&n)
	ok, _, _ := postMessageW.Call(hwnd, wmPalSay, 0, 0)
	return ok != 0
}
func (p *pixelPal) place(corner string) {
	if hwnd := p.hwnd.Load(); hwnd != 0 {
		next := parsePalPlacement(corner)
		p.pendingPlace.Store(&next)
		postMessageW.Call(hwnd, wmPalPlace, 0, 0)
	}
}
func (p *pixelPal) show(visible bool) {
	if hwnd := p.hwnd.Load(); hwnd != 0 {
		v := uintptr(0)
		if visible {
			v = 1
		}
		postMessageW.Call(hwnd, wmPalVisible, v, 0)
	}
}

// monitor returns the work area and DPI scale of the screen the pal is on.
func (p *pixelPal) monitor() (rect, float64) {
	var bounds rect
	getWindowRect.Call(p.hwnd.Load(), uintptr(unsafe.Pointer(&bounds)))
	return monitorAt((bounds.Left+bounds.Right)/2, (bounds.Top+bounds.Bottom)/2)
}

// sized returns the character downscaled once per size with a proper filter,
// so its pixel outlines survive the 8x reduction.
func (p *pixelPal) sized(height int) *image.RGBA {
	if p.scaled == nil || p.scaledFor != height {
		b := p.sprite.Bounds()
		width := max(1, height*b.Dx()/b.Dy())
		p.scaled = image.NewRGBA(image.Rect(0, 0, width, height))
		xdraw.CatmullRom.Scale(p.scaled, p.scaled.Bounds(), p.sprite, b, xdraw.Src, nil)
		p.scaledFor = height
	}
	return p.scaled
}

// renderHanging draws the character hanging by its clip from a pivot at
// (canvas center, top + pinRoom), rotated by theta, with the string and pin.
func (p *pixelPal) renderHanging(sprite *image.RGBA, rope, theta, scale float64, pin bool) (*image.RGBA, image.Point, image.Point) {
	w, h := float64(sprite.Bounds().Dx()), float64(sprite.Bounds().Dy())
	pinRoom := 4 * scale
	reach := rope + h
	width := int(math.Ceil(2*reach*math.Abs(math.Sin(theta)) + w*1.25 + 2*emotePad*scale))
	height := int(math.Ceil(pinRoom + reach + 4*scale))
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	px, py := float64(width)/2, pinRoom
	sin, cos := math.Sin(theta), math.Cos(theta)
	hx, hy := palHoleX*w, palHoleY*h
	holeX, holeY := px-sin*rope, py+cos*rope
	// The string threads through the clip's hole, so draw it first.
	thread := math.Max(1.6*scale, 1.2)
	paint(canvas, func(x, y float64) float64 {
		return segmentDistance(x, y, px, py-pinRoom, holeX, holeY) - thread/2
	}, ropeColor, true)
	tx := px + cos*(-hx) - sin*(rope-hy)
	ty := py + sin*(-hx) + cos*(rope-hy)
	if math.Abs(theta) < 0.002 {
		// At rest, an integer blit keeps the pixel art crisp.
		at := image.Pt(int(math.Round(tx)), int(math.Round(ty)))
		xdraw.Draw(canvas, sprite.Bounds().Add(at), sprite, image.Point{}, xdraw.Over)
	} else {
		xdraw.BiLinear.Transform(canvas, f64.Aff3{cos, -sin, tx, sin, cos, ty}, sprite, sprite.Bounds(), xdraw.Over, nil)
	}
	if pin {
		pw, ph := 7*scale, 3.5*scale
		paint(canvas, func(x, y float64) float64 {
			return roundedRectDistance(x, y, px-pw, 0, px+pw, ph+pinRoom/2, ph/2)
		}, pinColor, true)
	}
	return canvas, image.Pt(int(px), 0), image.Pt(int(holeX), int(holeY))
}

// emotePad is the room (in DIPs) kept beside and above the character so an
// emote can float over its head.
const emotePad = 26.0

// anchorX keeps the character fully on screen at a fractional position.
func anchorX(work rect, fraction, width, margin float64) float64 {
	left := float64(work.Left) + margin + width/2
	right := float64(work.Right) - margin - width/2
	return left + (right-left)*clamp01(fraction)
}

var (
	ropeColor = color.NRGBA{0x2A, 0x2B, 0x2F, 0xFF} // the sprite's own outline tone
	pinColor  = noticeAccent
)

func (p *pixelPal) swingAngle(now time.Time) float64 {
	t := now.Sub(p.swingAt)
	if t < 0 || t > palSwingFor {
		return 0
	}
	s := t.Seconds()
	return p.swingAmp * math.Exp(-s/0.9) * math.Sin(2*math.Pi*s/1.05)
}

func (p *pixelPal) hopOffset(now time.Time, height float64) float64 {
	t := now.Sub(p.hopAt)
	if t < 0 || t > palHopFor {
		return 0
	}
	u := float64(t) / float64(palHopFor)
	return height * math.Abs(math.Sin(2*math.Pi*u)) * math.Pow(1-u, 1.5)
}

// draw renders the current frame: dangling from the cursor while dragged,
// hanging at a top corner, or sitting (with an optional hop) at a bottom one.
func (p *pixelPal) draw() {
	hwnd := p.hwnd.Load()
	if hwnd == 0 {
		return
	}
	work, scale := p.monitor()
	sprite := p.sized(int(math.Round(palHeightDIP * scale)))
	w, h := float64(sprite.Bounds().Dx()), float64(sprite.Bounds().Dy())
	margin := palMarginDIP * scale
	pad := emotePad * scale
	place := *p.placement.Load()
	now := time.Now()
	var canvas *image.RGBA
	var x, y, headX, headY float64
	switch {
	case p.dragging || place.mode == palHang:
		rope, theta, pin := place.rope*scale, p.swingAngle(now), true
		if p.dragging {
			rope, theta, pin = palGrabDIP*scale, p.dragTheta, false
		}
		img, pivot, hole := p.renderHanging(sprite, rope, theta, scale, pin)
		canvas = img
		if p.dragging {
			var cursor point
			getCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
			x, y = float64(cursor.X)-float64(pivot.X), float64(cursor.Y)-4*scale
		} else {
			x, y = anchorX(work, place.x, w, margin)-float64(pivot.X), float64(work.Top)
		}
		headX, headY = float64(hole.X)+w*0.32, float64(hole.Y)-4*scale
		cw, ch := float64(canvas.Bounds().Dx()), float64(canvas.Bounds().Dy())
		p.spriteRect = rect{int32(x + (cw-w)/2), int32(y + ch - h), int32(x + (cw+w)/2), int32(y + ch)}
	default:
		room := palHopRoom * scale
		canvas = image.NewRGBA(image.Rect(0, 0, int(w+2*pad), int(h+room+pad)))
		top := pad + room - p.hopOffset(now, room)
		xdraw.Draw(canvas, image.Rect(int(pad), int(top), int(pad)+int(w), int(top)+int(h)), sprite, image.Point{}, xdraw.Over)
		centerX := anchorX(work, place.x, w, margin)
		bottom := float64(work.Bottom) - margin*0.5
		if place.mode == palFree {
			height := float64(work.Bottom - work.Top)
			centerY := float64(work.Top) + place.y*height
			bottom = math.Max(float64(work.Top)+h+room+pad, math.Min(float64(work.Bottom), centerY+h/2))
		}
		x, y = centerX-w/2-pad, bottom-(h+room+pad)
		headX, headY = pad+w*0.72, top-6*scale
		p.spriteRect = rect{int32(centerX - w/2), int32(bottom - h), int32(centerX + w/2), int32(bottom)}
	}
	if !p.dragging {
		p.drawEmote(canvas, headX, headY-18*scale, scale, now)
	}
	presentLayered(hwnd, canvas, int32(x), int32(y), 255)
}

// onRight reports whether the character sits on the right half of its
// screen, so the speech bubble opens toward the middle.
func (p *pixelPal) onRight() bool {
	work, _ := p.monitor()
	return (p.spriteRect.Left+p.spriteRect.Right)/2 > (work.Left+work.Right)/2
}

// drawBubble positions the speech bubble beside the character, on the side
// facing the screen center, and fades it in and out.
func (p *pixelPal) drawBubble(now time.Time) bool {
	bubble := p.bubble.Load()
	if bubble == 0 || p.bubbleImg == nil {
		return false
	}
	elapsed := now.Sub(p.sayAt)
	alpha, lift := 1.0, 0.0
	switch {
	case p.dragging:
		alpha = 0
	case elapsed < palBubbleIn:
		e := easeOutCubic(float64(elapsed) / float64(palBubbleIn))
		alpha, lift = e, (1-e)*6
	case elapsed < palBubbleIn+palBubbleHold:
	case elapsed < palBubbleIn+palBubbleHold+palBubbleOut:
		alpha = 1 - float64(elapsed-palBubbleIn-palBubbleHold)/float64(palBubbleOut)
	default:
		showWindow.Call(bubble, swHide)
		return false
	}
	work, _ := p.monitor()
	size := p.bubbleImg.Bounds()
	r := p.spriteRect
	var x int32
	if p.onRight() { // right half: the bubble opens to the left
		x = r.Left - int32(size.Dx()) + int32(float64(r.Right-r.Left)*0.12)
	} else {
		x = r.Right - int32(float64(r.Right-r.Left)*0.12)
	}
	y := r.Top + (r.Bottom-r.Top)*2/5 - int32(size.Dy())/2 + int32(lift)
	x = max(work.Left, min(x, work.Right-int32(size.Dx())))
	y = max(work.Top, min(y, work.Bottom-int32(size.Dy())))
	presentLayered(bubble, p.bubbleImg, x, y, byte(alpha*255))
	showWindow.Call(bubble, swShowNoActivate)
	return true
}

// animating reports whether any timed effect still needs frames.
func (p *pixelPal) animating(now time.Time) bool {
	return p.dragging || now.Sub(p.hopAt) < palHopFor || now.Sub(p.swingAt) < palSwingFor || p.emoteActive(now) ||
		(p.bubbleImg != nil && now.Sub(p.sayAt) < palBubbleIn+palBubbleHold+palBubbleOut+palTick*time.Millisecond)
}

func (p *pixelPal) tick(hwnd uintptr) {
	now := time.Now()
	if p.dragging {
		p.dragTheta *= 0.88 // the dangling swing settles while the cursor rests
	}
	p.draw()
	p.drawBubble(now)
	if !p.animating(now) {
		killTimer.Call(hwnd, palTimerAnim)
	}
}

func (p *pixelPal) startAnimation(hwnd uintptr) { setTimer.Call(hwnd, palTimerAnim, palTick, 0) }

// wake records activity and ends the sleepy idle state.
func (p *pixelPal) wake(hwnd uintptr) {
	p.lastActive = time.Now()
	if p.sleeping {
		p.sleeping = false
		killTimer.Call(hwnd, palTimerSleep)
		p.draw()
	}
}

func (p *pixelPal) express(hwnd uintptr, kind palEmote) {
	p.wake(hwnd)
	p.emote, p.emoteAt = kind, time.Now()
	p.startAnimation(hwnd)
}

func (p *pixelPal) bounce(hwnd uintptr, amount float64) {
	if p.placement.Load().mode == palHang {
		p.swingAt, p.swingAmp = time.Now(), amount
	} else {
		p.hopAt = time.Now()
	}
	p.startAnimation(hwnd)
}

func (p *pixelPal) showContextMenu(hwnd uintptr) {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	settingsLabel := utf16Ptr("Settings")
	hideLabel := utf16Ptr("Hide Pal")
	appendMenuW.Call(menu, 0, palMenuSettings, uintptr(unsafe.Pointer(settingsLabel)))
	appendMenuW.Call(menu, 0, palMenuHide, uintptr(unsafe.Pointer(hideLabel)))
	var cursor point
	getCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	foregroundWindow.Call(hwnd)
	choice, _, _ := trackPopupMenuEx.Call(menu, tpmRightButton|tpmReturnCmd|tpmNoNotify, uintptr(cursor.X), uintptr(cursor.Y), hwnd, 0)
	postMessageW.Call(hwnd, 0, 0, 0) // Let Windows dismiss a reopened popup after an outside click.
	switch choice {
	case palMenuSettings:
		if p.onSettings != nil {
			go p.onSettings()
		}
	case palMenuHide:
		if p.onHide != nil {
			go p.onHide()
		}
	}
}

func pixelPalWindowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == wmDestroy {
		// Only the character window ends the shared message loop.
		if p := palCurrent.Load(); p == nil || p.bubbleID != hwnd {
			postQuitMessage.Call(0)
		}
		return 0
	}
	p := palCurrent.Load()
	if msg == wmMouseActivate {
		return maNoActivate
	}
	if p != nil && p.hwnd.Load() == hwnd {
		switch msg {
		case wmRButtonUp:
			p.showContextMenu(hwnd)
			return 0
		case wmContextMenu:
			p.showContextMenu(hwnd)
			return 0
		case wmPalReact:
			p.express(hwnd, emoteSparkle)
			p.bounce(hwnd, 0.22)
			return 0
		case wmPalSay:
			if n := p.pending.Swap(nil); n != nil {
				_, scale := p.monitor()
				tail := tailLeft
				if p.onRight() {
					tail = tailRight
				}
				if p.bubbleImg == nil || p.said != *n || p.bubbleScale != scale || p.bubbleTail != tail {
					p.bubbleImg = renderNotice(*n, scale, tail)
					p.bubbleScale, p.bubbleTail = scale, tail
				}
				p.said, p.sayAt = *n, time.Now()
				mood := emoteSparkle
				if strings.HasPrefix(n.Title, "Already") {
					mood = emoteSurprise
				}
				p.express(hwnd, mood)
				p.bounce(hwnd, 0.22)
				p.drawBubble(time.Now())
			}
			return 0
		case wmTimer:
			switch wparam {
			case palTimerIdle:
				if !p.sleeping && p.visible.Load() && time.Since(p.lastActive) > palIdleFor {
					p.sleeping, p.sleepAt = true, time.Now()
					setTimer.Call(hwnd, palTimerSleep, 120, 0)
				}
			case palTimerSleep:
				if !p.animating(time.Now()) {
					p.draw()
				}
			default:
				p.tick(hwnd)
			}
			return 0
		case wmPalPlace:
			if next := p.pendingPlace.Swap(nil); next != nil {
				p.placement.Store(next)
				p.draw()
			}
			return 0
		case wmPalVisible:
			p.visible.Store(wparam != 0)
			if wparam != 0 {
				showWindow.Call(hwnd, swShowNoActivate)
			} else {
				showWindow.Call(hwnd, swHide)
				if bubble := p.bubble.Load(); bubble != 0 {
					showWindow.Call(bubble, swHide)
				}
			}
			return 0
		case wmLButtonDblclk:
			p.pressed = false
			if p.onOpen != nil {
				go p.onOpen()
			}
			return 0
		case wmLButtonDown:
			p.wake(hwnd)
			p.pressed = true
			getCursorPos.Call(uintptr(unsafe.Pointer(&p.press)))
			p.last = p.press
			setCapture.Call(hwnd)
			return 0
		case wmMouseMove:
			if !p.pressed {
				return 0
			}
			var at point
			getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
			if !p.dragging && math.Hypot(float64(at.X-p.press.X), float64(at.Y-p.press.Y)) < 5 {
				return 0
			}
			if !p.dragging {
				p.dragging = true
				p.startAnimation(hwnd)
			}
			// Swing opposite the cursor's motion, like something held by a string.
			push := math.Max(-0.7, math.Min(0.7, -float64(at.X-p.last.X)*0.03))
			p.dragTheta = p.dragTheta*0.75 + push*0.25 + push*0.2
			p.last = at
			p.draw()
			return 0
		case wmLButtonUp:
			if !p.pressed {
				return 0
			}
			p.pressed = false
			releaseCapture.Call()
			if !p.dragging {
				p.express(hwnd, emoteHeart) // a tap gets a little love
				p.bounce(hwnd, 0.18)
				return 0
			}
			p.dragging = false
			var at point
			getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
			work, scale := monitorAt(at.X, at.Y)
			next := placementForDrop(float64(at.X), float64(at.Y), work, scale)
			p.placement.Store(&next)
			// Re-home onto the drop monitor before the first settled frame.
			setWindowPos.Call(hwnd, hwndTopmost, uintptr(at.X), uintptr(at.Y), 0, 0, swpNoSize|swpNoActivate)
			p.swingAmp = math.Max(0.28, math.Abs(p.dragTheta)) * sign(p.dragTheta)
			p.bounce(hwnd, p.swingAmp)
			if p.onCorner != nil {
				go p.onCorner(next.String())
			}
			return 0
		}
	}
	result, _, _ := defWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return result
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}
