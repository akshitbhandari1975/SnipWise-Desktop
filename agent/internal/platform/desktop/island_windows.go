//go:build windows

package desktop

import (
	"encoding/json"
	"math"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"github.com/snipwise/agent/internal/platform"
)

// activityIsland owns its own WebView and message thread. The same native
// window morphs from a top-edge handle to a dedicated clipboard tray.
type activityIsland struct {
	captured                  atomic.Bool
	closed                    atomic.Bool
	view                      webview.WebView
	host                      *Host
	originalProc              uintptr
	callback                  uintptr
	ready                     bool
	openWhenReady             bool
	reduced                   bool
	mode                      string
	preview                   bool
	savedUntil                time.Time
	work                      rect
	scale                     float64
	width, height             float64
	fromWidth, fromHeight     float64
	targetWidth, targetHeight float64
	started                   time.Time
	lastSaved                 bool
	lastBounds                rect
	positioned                bool
}

var islandPolygon = syscall.NewLazyDLL("gdi32.dll").NewProc("CreatePolygonRgn")

const islandTimer = 9971

func newActivityIsland(host *Host, url, token string) *activityIsland {
	i := &activityIsland{host: host, mode: "edge", width: 144, height: 5}
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		view := webview.NewWithOptions(webview.WebViewOptions{AutoFocus: true, WindowOptions: webview.WindowOptions{Title: "SnipWise Island", Width: 144, Height: 5}})
		if view == nil {
			close(ready)
			return
		}
		i.view = view
		hwnd := uintptr(view.Window())
		showWindow.Call(hwnd, swHide)
		setWindowLongPtr.Call(hwnd, gwlStyle, wsPopup)
		setWindowLongPtr.Call(hwnd, gwlExStyle, wsExTool|wsExTopmost|wsExNoActivate)
		i.callback = syscall.NewCallback(i.windowProc)
		i.originalProc, _, _ = setWindowLongPtr.Call(hwnd, gwlpWndProc, i.callback)
		view.Init("window.__SNIPWISE__={token:" + strconv.Quote(token) + ",shortcut:" + strconv.Quote(host.Shortcut()) + "};window.__SNIPWISE_ISLAND__='edge';")
		view.Navigate(url + "/?surface=island")
		setTimer.Call(hwnd, islandTimer, 80, 0)
		close(ready)
		view.Run()
		i.closed.Store(true)
		killTimer.Call(hwnd, islandTimer)
		i.visible(false)
		view.Destroy()
	}()
	<-ready
	return i
}
func (i *activityIsland) visible(open bool) {
	i.host.visible.Store(open)
	if i.host.onVisible != nil {
		i.host.onVisible(platform.WindowIsland, open)
	}
}
func (i *activityIsland) close() {
	if i.closed.CompareAndSwap(false, true) && i.view != nil {
		i.view.Dispatch(func() { i.view.Destroy() })
	}
}
func (i *activityIsland) command(action string) {
	if i.closed.Load() || i.view == nil {
		return
	}
	i.view.Dispatch(func() {
		switch action {
		case "ready":
			i.ready = true
			i.layout()
			if i.openWhenReady {
				i.open()
			} else {
				i.setMode("edge")
			}
		case "open":
			if !i.ready {
				i.openWhenReady = true
				return
			}
			i.open()
		case "close":
			i.openWhenReady = false
			i.preview = false
			i.setMode("edge")
		case "preview":
			i.preview = true
			i.setMode("open")
		case "compact":
			i.preview = false
			i.setMode("open")
		case "motion-off":
			i.reduced = true
		case "motion-on":
			i.reduced = false
		}
	})
}
func (i *activityIsland) open() {
	i.openWhenReady = false
	i.host.rememberPasteTarget()
	i.preview = false
	i.setMode("open")
	hwnd := uintptr(i.view.Window())
	setWindowLongPtr.Call(hwnd, gwlExStyle, wsExTool|wsExTopmost)
	// Show before requesting focus; Windows rejects focus for a hidden HWND.
	showWindow.Call(hwnd, swShow)
	foregroundWindow.Call(hwnd)
}

