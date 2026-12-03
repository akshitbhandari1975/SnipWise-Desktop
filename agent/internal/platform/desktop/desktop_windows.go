//go:build windows

package desktop

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	xdraw "golang.org/x/image/draw"

	"github.com/gogpu/systray"
	webview "github.com/jchv/go-webview2"
	"github.com/snipwise/agent/internal/platform"
)

//go:embed assets/snipwise-logo.png
var sourceLogo []byte

var (
	user32             = syscall.NewLazyDLL("user32.dll")
	showWindow         = user32.NewProc("ShowWindow")
	foregroundWindow   = user32.NewProc("SetForegroundWindow")
	getWindowLongPtr   = user32.NewProc("GetWindowLongPtrW")
	setWindowLongPtr   = user32.NewProc("SetWindowLongPtrW")
	sendMessageW       = user32.NewProc("SendMessageW")
	extractIconExW     = syscall.NewLazyDLL("shell32.dll").NewProc("ExtractIconExW")
	callWindowProcW    = user32.NewProc("CallWindowProcW")
	setWindowPos       = user32.NewProc("SetWindowPos")
	getSystemMetrics   = user32.NewProc("GetSystemMetrics")
	getCursorPos       = user32.NewProc("GetCursorPos")
	getWindowRect      = user32.NewProc("GetWindowRect")
	getDpiForWindow    = user32.NewProc("GetDpiForWindow")
	releaseCapture     = user32.NewProc("ReleaseCapture")
	isIconic           = user32.NewProc("IsIconic")
	setWindowRgn       = user32.NewProc("SetWindowRgn")
	registerHotKey     = user32.NewProc("RegisterHotKey")
	unregisterHotKey   = user32.NewProc("UnregisterHotKey")
	getMessage         = user32.NewProc("GetMessageW")
	postThreadMessage  = user32.NewProc("PostThreadMessageW")
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	getCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

const (
	swHide          = 0
	swShow          = 5
	swMaximize      = 3
	swMinimize      = 6
	swRestore       = 9
	wsPopup         = 0x80000000
	wsThickFrame    = 0x00040000
	wsSysMenu       = 0x00080000
	wsMinimizeBox   = 0x00020000
	wsMaximizeBox   = 0x00010000
	wsExTool        = 0x00000080
	wsExAppWindow   = 0x00040000
	gwlStyle        = ^uintptr(15) // GWL_STYLE (-16)
	gwlExStyle      = ^uintptr(19) // GWL_EXSTYLE (-20)
	gwlpWndProc     = ^uintptr(3)  // GWLP_WNDPROC (-4)
	hwndTopmost     = ^uintptr(0)  // HWND_TOPMOST (-1)
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	smCXScreen      = 0
	smCYScreen      = 1
	wmHotKey        = 0x0312
	wmSetIcon       = 0x0080
	iconSmall       = 0
	iconBig         = 1
	wmSize          = 0x0005
	wmShowWindow    = 0x0018
	wmDestroyWindow = 0x0002
	sizeMinimized   = 1
	wmQuit          = 0x0012
	wmRebindHotkey  = 0x8002
	wmSnipDrag      = 0x8011
	wmNCLButtonDown = 0x00A1
	htCaption       = 2
	modControl      = 0x0002
	modShift        = 0x0004
	modWin          = 0x0008
	modAlt          = 0x0001
)

type message struct {
	HWND    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PointX  int32
	PointY  int32
	Private uint32
}

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type hotkeyRequest struct {
	preferred string
	reply     chan hotkeyResult
}
type hotkeyResult struct {
	actual string
	err    error
}

// snipDragRequest pairs a drag payload with the sequence id posted to the
// originating window. The callback must run on that window's UI thread so
// DoDragDrop can take over its in-progress mouse gesture.
type snipDragRequest struct {
	seq     uint64
	hwnd    uintptr
	payload platform.DragPayload
}

// Host contains all Windows UI calls; the agent and IPC bridge see only methods.
type Host struct {
	mu                 sync.Mutex
	dashboard          webview.WebView // independent maximized window
	dashboardOpening   bool
	dashboardExpanded  bool
	dashboardRestore   rect
	tray               *systray.SystemTray
	menu               []platform.MenuItem
	handlers           map[string]func()
	quit               chan struct{}
	quitOnce           sync.Once
	url                string
	token              string
	onVisible          func(platform.WindowKind, bool)
	hotkeyThread       atomic.Uint32
	hotkeyName         atomic.Value
	preferredHotkey    atomic.Value
	hotkeyChanges      chan hotkeyRequest
	visible            atomic.Bool
	quitting           atomic.Bool
	dashboardWndProc   uintptr
	dashboardCallback  uintptr
	toast              *captureToast
	island             *activityIsland
	mascot             *pixelPal
	handle             *dragHandle
	inline             *inlineHook
	inlineLookup       func(string) (InlineClip, bool, error)
	inlineImageRestore func(string) error
	onInlinePause      func()
	pasteTarget        atomic.Uintptr
	handlePayload      func(string, string) (platform.DragPayload, error)
	handleClick        func(string, string, bool)
	soundEnabled       atomic.Bool
	mascotEnabled      bool
	mascotCorner       string
	onMascotCorner     func(string)
	onMascotToggle     func()
	snipDragMu         sync.Mutex
	snipDragQueue      []snipDragRequest
	snipDragSeq        uint64
	snipDragActive     bool
	dragX              int32
	dragY              int32
	dragging           bool
	startHidden        bool
}

var processWindowIcons struct {
	sync.Once
	big   uintptr
	small uintptr
}

// WebView2's default window icon can vanish when Dashboard is destroyed and
// created again. Give every new top-level window the icon embedded in our exe.
func setWindowIcon(hwnd uintptr) {
	processWindowIcons.Do(func() {
		path, err := os.Executable()
		if err != nil {
			slog.Warn("could not locate SnipWise icon", slog.Any("err", err))
			return
		}
		wide, err := syscall.UTF16PtrFromString(path)
		if err != nil {
			return
		}
		count, _, _ := extractIconExW.Call(uintptr(unsafe.Pointer(wide)), 0,
			uintptr(unsafe.Pointer(&processWindowIcons.big)), uintptr(unsafe.Pointer(&processWindowIcons.small)), 1)
		if count == 0 {
			slog.Warn("SnipWise executable has no embedded window icon")
		}
	})
	if processWindowIcons.big != 0 {
		sendMessageW.Call(hwnd, wmSetIcon, iconBig, processWindowIcons.big)
	}
	if processWindowIcons.small != 0 {
		sendMessageW.Call(hwnd, wmSetIcon, iconSmall, processWindowIcons.small)
	}
}

// disableOcclusionTracking must run before the first WebView is created.
// Chromium stops painting a window it believes is covered, and its tracker
// misjudges the Dashboard as covered when a layered pal or toast window is
// destroyed, which left the whole Dashboard black.
func disableOcclusionTracking() {
	const name = "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"
	current := os.Getenv(name)
	if strings.Contains(current, "CalculateNativeWinOcclusion") {
		return
	}
	_ = os.Setenv(name, strings.TrimSpace(current+" --disable-features=CalculateNativeWinOcclusion"))
}

func New(onVisible func(platform.WindowKind, bool)) *Host {
	disableOcclusionTracking()
	h := &Host{quit: make(chan struct{}), handlers: make(map[string]func()), onVisible: onVisible, hotkeyChanges: make(chan hotkeyRequest, 1)}
	h.soundEnabled.Store(true)
	return h
}
func (h *Host) Quit() <-chan struct{} { return h.quit }
func (h *Host) RequestQuit() {
	h.quitOnce.Do(func() { close(h.quit) })
	h.closeWindow()
}
func (h *Host) Shortcut() string {
	if value, ok := h.hotkeyName.Load().(string); ok {
		return value
	}
	return "Ctrl+Shift+V"
}

func (h *Host) SetPreferredShortcut(value string) { h.preferredHotkey.Store(value) }
func (h *Host) SetStartHidden(hidden bool)        { h.startHidden = hidden }

// SetMascot keeps screen placement inside the Windows platform boundary.
func (h *Host) SetMascot(enabled bool, corner string) {
	h.mu.Lock()
	h.mascotEnabled, h.mascotCorner = enabled, corner
	pal := h.mascot
	running := h.tray != nil
	callback := h.onMascotCorner
	if !enabled {
		h.mascot = nil
	}
	h.mu.Unlock()
	if !enabled {
		if pal != nil {
			pal.close()
		}
		return
	}
	if pal != nil {
		pal.place(corner)
		pal.show(true)
		return
	}
	if running {
		created := newPixelPal(corner, callback, h.ShowShelf, h.OpenDashboardSettings, h.toggleMascot)
		if created == nil {
			return
		}
		h.mu.Lock()
		if h.mascot == nil && h.mascotEnabled {
			h.mascot = created
			created = nil
		}
		h.mu.Unlock()
		if created != nil {
			created.close()
		}
	}
}
func (h *Host) SetMascotCornerHandler(fn func(string)) { h.onMascotCorner = fn }
func (h *Host) SetMascotToggleHandler(fn func())       { h.onMascotToggle = fn }
func (h *Host) toggleMascot() {
	if h.onMascotToggle != nil {
		h.onMascotToggle()
	}
}

// SetShortcut rebinds on the thread that owns RegisterHotKey. The previous
// binding remains active when Windows rejects the new chord.
func (h *Host) SetShortcut(value string) (string, error) {
	thread := h.hotkeyThread.Load()
	if thread == 0 {
		return h.Shortcut(), errors.New("hotkey is not ready")
	}
	request := hotkeyRequest{preferred: value, reply: make(chan hotkeyResult, 1)}
	select {
	case h.hotkeyChanges <- request:
	case <-time.After(2 * time.Second):
		return h.Shortcut(), errors.New("hotkey update timed out")
	}
	if ok, _, err := postThreadMessage.Call(uintptr(thread), wmRebindHotkey, 0, 0); ok == 0 {
		select {
		case <-h.hotkeyChanges:
		default:
		}
		return h.Shortcut(), err
	}
	select {
	case result := <-request.reply:
		return result.actual, result.err
	case <-time.After(2 * time.Second):
		return h.Shortcut(), errors.New("hotkey update timed out")
	}
}

func trayIcon() []byte {
	source, err := png.Decode(bytes.NewReader(sourceLogo))
	if err != nil {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	// Use the same black tile and white clipboard as the executable icon.
	xdraw.CatmullRom.Scale(img, img.Bounds(), source, source.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil
	}
	return out.Bytes()
}

func (h *Host) Show(ctx context.Context) error {
	h.mu.Lock()
	if h.tray != nil {
		h.mu.Unlock()
		return nil
	}
	h.mu.Unlock()
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		menu := systray.NewMenu()
		menu.Add("Open tray", h.ShowShelf)
		menu.Add("Open dashboard", h.OpenDashboard)
		menu.Add("Show / hide activity island", h.toggleIsland)
		menu.Add("Show / hide pixel pal", h.toggleMascot)
		menu.AddSeparator()
		menu.Add("Pause inline shortcuts", func() {
			if h.onInlinePause != nil {
				h.onInlinePause()
			}
		})
		menu.AddSeparator()
		menu.Add("Quit SnipWise", h.RequestQuit)
		tray := systray.New().SetIcon(trayIcon()).SetTooltip("SnipWise · private clipboard").SetMenu(menu).OnClick(h.ShowShelf).Show()
		h.mu.Lock()
		h.tray = tray
		h.mu.Unlock()
		close(ready)
		if err := tray.Run(); err != nil {
			h.quitOnce.Do(func() { close(h.quit) })
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	h.mu.Lock()
	h.toast = newCaptureToast()
	h.handle = newDragHandle(h.handlePayload, h.handleClick)
	if h.mascotEnabled && h.mascot == nil {
		h.mascot = newPixelPal(h.mascotCorner, h.onMascotCorner, h.ShowShelf, h.OpenDashboardSettings, h.toggleMascot)
	}
	h.mu.Unlock()
	return nil
}

func (h *Host) Hide() error {
	h.mu.Lock()
	tray := h.tray
	h.tray = nil
	toast := h.toast
	h.toast = nil
	island := h.island
	h.island = nil
	if h.handle != nil {
		h.handle.close()
		h.handle = nil
	}
	if h.inline != nil {
		h.inline.close()
		h.inline = nil
	}
	pal := h.mascot
	h.mascot = nil
	h.mu.Unlock()
	if island != nil {
		island.close()
	}
	if toast != nil {
		toast.close()
	}
	if pal != nil {
		pal.close()
	}
	if tray != nil {
		tray.Hide()
	}
	return nil
}
func (h *Host) SetTitle(title string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tray != nil {
		h.tray.SetTooltip(title)
	}
	return nil
}
func (h *Host) SetMenu(items []platform.MenuItem) error {
	h.mu.Lock()
	h.menu = items
	h.mu.Unlock()
	return nil
}
func (h *Host) OnMenuItem(id string, fn func()) error {
	h.mu.Lock()
	h.handlers[id] = fn
	h.mu.Unlock()
	return nil
}

// Notify shows the centered fallback; the pal speaks through Say instead.
func (h *Host) Notify(title, body string) error {
	h.mu.Lock()
	toast := h.toast
	h.mu.Unlock()
	n := notice{Title: title, Body: body}
	if toast == nil {
		return platform.ErrUnsupported
	}
	if err := toast.show(n); err != nil {
		return err
	}
	if h.soundEnabled.Load() {
		playCaptureSound()
	}
	return nil
}

// Emit dispatches a DOM CustomEvent with a JSON detail to one surface's page.
func (h *Host) Emit(surface, name string, detail any) {
	encoded, err := json.Marshal(detail)
	if err != nil {
		return
	}
	script := "window.dispatchEvent(new CustomEvent(" + strconv.Quote(name) + ", { detail: " + string(encoded) + " }))"
	run := func(view webview.WebView) { view.Eval(script) }
	switch surface {
	case "dashboard":
		h.dispatchDashboard(run)
	case "island":
		h.dispatchIsland(run)
	default:
		h.dispatch(run)
	}
}

// Say lets the pixel pal speak a content-free notice. It reports false when
// the pal is off or hidden, so the caller can fall back to the toast.
func (h *Host) Say(title, body string) bool {
	h.mu.Lock()
	pal := h.mascot
	h.mu.Unlock()
	if pal == nil || !pal.say(notice{Title: title, Body: body}) {
		return false
	}
	if h.soundEnabled.Load() {
		playCaptureSound()
	}
	return true
}

// SetSoundEnabled applies the user's capture-sound preference.
func (h *Host) SetSoundEnabled(enabled bool) { h.soundEnabled.Store(enabled) }

func (h *Host) Run(ctx context.Context, url, token string) error {
	h.mu.Lock()
	h.url, h.token = url, token
	h.mu.Unlock()
	stopHotkey := make(chan struct{})
	hotkeyReady := make(chan string, 1)
	go h.listenHotkey(stopHotkey, hotkeyReady)
	<-hotkeyReady
	defer func() {
		close(stopHotkey)
		if thread := h.hotkeyThread.Load(); thread != 0 {
			postThreadMessage.Call(uintptr(thread), wmQuit, 0, 0)
		}
	}()
	// The island owns the only clipboard WebView. Its visibility/lifetime must
	// not own the agent lifetime: hiding it cannot unregister the global hotkey.
	h.mu.Lock()
	h.island = newActivityIsland(h, url, token)
	failed := h.island.view == nil
	h.mu.Unlock()
	if failed {
		return errors.New("desktop: WebView2 could not start; install the WebView2 runtime")
	}
	if !h.startHidden {
		h.ShowShelf()
	}
	select {
	case <-ctx.Done():
	case <-h.quit:
	}
	h.closeWindow()
	return nil
}

// Legacy shelf bridge calls all address the one island window.
func (h *Host) dispatch(fn func(webview.WebView)) { h.dispatchIsland(fn) }

func (h *Host) closeWindow() {
	h.quitting.Store(true)
	h.dispatchDashboard(func(view webview.WebView) { view.Destroy() })
	h.mu.Lock()
	island := h.island
	h.island = nil
	h.mu.Unlock()
	if island != nil {
		island.close()
	}
}

// Windows can minimize or restore the Dashboard from the taskbar without
// going through the React controls. Track those native transitions so capture
// feedback is shown only while both surfaces really are out of view.
func (h *Host) dashboardWindowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == wmSnipDrag {
		h.runQueuedSnipDrag(hwnd, uint64(wparam))
		return 0
	}
	if msg == wmDestroyWindow {
		h.cancelQueuedSnipDrag(hwnd)
	}
	if h.onVisible != nil {
		switch msg {
		case wmSize:
			h.onVisible(platform.WindowMain, wparam != sizeMinimized)
		case wmShowWindow:
			iconic, _, _ := isIconic.Call(hwnd)
			h.onVisible(platform.WindowMain, wparam != 0 && iconic == 0)
		case wmDestroyWindow:
			h.onVisible(platform.WindowMain, false)
		}
	}
	if h.dashboardWndProc == 0 {
		result, _, _ := defWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
		return result
	}
	result, _, _ := callWindowProcW.Call(h.dashboardWndProc, hwnd, uintptr(msg), wparam, lparam)
	return result
}

func (h *Host) HideWindow() { h.IslandAction("close") }

func (h *Host) NotifyCapture() {
	// Feedback is exclusively Pal speech OR the fallback notice. Refreshing
	// cards must not also bounce Pal or reveal a second Saved indicator.
	h.NotifyLibraryChanged()
}

func (h *Host) NotifyLibraryChanged() {
	h.dispatch(func(view webview.WebView) { view.Eval("window.dispatchEvent(new Event('snipwise-captured'))") })
	h.dispatchDashboard(func(view webview.WebView) { view.Eval("window.dispatchEvent(new Event('snipwise-captured'))") })
}

// BeginDockDrag captures the cursor offset from the native window, so the
// embedded page can request moves without inventing DPI or screen coordinates.
func (h *Host) BeginDockDrag() {
	h.dispatch(func(view webview.WebView) {
		var cursor point
		var bounds rect
		if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); ok == 0 {
			return
		}
		if ok, _, _ := getWindowRect.Call(uintptr(view.Window()), uintptr(unsafe.Pointer(&bounds))); ok == 0 {
			return
		}
		h.dragX, h.dragY, h.dragging = cursor.X-bounds.Left, cursor.Y-bounds.Top, true
	})
}

func (h *Host) MoveDockDrag() {
	h.dispatch(func(view webview.WebView) {
		if !h.dragging {
			return
		}
		var cursor point
		if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); ok == 0 {
			return
		}
		setWindowPos.Call(uintptr(view.Window()), hwndTopmost, uintptr(cursor.X-h.dragX), uintptr(cursor.Y-h.dragY), 0, 0, swpNoSize|swpNoActivate)
	})
}

