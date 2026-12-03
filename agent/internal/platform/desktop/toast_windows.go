//go:build windows

package desktop

import (
	_ "embed"
	"errors"
	"image"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/capture.wav
var captureSound []byte

// captureToast is a small native notification surface. Unlike legacy tray
// balloons it remains visible when Windows suppresses notification-center
// delivery, and it never activates or focuses over the user's current app.
// It is used when the pixel pal is off; otherwise the pal speaks instead.
type captureToast struct {
	hwnd    atomic.Uintptr
	pending atomic.Pointer[notice]
	// Animation state below is touched only by the toast's own thread.
	shown   notice
	image   *image.RGBA
	started time.Time
	x, y    int32
	lift    float64
}

const (
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmDestroy        = 0x0002
	wmTimer          = 0x0113
	wmMouseActivate  = 0x0021
	wmShowCapture    = 0x8001
	wsExTransparent  = 0x00000020
	maNoActivate     = 3
	wsExTopmost      = 0x00000008
	wsExNoActivate   = 0x08000000
	swShowNoActivate = 8
	dtSingleLine     = 0x00000020
	dtNoPrefix       = 0x00000800
)

var (
	registerClassW      = user32.NewProc("RegisterClassW")
	createWindowExW     = user32.NewProc("CreateWindowExW")
	defWindowProcW      = user32.NewProc("DefWindowProcW")
	postMessageW        = user32.NewProc("PostMessageW")
	translateMessage    = user32.NewProc("TranslateMessage")
	dispatchMessageW    = user32.NewProc("DispatchMessageW")
	postQuitMessage     = user32.NewProc("PostQuitMessage")
	selectObject        = syscall.NewLazyDLL("gdi32.dll").NewProc("SelectObject")
	deleteObject        = syscall.NewLazyDLL("gdi32.dll").NewProc("DeleteObject")
	setTimer            = user32.NewProc("SetTimer")
	killTimer           = user32.NewProc("KillTimer")
	getForegroundWindow = user32.NewProc("GetForegroundWindow")
	monitorFromWindow   = user32.NewProc("MonitorFromWindow")
	getMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	playSoundW          = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")
	getModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	isWindowVisibleProc = user32.NewProc("IsWindowVisible")
	toastProc           = syscall.NewCallback(toastWindowProc)
	toastClassName      = utf16Ptr("SnipWiseCaptureToast")
)

func utf16Ptr(value string) *uint16 {
	ptr, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		panic(err)
	} // All callers are known, NUL-free literals.
	return ptr
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

func playCaptureSound() bool {
	if len(captureSound) == 0 {
		return false
	}
	ok, _, _ := playSoundW.Call(uintptr(unsafe.Pointer(&captureSound[0])), 0, 0x0007) // SND_ASYNC | SND_MEMORY | SND_NODEFAULT
	return ok != 0
}

type wndClass struct {
	Style      uint32
	_          uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
}

// Toast timing: a quick eased rise, a readable hold, then a fade.
const (
	toastIn   = 170 * time.Millisecond
	toastHold = 2200 * time.Millisecond
	toastOut  = 260 * time.Millisecond
	toastTick = 15 // ms per animation frame
)

var toastCurrent atomic.Pointer[captureToast]

func newCaptureToast() *captureToast {
	t := &captureToast{}
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		instance, _, _ := getModuleHandleW.Call(0)
		class := wndClass{WndProc: toastProc, Instance: instance, ClassName: toastClassName}
		registerClassW.Call(uintptr(unsafe.Pointer(&class)))
		// WS_EX_TRANSPARENT keeps the toast click-through: it never steals a click.
		hwnd, _, _ := createWindowExW.Call(wsExTool|wsExTopmost|wsExNoActivate|wsExLayered|wsExTransparent, uintptr(unsafe.Pointer(toastClassName)), uintptr(unsafe.Pointer(toastClassName)), wsPopup,
			0, 0, 1, 1, 0, 0, instance, 0)
		t.hwnd.Store(hwnd)
		if hwnd != 0 {
			toastCurrent.Store(t)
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
		toastCurrent.CompareAndSwap(t, nil)
	}()
	<-ready
	return t
}

func (t *captureToast) show(n notice) error {
	hwnd := t.hwnd.Load()
	if hwnd == 0 {
		return errors.New("desktop: capture toast unavailable")
	}
	t.pending.Store(&n)
	ok, _, err := postMessageW.Call(hwnd, wmShowCapture, 0, 0)
	if ok == 0 {
		return err
	}
	return nil
}

func (t *captureToast) close() {
	hwnd := t.hwnd.Swap(0)
	if hwnd != 0 {
		postMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

// begin lays the toast out on the monitor the user is working on: bottom
// center of its work area.
func (t *captureToast) begin(hwnd uintptr, n notice) {
	foreground, _, _ := getForegroundWindow.Call()
	var at point
	var bounds rect
	if ok, _, _ := getWindowRect.Call(foreground, uintptr(unsafe.Pointer(&bounds))); foreground != 0 && ok != 0 {
		at = point{(bounds.Left + bounds.Right) / 2, (bounds.Top + bounds.Bottom) / 2}
	} else {
		getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	}
	work, scale := monitorAt(at.X, at.Y)
	if t.image == nil || t.shown != n {
		t.image = renderNotice(n, scale, tailNone)
		t.shown = n
	}
	size := t.image.Bounds()
	t.x = work.Left + (work.Right-work.Left-int32(size.Dx()))/2
	t.y = work.Top + (work.Bottom-work.Top-int32(size.Dy()))/2
	t.lift = 10 * scale
	// A repeat while visible keeps the toast up instead of replaying the rise.
	if visible, _, _ := isWindowVisibleProc.Call(hwnd); visible != 0 && time.Since(t.started) < toastIn+toastHold {
		t.started = time.Now().Add(-toastIn)
	} else {
		t.started = time.Now()
	}
	t.frame(hwnd)
	showWindow.Call(hwnd, swShowNoActivate)
	setTimer.Call(hwnd, 1, toastTick, 0)
}

func (t *captureToast) frame(hwnd uintptr) bool {
	elapsed := time.Since(t.started)
	alpha, offset := 1.0, 0.0
	switch {
	case elapsed < toastIn:
		p := easeOutCubic(float64(elapsed) / float64(toastIn))
		alpha, offset = p, (1-p)*t.lift
	case elapsed < toastIn+toastHold:
	case elapsed < toastIn+toastHold+toastOut:
		alpha = 1 - float64(elapsed-toastIn-toastHold)/float64(toastOut)
	default:
		return false
	}
	presentLayered(hwnd, t.image, t.x, t.y+int32(offset), byte(alpha*255))
	return true
}

func toastWindowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	t := toastCurrent.Load()
	if t != nil && t.hwnd.Load() == hwnd {
		switch msg {
		case wmShowCapture:
			if n := t.pending.Swap(nil); n != nil {
				t.begin(hwnd, *n)
			}
			return 0
		case wmTimer:
			if !t.frame(hwnd) {
				killTimer.Call(hwnd, 1)
				showWindow.Call(hwnd, swHide)
			}
			return 0
		}
	}
	switch msg {
	case wmMouseActivate:
		return maNoActivate
	case wmDestroy:
		postQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := defWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return ret
}