func (i *activityIsland) layout() {
	work, scale := monitorAt(0, 0)
	i.work, i.scale = work, scale
}
func (i *activityIsland) emit() {
	data, err := json.Marshal(struct {
		Mode  string `json:"mode"`
		Saved bool   `json:"saved"`
	}{i.mode, time.Now().Before(i.savedUntil)})
	if err != nil {
		return
	}
	i.view.Eval("window.__SNIPWISE_ISLAND__=" + strconv.Quote(i.mode) + ";window.dispatchEvent(new CustomEvent('snipwise-island',{detail:" + string(data) + "}))")
}
func (i *activityIsland) setMode(mode string) {
	if !i.ready {
		return
	}
	i.layout()
	width, height := islandSize(mode, i.preview, float64(i.work.Right-i.work.Left)/i.scale, float64(i.work.Bottom-i.work.Top)/i.scale)
	changed := i.mode != mode || i.targetWidth != width || i.targetHeight != height
	if !changed {
		return
	}
	i.fromWidth, i.fromHeight = i.width, i.height
	i.targetWidth, i.targetHeight = width, height
	i.started = time.Now()
	i.mode = mode
	if mode != "open" {
		setWindowLongPtr.Call(uintptr(i.view.Window()), gwlExStyle, wsExTool|wsExTopmost|wsExNoActivate)
	}
	i.visible(mode == "open")
	i.emit()
	setTimer.Call(uintptr(i.view.Window()), islandTimer, 16, 0)
	i.frame()
}
func (i *activityIsland) frame() {
	if !i.ready || i.closed.Load() {
		return
	}
	p := math.Min(1, float64(time.Since(i.started))/float64(240*time.Millisecond))
	if i.reduced {
		p = 1
	}
	eased := 1 - math.Pow(1-p, 4)
	i.width = i.fromWidth + (i.targetWidth-i.fromWidth)*eased
	i.height = i.fromHeight + (i.targetHeight-i.fromHeight)*eased
	w, h := max(1, int(math.Round(i.width*i.scale))), max(1, int(math.Round(i.height*i.scale)))
	hwnd := uintptr(i.view.Window())
	x := int(i.work.Left) + (int(i.work.Right-i.work.Left)-w)/2
	bounds := rect{int32(x), i.work.Top, int32(x + w), i.work.Top + int32(h)}
	if !i.positioned || i.lastBounds != bounds {
		setWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(i.work.Top), uintptr(w), uintptr(h), swpNoActivate)
		points := islandOutline(w, h, i.scale)
		region, _, _ := islandPolygon.Call(uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)), 1)
		if region != 0 {
			if ok, _, _ := setWindowRgn.Call(hwnd, region, 1); ok == 0 {
				deleteObject.Call(region)
			}
		}
		i.lastBounds = bounds
		i.positioned = true
	}
	if p == 1 {
		setTimer.Call(hwnd, islandTimer, 80, 0)
	}
}
func (i *activityIsland) tick() {
	if !i.ready || i.closed.Load() {
		return
	}
	hwnd := uintptr(i.view.Window())
	if !defaultInputDesktop() {
		showWindow.Call(hwnd, swHide)
		if i.mode == "open" {
			i.setMode("edge")
		}
		return
	}
	i.layout()
	foreground, _, _ := getForegroundWindow.Call()
	var bounds rect
	if foreground != 0 && foreground != hwnd {
		monitor, _, _ := monitorFromWindow.Call(foreground, 2)
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			if ok, _, _ := getWindowRect.Call(foreground, uintptr(unsafe.Pointer(&bounds))); ok != 0 && bounds.Left <= info.Monitor.Left && bounds.Top <= info.Monitor.Top && bounds.Right >= info.Monitor.Right && bounds.Bottom >= info.Monitor.Bottom {
				showWindow.Call(hwnd, swHide)
				if i.mode == "open" {
					i.setMode("edge")
				}
				return
			}
		}
	}
	if i.captured.Swap(false) {
		i.savedUntil = time.Now().Add(1800 * time.Millisecond)
		i.emit()
	}
	saved := time.Now().Before(i.savedUntil)
	if saved != i.lastSaved {
		i.lastSaved = saved
		i.emit()
	}
	var cursor point
	getCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	center := (i.work.Left + i.work.Right) / 2
	inside := float64(cursor.X-center) >= -i.width*i.scale/2 && float64(cursor.X-center) <= i.width*i.scale/2 && cursor.Y >= i.work.Top && float64(cursor.Y-i.work.Top) <= math.Max(i.height*i.scale, 10*i.scale)
	switch {
	case i.mode == "open":
		// A click in another app dismisses the tray; pointer movement alone does not.
		if foreground != 0 && foreground != hwnd && time.Since(i.started) > 350*time.Millisecond {
			i.preview = false
			i.setMode("edge")
		}
	case inside || saved:
		i.setMode("peek")
	default:
		i.setMode("edge")
	}
	i.setMode(i.mode)
	i.frame()
	showWindow.Call(hwnd, swShowNoActivate)
}
func (i *activityIsland) windowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmSnipDrag:
		i.host.runQueuedSnipDrag(hwnd, uint64(wparam))
		return 0
	case wmTimer:
		if wparam == islandTimer {
			i.tick()
			return 0
		}
	case wmMouseActivate:
		if i.mode != "open" {
			return maNoActivate
		}
	case wmClose:
		if !i.closed.Load() {
			i.preview = false
			i.setMode("edge")
			return 0
		}
	}
	result, _, _ := callWindowProcW.Call(i.originalProc, hwnd, uintptr(msg), wparam, lparam)
	return result
}