func (h *Host) EndDockDrag() { h.dispatch(func(webview.WebView) { h.dragging = false }) }

// BeginSnipDrag posts to the source window's UI thread. DoDragDrop is modal;
// the IPC handler returns after posting, while Windows tracks the mouse on
// the thread that received the originating press. The global hotkey stays on
// its independent thread.
func (h *Host) BeginSnipDrag(payload platform.DragPayload, surface string) error {
	h.mu.Lock()
	var view webview.WebView
	switch surface {
	case "shelf", "island":
		if h.island != nil {
			view = h.island.view
		}
	case "dashboard":
		view = h.dashboard
	}
	h.mu.Unlock()
	if view == nil {
		return errors.New("desktop: drag source window is not ready")
	}
	hwnd := uintptr(view.Window())
	h.snipDragMu.Lock()
	if h.snipDragActive || len(h.snipDragQueue) != 0 {
		h.snipDragMu.Unlock()
		return errors.New("desktop: drag is already in progress")
	}
	h.snipDragSeq++
	request := snipDragRequest{seq: h.snipDragSeq, hwnd: hwnd, payload: payload}
	h.snipDragQueue = append(h.snipDragQueue, request)
	h.snipDragMu.Unlock()
	// Content and clip identifiers never enter the field log. This stage marker
	// distinguishes a missing browser gesture from an OLE loop failure.
	slog.Info("snip drag queued")
	if ok, _, _ := postMessageW.Call(hwnd, wmSnipDrag, uintptr(request.seq), 0); ok == 0 {
		h.snipDragMu.Lock()
		for i, queued := range h.snipDragQueue {
			if queued.seq == request.seq {
				h.snipDragQueue = append(h.snipDragQueue[:i], h.snipDragQueue[i+1:]...)
				break
			}
		}
		h.snipDragMu.Unlock()
		return errors.New("desktop: drag could not be scheduled")
	}
	return nil
}

// runQueuedSnipDrag consumes the exact request carried by the window message.
// A nested message loop cannot start another drag while this one is active.
func (h *Host) runQueuedSnipDrag(hwnd uintptr, seq uint64) {
	h.snipDragMu.Lock()
	if h.snipDragActive || len(h.snipDragQueue) != 1 || h.snipDragQueue[0].seq != seq || h.snipDragQueue[0].hwnd != hwnd {
		h.snipDragMu.Unlock()
		return
	}
	request := h.snipDragQueue[0]
	h.snipDragQueue = nil
	h.snipDragActive = true
	h.snipDragMu.Unlock()
	defer func() {
		h.snipDragMu.Lock()
		h.snipDragActive = false
		h.snipDragMu.Unlock()
	}()
	if err := runSnipDragHeld(request.payload); err != nil {
		slog.Warn("snip drag rejected", slog.Any("err", err))
	}
}

func (h *Host) cancelQueuedSnipDrag(hwnd uintptr) {
	h.snipDragMu.Lock()
	if len(h.snipDragQueue) == 1 && h.snipDragQueue[0].hwnd == hwnd {
		h.snipDragQueue = nil
	}
	h.snipDragMu.Unlock()
}

func (h *Host) PlaceDock(edge string) {
	h.dispatch(func(view webview.WebView) {
		var bounds rect
		if ok, _, _ := getWindowRect.Call(uintptr(view.Window()), uintptr(unsafe.Pointer(&bounds))); ok == 0 {
			return
		}
		width, height := int(bounds.Right-bounds.Left), int(bounds.Bottom-bounds.Top)
		monitor, _, _ := monitorFromWindow.Call(uintptr(view.Window()), 2)
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if monitor == 0 {
			return
		}
		if ok, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
			return
		}
		work := info.Work
		x, y := dockPlacement(work, width, height, edge)
		setWindowPos.Call(uintptr(view.Window()), hwndTopmost, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate)
		h.dragging = false
	})
}

func dockPlacement(work rect, width, height int, edge string) (int, int) {
	x := int(work.Left) + (int(work.Right-work.Left)-width)/2
	y := int(work.Top) + 8
	if edge == "bottom" {
		y = int(work.Bottom) - height - 8
	}
	return x, y
}

func (h *Host) DashboardAction(action string) {
	h.dispatchDashboard(func(view webview.WebView) {
		hwnd := uintptr(view.Window())
		switch action {
		case "minimize":
			showWindow.Call(hwnd, swMinimize)
			if h.onVisible != nil {
				h.onVisible(platform.WindowMain, false)
			}
		case "maximize":
			if h.dashboardExpanded {
				bounds := h.dashboardRestore
				setWindowPos.Call(hwnd, 0, uintptr(bounds.Left), uintptr(bounds.Top), uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), swpNoZOrder|swpShowWindow)
				h.dashboardExpanded = false
			} else {
				h.expandDashboard(hwnd)
			}
			if h.onVisible != nil {
				h.onVisible(platform.WindowMain, true)
			}
		case "close":
			view.Destroy()
		case "drag":
			// Post instead of entering the modal caption drag loop on the
			// bridge/UI dispatch callback. The synchronous send can stall it.
			releaseCapture.Call()
			postMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
		}
	})
}
func (h *Host) ShowShelf() {
	h.mu.Lock()
	if !h.quitting.Load() && h.url != "" && (h.island == nil || h.island.closed.Load()) {
		h.island = newActivityIsland(h, h.url, h.token)
	}
	island := h.island
	h.mu.Unlock()
	if island != nil {
		island.command("open")
	}
}

func (h *Host) dispatchDashboard(fn func(webview.WebView)) {
	h.mu.Lock()
	view := h.dashboard
	h.mu.Unlock()
	if view != nil {
		view.Dispatch(func() { fn(view) })
	}
}

// OpenDashboard owns a second UI thread and message loop. Closing the normal
// dashboard window cannot destroy the resident, hotkey-ready island.
func (h *Host) OpenDashboard() { h.openDashboard(false) }

func (h *Host) OpenDashboardSettings() { h.openDashboard(true) }

func (h *Host) openDashboard(settings bool) {
	h.mu.Lock()
	if h.dashboard != nil {
		view := h.dashboard
		h.mu.Unlock()
		view.Dispatch(func() {
			showWindow.Call(uintptr(view.Window()), swRestore)
			if h.dashboardExpanded {
				h.placeDashboardInWorkArea(uintptr(view.Window()))
			}
			foregroundWindow.Call(uintptr(view.Window()))
			if settings {
				view.Eval("window.dispatchEvent(new Event('snipwise-open-settings'))")
			}
			if h.onVisible != nil {
				h.onVisible(platform.WindowMain, true)
			}
		})
		return
	}
	if h.dashboardOpening {
		h.mu.Unlock()
		return
	}
	h.dashboardOpening = true
	h.mu.Unlock()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		view := webview.NewWithOptions(webview.WebViewOptions{AutoFocus: true, WindowOptions: webview.WindowOptions{Title: "SnipWise Dashboard", Width: 1240, Height: 820, Center: true}})
		if view == nil {
			h.mu.Lock()
			h.dashboardOpening = false
			h.mu.Unlock()
			return
		}
		styleDashboard(uintptr(view.Window()))
		setWindowIcon(uintptr(view.Window()))
		if h.dashboardCallback == 0 {
			h.dashboardCallback = syscall.NewCallback(h.dashboardWindowProc)
		}
		h.dashboardWndProc = 0
		h.dashboardWndProc, _, _ = setWindowLongPtr.Call(uintptr(view.Window()), gwlpWndProc, h.dashboardCallback)
		view.Init("window.__SNIPWISE__={token:" + strconv.Quote(h.token) + ",shortcut:" + strconv.Quote(h.Shortcut()) + "};")
		dashboardURL := h.url + "/?surface=dashboard"
		if settings {
			dashboardURL += "&view=settings"
		}
		view.Navigate(dashboardURL)
		h.expandDashboard(uintptr(view.Window()))
		foregroundWindow.Call(uintptr(view.Window()))
		h.mu.Lock()
		h.dashboard = view
		h.dashboardOpening = false
		h.mu.Unlock()
		if h.onVisible != nil {
			h.onVisible(platform.WindowMain, true)
		}
		view.Run()
		h.mu.Lock()
		if h.dashboard == view {
			h.dashboard = nil
		}
		h.dashboardExpanded = false
		h.mu.Unlock()
		if h.onVisible != nil {
			h.onVisible(platform.WindowMain, false)
		}
	}()
}

// The borderless dashboard fills the monitor's work area so the taskbar stays
// visible. SW_MAXIMIZE on WS_POPUP can cover the taskbar on Windows.
func (h *Host) placeDashboardInWorkArea(hwnd uintptr) {
	monitor, _, _ := monitorFromWindow.Call(hwnd, 2)
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if monitor == 0 {
		return
	}
	if ok, _, _ := getMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return
	}
	work := info.Work
	setWindowPos.Call(hwnd, 0, uintptr(work.Left), uintptr(work.Top), uintptr(work.Right-work.Left), uintptr(work.Bottom-work.Top), swpNoZOrder|swpShowWindow)
}

func (h *Host) expandDashboard(hwnd uintptr) {
	if !h.dashboardExpanded {
		getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&h.dashboardRestore)))
	}
	h.placeDashboardInWorkArea(hwnd)
	h.dashboardExpanded = true
}

// OpenConversion expands the one resident island for the shared converter UI.
func (h *Host) OpenConversion(id string) { h.OpenIslandConversion(id) }

func expandedDockPosition(original, work rect, width, height int32) (int32, int32) {
	x := original.Left + (original.Right-original.Left-width)/2
	y := original.Top
	if original.Top > work.Top+(work.Bottom-work.Top)/2 {
		y = original.Bottom - height
	}
	x = max(work.Left+8, min(x, work.Right-width-8))
	y = max(work.Top+8, min(y, work.Bottom-height-8))
	return x, y
}

func (h *Host) ConversionAction(action string) {
	if action == "close" {
		h.IslandAction("compact")
	}
}

func styleDashboard(hwnd uintptr) {
	setWindowLongPtr.Call(hwnd, gwlStyle, wsPopup|wsSysMenu|wsMinimizeBox|wsMaximizeBox)
	exStyle, _, _ := getWindowLongPtr.Call(hwnd, gwlExStyle)
	setWindowLongPtr.Call(hwnd, gwlExStyle, exStyle&^wsExTool|wsExAppWindow)
	setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged)
}

func (h *Host) ToggleShelf() {
	if h.visible.Load() {
		h.HideWindow()
		return
	}
	h.ShowShelf()
}

func (h *Host) listenHotkey(stop <-chan struct{}, ready chan<- string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	id, _, _ := getCurrentThreadID.Call()
	h.hotkeyThread.Store(uint32(id))
	preferred, _ := h.preferredHotkey.Load().(string)
	currentID, name, registrationErr := registerShortcut(preferred, 0, "")
	if registrationErr != nil {
		slog.Warn("global shortcut unavailable; tray remains active", slog.Any("err", registrationErr))
	}
	h.hotkeyName.Store(name)
	ready <- name
	defer func() {
		if currentID != 0 {
			unregisterHotKey.Call(0, currentID)
		}
		h.hotkeyThread.Store(0)
		// The drag source's temp file can survive any single drag because a
		// target may still be copying it; the dead thread is the point where
		// no further drop can reference it.
		if last := previousDropFile(); last != "" {
			_ = os.Remove(last)
		}
	}()
	var msg message
	for {
		select {
		case <-stop:
			return
		default:
		}
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if result == 0 || result == ^uintptr(0) {
			return
		}
		switch msg.Message {
		case wmRebindHotkey:
			request := <-h.hotkeyChanges
			nextID, nextName, err := registerShortcut(request.preferred, currentID, name)
			if err == nil {
				currentID, name = nextID, nextName
				h.hotkeyName.Store(name)
				h.preferredHotkey.Store(request.preferred)
			}
			request.reply <- hotkeyResult{actual: name, err: err}
		default:
			if msg.Message == wmHotKey && msg.WParam == currentID {
				h.ToggleShelf()
			}
		}
	}
}

type shortcutChord struct {
	name     string
	modifier uintptr
	key      uintptr
}

func parseShortcut(value string) (shortcutChord, bool) {
	original := value
	var modifier uintptr
	for _, part := range []struct {
		prefix string
		flag   uintptr
	}{
		{"Ctrl+", modControl}, {"Alt+", modAlt}, {"Shift+", modShift}, {"Win+", modWin},
	} {
		if strings.HasPrefix(value, part.prefix) {
			modifier |= part.flag
			value = strings.TrimPrefix(value, part.prefix)
		}
	}
	if len(value) != 1 || value[0] < 'A' || value[0] > 'Z' || modifier == 0 {
		return shortcutChord{}, false
	}
	return shortcutChord{name: original, modifier: modifier, key: uintptr(value[0])}, true
}

func registerShortcut(preferred string, currentID uintptr, currentName string) (uintptr, string, error) {
	requested := []string{preferred}
	if preferred == "" || preferred == "auto" {
		requested = []string{"Ctrl+Shift+V", "Win+V"}
	}
	for _, name := range requested {
		chord, valid := parseShortcut(name)
		if !valid {
			return currentID, currentName, errors.New("invalid hotkey")
		}
		if currentID != 0 && chord.name == currentName {
			return currentID, currentName, nil
		}
		nextID := uintptr(1)
		if currentID == 1 {
			nextID = 2
		}
		if ok, _, _ := registerHotKey.Call(0, nextID, chord.modifier, chord.key); ok != 0 {
			if currentID != 0 {
				unregisterHotKey.Call(0, currentID)
			}
			return nextID, chord.name, nil
		}
	}
	if currentID != 0 {
		return currentID, currentName, errors.New("this shortcut is already used by Windows or another app")
	}
	return 0, "Tray only", errors.New("no global shortcut is available")
}

// toggleIsland is a session toggle available even when the dock is hidden.
func (h *Host) toggleIsland() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.island != nil {
		h.island.close()
		h.island = nil
	} else if !h.quitting.Load() && h.url != "" {
		h.island = newActivityIsland(h, h.url, h.token)
	}
}

// IslandAction dispatches local UI controls to the dedicated notch thread.
func (h *Host) IslandAction(action string) {
	h.mu.Lock()
	island := h.island
	h.mu.Unlock()
	if island != nil {
		island.command(action)
	}
}

func (h *Host) dispatchIsland(fn func(webview.WebView)) {
	h.mu.Lock()
	island := h.island
	h.mu.Unlock()
	if island != nil && island.view != nil && !island.closed.Load() {
		island.view.Dispatch(func() { fn(island.view) })
	}
}
func (h *Host) OpenIslandConversion(id string) {
	h.IslandAction("preview")
	h.Emit("island", "snipwise-open-conversion", id)
}
