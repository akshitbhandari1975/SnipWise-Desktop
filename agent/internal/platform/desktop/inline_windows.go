//go:build windows

package desktop

// Inline shortcuts run on a dedicated low-level hook thread. The callback only
// recognizes a bounded ;alias and queues work; SQLite, UIA and SendInput run
// elsewhere. No arbitrary keystrokes or clip text are logged.

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	whKeyboardLL      = 13
	whMouseLL         = 14
	wmKeyDown         = 0x0100
	wmKeyUp           = 0x0101
	wmSysKeyDown      = 0x0104
	wmSysKeyUp        = 0x0105
	inlineLButtonDown = 0x0201
	inlineRButtonDown = 0x0204
	inlineMButtonDown = 0x0207
	vkBack            = 0x08
	vkTab             = 0x09
	vkReturn          = 0x0D
	vkSpace           = 0x20
	keyEventUp        = 0x0002
	keyEventUnicode   = 0x0004
	llInjected        = 0x10
)

var (
	inlineCurrent              atomic.Pointer[inlineHook]
	inlineCallback             = syscall.NewCallback(inlineKeyboardProc)
	inlineMouseCallback        = syscall.NewCallback(inlineMouseProc)
	setWindowsHookEx           = user32.NewProc("SetWindowsHookExW")
	unhookWindowsHookEx        = user32.NewProc("UnhookWindowsHookEx")
	callNextHookEx             = user32.NewProc("CallNextHookEx")
	getKeyboardState           = user32.NewProc("GetKeyboardState")
	getAsyncKeyStateInline     = user32.NewProc("GetAsyncKeyState")
	toUnicodeEx                = user32.NewProc("ToUnicodeEx")
	getKeyboardLayout          = user32.NewProc("GetKeyboardLayout")
	getForegroundWindowInline  = user32.NewProc("GetForegroundWindow")
	getGUIThreadInfo           = user32.NewProc("GetGUIThreadInfo")
	getClassNameW              = user32.NewProc("GetClassNameW")
	openInputDesktop           = user32.NewProc("OpenInputDesktop")
	closeDesktop               = user32.NewProc("CloseDesktop")
	getUserObjectInformationW  = user32.NewProc("GetUserObjectInformationW")
	openProcess                = kernel32.NewProc("OpenProcess")
	closeHandleInline          = kernel32.NewProc("CloseHandle")
	queryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	coInitializeEx             = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")
	coUninitialize             = syscall.NewLazyDLL("ole32.dll").NewProc("CoUninitialize")
	inlineCoCreateInstance     = syscall.NewLazyDLL("ole32.dll").NewProc("CoCreateInstance")
	inlineSysStringLen         = syscall.NewLazyDLL("oleaut32.dll").NewProc("SysStringLen")
	inlineSysFreeString        = syscall.NewLazyDLL("oleaut32.dll").NewProc("SysFreeString")
)

type lowLevelKey struct {
	VK, Scan, Flags, Time uint32
	Extra                 uintptr
}
type guiThreadInfo struct {
	Size, Flags                                        uint32
	Active, Focus, Capture, MenuOwner, MoveSize, Caret uintptr
	CaretRect                                          rect
}
type inlineCandidate struct {
	alias      string
	window     uintptr
	focus      uintptr
	generation uint64
}
type inlineHook struct {
	thread     atomic.Uint32
	hook       atomic.Uintptr
	mouseHook  atomic.Uintptr
	generation atomic.Uint64
	excluded   atomic.Value // map[string]bool
	lookup     func(string) (InlineClip, bool, error)
	restore    func(string) error
	queue      chan inlineCandidate
	done       chan struct{}
	disabled   atomic.Bool
	status     atomic.Value // InlineStatus; reason codes only, never typed text
	attempts   atomic.Uint64
	expanded   atomic.Uint64
	matcher    inlineMatcher    // hook thread only
	window     uintptr          // hook thread only
	pending    *inlineCandidate // hook thread only; waits for the delimiter key to reach the app
}

func (h *Host) SetInlineLookup(lookup func(string) (InlineClip, bool, error)) {
	h.mu.Lock()
	h.inlineLookup = lookup
	h.mu.Unlock()
}

func (h *Host) SetInlineImageRestore(restore func(string) error) {
	h.mu.Lock()
	h.inlineImageRestore = restore
	h.mu.Unlock()
}

func (h *Host) SetInlinePauseHandler(pause func()) {
	h.mu.Lock()
	h.onInlinePause = pause
	h.mu.Unlock()
}

func (h *Host) SetInlineOptions(enabled bool, exclusions string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !enabled {
		if h.inline != nil {
			h.inline.close()
			h.inline = nil
		}
		return nil
	}
	if h.inline == nil {
		if h.inlineLookup == nil {
			return errors.New("inline clip lookup unavailable")
		}
		hook, err := newInlineHook(h.inlineLookup, h.inlineImageRestore)
		if err != nil {
			return err
		}
		h.inline = hook
	}
	h.inline.setExcluded(exclusions)
	return nil
}

func (h *Host) InlineStatus() InlineStatus {
	h.mu.Lock()
	hook := h.inline
	h.mu.Unlock()
	if hook == nil {
		return InlineStatus{State: "off"}
	}
	reason, _ := hook.status.Load().(string)
	return InlineStatus{State: "on", Reason: reason, Attempts: hook.attempts.Load(), Expanded: hook.expanded.Load()}
}

func (h *inlineHook) setExcluded(value string) {
	items := map[string]bool{}
	for _, name := range strings.Split(value, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			items[name] = true
		}
	}
	h.excluded.Store(items)
}

func newInlineHook(lookup func(string) (InlineClip, bool, error), restore func(string) error) (*inlineHook, error) {
	h := &inlineHook{lookup: lookup, restore: restore, queue: make(chan inlineCandidate, 8), done: make(chan struct{})}
	h.status.Store("waiting")
	h.setExcluded("")
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		id, _, _ := getCurrentThreadID.Call()
		h.thread.Store(uint32(id))
		inlineCurrent.Store(h)
		hook, _, err := setWindowsHookEx.Call(whKeyboardLL, inlineCallback, 0, 0)
		if hook == 0 {
			inlineCurrent.CompareAndSwap(h, nil)
			ready <- errors.New("Windows keyboard hook unavailable: " + err.Error())
			close(h.done)
			return
		}
		h.hook.Store(hook)
		mouse, _, mouseErr := setWindowsHookEx.Call(whMouseLL, inlineMouseCallback, 0, 0)
		if mouse == 0 {
			unhookWindowsHookEx.Call(hook)
			inlineCurrent.CompareAndSwap(h, nil)
			ready <- errors.New("Windows mouse focus hook unavailable: " + mouseErr.Error())
			close(h.done)
			return
		}
		h.mouseHook.Store(mouse)
		ready <- nil
		var msg message
		for {
			result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if result == 0 || result == ^uintptr(0) {
				break
			}
		}
		unhookWindowsHookEx.Call(hook)
		unhookWindowsHookEx.Call(mouse)
		inlineCurrent.CompareAndSwap(h, nil)
		close(h.done)
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	workerReady := make(chan error, 1)
	go h.worker(workerReady)
	if err := <-workerReady; err != nil {
		h.close()
		return nil, err
	}
	return h, nil
}

func inlineMouseProc(code, wparam, lparam uintptr) uintptr {
	if h := inlineCurrent.Load(); h != nil && int32(code) >= 0 && (wparam == inlineLButtonDown || wparam == inlineRButtonDown || wparam == inlineMButtonDown) {
		h.matcher.reset()
		h.pending = nil
	}
	result, _, _ := callNextHookEx.Call(0, code, wparam, lparam)
	return result
}

func (h *inlineHook) close() {
	h.disabled.Store(true)
	if thread := h.thread.Load(); thread != 0 {
		postThreadMessage.Call(uintptr(thread), wmQuit, 0, 0)
	}
	<-h.done
	close(h.queue)
	// An unresponsive UIA provider must not delay the kill switch. The worker
	// checks disabled before any injection after its current call returns.
}

func inlineKeyboardProc(code, wparam, lparam uintptr) uintptr {
	pass := func() uintptr { result, _, _ := callNextHookEx.Call(0, code, wparam, lparam); return result }
	h := inlineCurrent.Load()
	if h == nil || int32(code) < 0 {
		return pass()
	}
	key := (*lowLevelKey)(unsafe.Pointer(lparam))
	if key.Flags&llInjected != 0 {
		return pass()
	}
	if wparam == wmKeyUp || wparam == wmSysKeyUp {
		if key.VK == vkSpace && h.pending != nil {
			candidate := *h.pending
			h.pending = nil
			select {
			case h.queue <- candidate:
			default:
			}
		}
		return pass()
	}
	if wparam != wmKeyDown && wparam != wmSysKeyDown {
		return pass()
	}
	h.pending = nil
	gen := h.generation.Add(1)
	window, _, _ := getForegroundWindowInline.Call()
	if window == 0 || window != h.window {
		h.window = window
		h.matcher.reset()
	}
	if window == 0 || ownWindow(window) {
		h.matcher.reset()
		return pass()
	}
	if key.VK == vkBack {
		h.matcher.reset()
		return pass()
	}
	if key.VK == 0x10 {
		return pass()
	} // Shift may be used in an alias.
	var ch rune
	switch key.VK {
	case vkSpace:
		ch = ' '
	case vkTab:
		ch = '\t'
	case vkReturn:
		ch = '\n'
	default:
		var keys [256]byte
		if ok, _, _ := getKeyboardState.Call(uintptr(unsafe.Pointer(&keys[0]))); ok == 0 {
			h.matcher.reset()
			return pass()
		}
		for _, vk := range []uintptr{0x10, 0x11, 0x12, 0x5B, 0x5C} {
			state, _, _ := getAsyncKeyStateInline.Call(vk)
			if state&0x8000 != 0 {
				keys[vk] |= 0x80
			} else {
				keys[vk] &^= 0x80
			}
		}
		if keys[0x11]&0x80 != 0 || keys[0x12]&0x80 != 0 || keys[0x5B]&0x80 != 0 || keys[0x5C]&0x80 != 0 {
			h.matcher.reset()
			return pass()
		}
		var chars [4]uint16
		thread, _, _ := getWindowProcessID.Call(window, 0)
		layout, _, _ := getKeyboardLayout.Call(thread)
		count, _, _ := toUnicodeEx.Call(uintptr(key.VK), uintptr(key.Scan), uintptr(unsafe.Pointer(&keys[0])), uintptr(unsafe.Pointer(&chars[0])), 4, 0, layout)
		if int32(count) != 1 {
			h.matcher.reset()
			return pass()
		}
		ch = rune(chars[0])
	}
	alias := h.matcher.feed(ch)
	if alias == "" {
		return pass()
	}
	// Space stays in the target. Tab/Enter may move focus before the worker can
	// verify the same control, so they are left untouched in this first build.
	if ch != ' ' {
		return pass()
	}
	var info guiThreadInfo
	info.Size = uint32(unsafe.Sizeof(info))
	// A top-level Electron/WebView window can belong to a different thread
	// than its focused renderer control. Thread 0 asks Windows for the actual
	// foreground input thread instead of assuming the top-level HWND's thread.
	if ok, _, _ := getGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info))); ok == 0 || info.Focus == 0 {
		h.status.Store("focus_unavailable")
		return pass()
	}
	h.attempts.Add(1)
	h.status.Store("checking")
	h.pending = &inlineCandidate{alias: alias, window: window, focus: info.Focus, generation: gen}
	return pass()
}

func (h *inlineHook) worker(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized, _, _ := coInitializeEx.Call(0, 0) // MTA; UIA never runs on the hook/UI thread.
	if int32(initialized) < 0 {
		ready <- errors.New("windows UI Automation unavailable")
		return
	}
	defer coUninitialize.Call()
	automation, err := newInlineAutomation()
	if err != nil {
		ready <- err
		return
	}
	defer inlineCOMRelease(automation)
	ready <- nil
	for candidate := range h.queue {
		if h.disabled.Load() {
			continue
		}
		if h.generation.Load() != candidate.generation {
			h.status.Store("input_changed")
			continue
		}
		// Resolve locally before crossing into another app's accessibility provider.
		clip, found, err := h.lookup(candidate.alias)
		if err != nil || !found {
			h.status.Store("shortcut_not_found")
			continue
		}
		started := time.Now()
		if reason := inlineTargetRejection(automation, candidate, h.excluded.Load().(map[string]bool)); reason != "" {
			h.status.Store(reason)
			continue
		}
		// Never paste seconds later even if an unusually slow provider eventually
		// responds. Every attempt still verifies a fresh focused element.
		if time.Since(started) > 500*time.Millisecond {
			h.status.Store("verification_timed_out")
			continue
		}
		if h.disabled.Load() || h.generation.Load() != candidate.generation || !sameInlineFocus(candidate) {
			h.status.Store("focus_changed")
			continue
		}
		var sent bool
		switch {
		case len(clip.Items) > 1:
			sent = h.injectInlineSequence(candidate, clip.Items)
		case clip.Type == "image":
			if h.restore == nil || h.restore(clip.ID) != nil || h.disabled.Load() || h.generation.Load() != candidate.generation || !sameInlineFocus(candidate) {
				h.status.Store("image_unavailable")
				continue
			}
			sent = injectInlineImage(candidate.alias)
		case clip.Content != "" && len([]rune(clip.Content)) <= 4000:
			sent = injectInline(candidate.alias, clip.Content)
		default:
			h.status.Store("clip_unavailable")
			continue
		}
		if sent {
			h.expanded.Add(1)
			h.status.Store("sent")
		} else {
			h.status.Store("send_failed")
		}
	}
}

func (h *inlineHook) injectInlineSequence(candidate inlineCandidate, items []InlineItem) bool {
	checkFocus := func() bool {
		return !h.disabled.Load() && h.generation.Load() == candidate.generation && sameInlineFocus(candidate)
	}
	allText := true
	for _, item := range items {
		if item.Type == "image" {
			allText = false
			break
		}
	}
	if allText {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			parts = append(parts, item.Content)
		}
		return injectInline(candidate.alias, strings.Join(parts, " "))
	}
	// Prepare the first image before removing the typed alias. Later images are
	// restored immediately before each paste, using the existing self-write path.
	if items[0].Type == "image" && (h.restore == nil || h.restore(items[0].ID) != nil || !checkFocus()) {
		return false
	}
	if !sendInlineBackspaces(candidate.alias) {
		return false
	}
	for index, item := range items {
		if !checkFocus() {
			return false
		}
		if index > 0 && !sendInlineText(" ") {
			return false
		}
		if item.Type == "image" {
			if index > 0 && (h.restore == nil || h.restore(item.ID) != nil || !checkFocus()) {
				return false
			}
			if !sendInlinePaste() {
				return false
			}
			// Give the target time to consume this clipboard image before replacing it.
			time.Sleep(180 * time.Millisecond)
		} else if !sendInlineText(item.Content) {
			return false
		}
	}
	return true
}

func sendInlineInputs(inputs []keyboardInput) bool {
	if len(inputs) == 0 {
		return true
	}
	sent, _, _ := sendInputProc.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	return sent == uintptr(len(inputs))
}

func sendInlineBackspaces(alias string) bool {
	inputs := make([]keyboardInput, 0, (len(alias)+2)*2)
	for range len(alias) + 2 {
		inputs = append(inputs, keyboardInput{Type: 1, VK: vkBack}, keyboardInput{Type: 1, VK: vkBack, Flags: keyEventUp})
	}
	return sendInlineInputs(inputs)
}

func sendInlineText(content string) bool {
	inputs := make([]keyboardInput, 0, len(content)*2)
	for _, unit := range utf16.Encode([]rune(content)) {
		inputs = append(inputs, keyboardInput{Type: 1, Scan: unit, Flags: keyEventUnicode}, keyboardInput{Type: 1, Scan: unit, Flags: keyEventUnicode | keyEventUp})
	}
	return sendInlineInputs(inputs)
}

func sendInlinePaste() bool {
	return sendInlineInputs([]keyboardInput{{Type: 1, VK: 0x11}, {Type: 1, VK: 0x56}, {Type: 1, VK: 0x56, Flags: keyEventUp}, {Type: 1, VK: 0x11, Flags: keyEventUp}})
}

func sameInlineFocus(candidate inlineCandidate) bool {
	window, _, _ := getForegroundWindowInline.Call()
	if window != candidate.window {
		return false
	}
	var info guiThreadInfo
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	return ok != 0 && info.Focus == candidate.focus
}

func inlineTargetRejection(automation uintptr, candidate inlineCandidate, excluded map[string]bool) string {
	if !sameInlineFocus(candidate) {
		return "focus_changed"
	}
	if !defaultInputDesktop() {
		return "secure_desktop"
	}
	name := inlineProcessName(candidate.window)
	if name == "" {
		return "app_unavailable"
	}
	if excluded[name] || strings.Contains(name, "1password") || strings.Contains(name, "bitwarden") || strings.Contains(name, "keepass") || strings.Contains(name, "lastpass") || strings.Contains(name, "dashlane") || strings.Contains(name, "nordpass") || strings.Contains(name, "protonpass") || strings.Contains(name, "keeper") {
		return "app_excluded"
	}
	var class [64]uint16
	getClassNameW.Call(candidate.focus, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if strings.EqualFold(syscall.UTF16ToString(class[:]), "Edit") {
		style, _, _ := getWindowLongPtr.Call(candidate.focus, gwlStyle)
		if style&0x20 != 0 {
			return "password_field"
		} // ES_PASSWORD
	}
	return focusedUIAEditRejection(automation, candidate.focus, candidate.window)
}

func defaultInputDesktop() bool {
	desktop, _, _ := openInputDesktop.Call(0, 0, 0x0001) // DESKTOP_READOBJECTS
	if desktop == 0 {
		return false
	}
	defer closeDesktop.Call(desktop)
	var name [64]uint16
	var needed uint32
	ok, _, _ := getUserObjectInformationW.Call(desktop, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&needed)))
	return ok != 0 && strings.EqualFold(syscall.UTF16ToString(name[:]), "Default")
}

func inlineProcessName(window uintptr) string {
	var pid uint32
	getWindowProcessID.Call(window, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	process, _, _ := openProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if process == 0 {
		return ""
	}
	defer closeHandleInline.Call(process)
	var path [512]uint16
	size := uint32(len(path))
	ok, _, _ := queryFullProcessImageNameW.Call(process, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return ""
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(path[:size])))
}

var (
	clsidCUIAutomation8 = syscall.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidIUIAutomation2   = syscall.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0, Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
	iidLegacyAccessible = syscall.GUID{Data1: 0x828055ad, Data2: 0x355b, Data3: 0x4435, Data4: [8]byte{0x86, 0xd5, 0x3b, 0x51, 0xc1, 0x4a, 0x9b, 0x1b}}
	iidUIAValuePattern  = syscall.GUID{Data1: 0xa94cd8b1, Data2: 0x0844, Data3: 0x4cd6, Data4: [8]byte{0x9d, 0x2d, 0x64, 0x05, 0x37, 0xab, 0x39, 0xe9}}
	iidUIATextPattern   = syscall.GUID{Data1: 0x32eba289, Data2: 0x3583, Data3: 0x42c9, Data4: [8]byte{0x9c, 0x59, 0x3b, 0x6d, 0x9a, 0x1e, 0x9b, 0x6a}}
)

func comMethod(object uintptr, index uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(object))
	return *(*uintptr)(unsafe.Pointer(vtbl + index*unsafe.Sizeof(uintptr(0))))
}

func inlineCOMCall(method uintptr, args ...uintptr) uintptr {
	result, _, callErr := syscall.SyscallN(method, args...)
	_ = callErr // COM methods report status through HRESULT, not GetLastError.
	return result
}

func inlineCOMRelease(object uintptr) {
	inlineCOMCall(comMethod(object, 2), object)
}

func inlineElementAriaRole(element uintptr) string {
	var role uintptr
	hr := inlineCOMCall(comMethod(element, 45), element, uintptr(unsafe.Pointer(&role)))
	if int32(hr) < 0 || role == 0 {
		return ""
	}
	defer inlineSysFreeString.Call(role)
	length, _, _ := inlineSysStringLen.Call(role)
	if length == 0 || length > 64 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(role)), int(length)))
}

func inlineElementBool(element uintptr, index uintptr) (bool, bool) {
	var value int32
	hr := inlineCOMCall(comMethod(element, index), element, uintptr(unsafe.Pointer(&value)))
	return value != 0, int32(hr) >= 0
}

func inlineLegacyRoleState(element uintptr) (uint32, uint32, bool) {
	var pattern uintptr
	hr := inlineCOMCall(comMethod(element, 14), element, 10018, uintptr(unsafe.Pointer(&iidLegacyAccessible)), uintptr(unsafe.Pointer(&pattern))) // GetCurrentPatternAs
	if int32(hr) < 0 || pattern == 0 {
		return 0, 0, false
	}
	defer inlineCOMRelease(pattern)
	var role, state uint32
	if hr = inlineCOMCall(comMethod(pattern, 10), pattern, uintptr(unsafe.Pointer(&role))); int32(hr) < 0 { // CurrentRole
		return 0, 0, false
	}
	if hr = inlineCOMCall(comMethod(pattern, 11), pattern, uintptr(unsafe.Pointer(&state))); int32(hr) < 0 { // CurrentState
		return 0, 0, false
	}
	return role, state, true
}

func inlineLegacyTextIsSafe(element uintptr) bool {
	role, state, ok := inlineLegacyRoleState(element)
	return ok && inlineLegacyTextEligible(role, state)
}

func inlineWritableTextPatternIsSafe(element uintptr) bool {
	var valuePattern uintptr
	hr := inlineCOMCall(comMethod(element, 14), element, 10002, uintptr(unsafe.Pointer(&iidUIAValuePattern)), uintptr(unsafe.Pointer(&valuePattern))) // ValuePattern
	if int32(hr) < 0 || valuePattern == 0 {
		return false
	}
	defer inlineCOMRelease(valuePattern)
	readOnly, ok := inlineElementBool(valuePattern, 5) // CurrentIsReadOnly
	if !ok || readOnly {
		return false
	}
	var textPattern uintptr
	hr = inlineCOMCall(comMethod(element, 14), element, 10014, uintptr(unsafe.Pointer(&iidUIATextPattern)), uintptr(unsafe.Pointer(&textPattern))) // TextPattern
	if int32(hr) < 0 || textPattern == 0 {
		return false
	}
	inlineCOMRelease(textPattern)
	return true
}

// Diagnostic flags describe only Windows control capabilities. They contain no
// app name, window title, typed shortcut, or clip content.
func inlineFocusDiagnostic(element uintptr, kind int32, focusable, focusableOK bool, focusWindow, foregroundWindow uintptr) string {
	legacyRole, legacyState, legacyOK := inlineLegacyRoleState(element)
	msaaRole, msaaState, msaaOK := inlineMSAAFocusedRoleState(focusWindow)
	msaaSource := "focus"
	if !msaaOK && foregroundWindow != focusWindow {
		msaaRole, msaaState, msaaOK = inlineMSAAFocusedRoleState(foregroundWindow)
		msaaSource = "foreground"
	}
	var nativeWindow uintptr
	nativeHR := inlineCOMCall(comMethod(element, 36), element, uintptr(unsafe.Pointer(&nativeWindow))) // CurrentNativeWindowHandle
	nativeMatches := int32(nativeHR) >= 0 && nativeWindow != 0 && (nativeWindow == focusWindow || nativeWindow == foregroundWindow)
	var info guiThreadInfo
	info.Size = uint32(unsafe.Sizeof(info))
	guiOK, _, _ := getGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	caretMatches := guiOK != 0 && info.Caret != 0 && (info.Caret == focusWindow || info.Caret == foregroundWindow)
	return fmt.Sprintf("focused_element_flag_missing|kind=%d,focusable=%t/%t,aria=%t,writable=%t,legacy=%d/%x/%t,msaa=%d/%x/%t/%s,native=%t,caret=%t",
		kind, focusable, focusableOK, inlineEditableRole(inlineElementAriaRole(element)), inlineWritableTextPatternIsSafe(element),
		legacyRole, legacyState, legacyOK, msaaRole, msaaState, msaaOK, msaaSource, nativeMatches, caretMatches)
}

type inlineDescendantScan struct {
	nodes        int
	focusClaims  int
	verifiedEdit int
	complete     bool
}

func inlineTreeWalkerElement(walker, method, element uintptr) (uintptr, bool) {
	result := new(uintptr)
	var pinned runtime.Pinner
	pinned.Pin(result)
	hr := inlineCOMCall(comMethod(walker, method), walker, element, uintptr(unsafe.Pointer(result)))
	value := *result
	pinned.Unpin()
	return value, int32(hr) >= 0
}

// Some providers report the focused HWND as a Pane but expose the actual
// editor beneath it. A bounded raw-tree walk may use only an element that
// explicitly claims keyboard focus and an editable role. It never reads Name,
// Value, or text, and a partial or ambiguous walk can never authorize input.
func inlineFocusedEditorDescendant(walker, pane uintptr) (bool, string) {
	scan := inlineDescendantScan{complete: true}
	inlineScanEditorChildren(walker, pane, 0, true, &scan)
	verified := scan.complete && scan.focusClaims == 1 && scan.verifiedEdit == 1
	return verified, fmt.Sprintf("children=%d,focus=%d,edit=%d,complete=%t", scan.nodes, scan.focusClaims, scan.verifiedEdit, scan.complete)
}

func inlineScanEditorChildren(walker, parent uintptr, depth int, safePath bool, scan *inlineDescendantScan) {
	const (
		maxNodes = 64
		maxDepth = 6
	)
	child, ok := inlineTreeWalkerElement(walker, 4, parent) // GetFirstChildElement
	if !ok {
		scan.complete = false
		if child != 0 {
			inlineCOMRelease(child)
		}
		return
	}
	for child != 0 {
		if scan.nodes >= maxNodes {
			scan.complete = false
			inlineCOMRelease(child)
			return
		}
		scan.nodes++
		password, passwordOK := inlineElementBool(child, 35)
		enabled, enabledOK := inlineElementBool(child, 28)
		childSafe := safePath && passwordOK && !password && enabledOK && enabled
		focused, focusOK := inlineElementBool(child, 26)
		if focusOK && focused {
			scan.focusClaims++
			if childSafe {
				focusable, focusableOK := inlineElementBool(child, 27)
				var kind int32
				kindHR := inlineCOMCall(comMethod(child, 21), child, uintptr(unsafe.Pointer(&kind)))
				if focusableOK && focusable && int32(kindHR) >= 0 &&
					(kind == 50004 || inlineEditableRole(inlineElementAriaRole(child)) || inlineWritableTextPatternIsSafe(child)) {
					scan.verifiedEdit++
				}
			}
		}
		if depth < maxDepth {
			inlineScanEditorChildren(walker, child, depth+1, childSafe, scan)
		} else {
			grandchild, ok := inlineTreeWalkerElement(walker, 4, child)
			if !ok || grandchild != 0 {
				scan.complete = false
			}
			if grandchild != 0 {
				inlineCOMRelease(grandchild)
			}
		}
		next, ok := inlineTreeWalkerElement(walker, 6, child) // GetNextSiblingElement
		inlineCOMRelease(child)
		if !ok {
			scan.complete = false
			if next != 0 {
				inlineCOMRelease(next)
			}
			return
		}
		if !scan.complete {
			if next != 0 {
				inlineCOMRelease(next)
			}
			return
		}
		child = next
	}
}

// Reuse only the COM client, never a target element or a safety verdict.
// IUIAutomation2's timeout setters are slots 61/63 in UIAutomationClient.h.
func newInlineAutomation() (uintptr, error) {
	var automation uintptr
	hr, _, _ := inlineCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, 1, uintptr(unsafe.Pointer(&iidIUIAutomation2)), uintptr(unsafe.Pointer(&automation)))
	if int32(hr) < 0 || automation == 0 {
		return 0, errors.New("windows UI Automation unavailable")
	}
	for _, slot := range []uintptr{61, 63} {
		if hr := inlineCOMCall(comMethod(automation, slot), automation, 200); int32(hr) < 0 {
			inlineCOMRelease(automation)
			return 0, errors.New("windows UI Automation timeouts unavailable")
		}
	}
	return automation, nil
}

func focusedUIAEditRejection(automation, focusWindow, foregroundWindow uintptr) string {
	var focused uintptr
	hr := inlineCOMCall(comMethod(automation, 8), automation, uintptr(unsafe.Pointer(&focused)))
	if int32(hr) < 0 || focused == 0 {
		return "focused_field_unavailable"
	}
	defer inlineCOMRelease(focused)
	password, ok := inlineElementBool(focused, 35)
	if !ok {
		return "password_check_unavailable"
	}
	if password {
		return "password_field"
	}
	enabled, ok := inlineElementBool(focused, 28)
	if !ok {
		return "enabled_check_unavailable"
	}
	if !enabled {
		return "field_disabled"
	}
	var kind int32
	kindHR := inlineCOMCall(comMethod(focused, 21), focused, uintptr(unsafe.Pointer(&kind)))
	hasFocus, focusOK := inlineElementBool(focused, 26)
	focusable, focusableOK := inlineElementBool(focused, 27)
	if focusOK && hasFocus && focusableOK && focusable && int32(kindHR) >= 0 && kind == 50004 { // Edit. A Document alone may be read-only.
		return ""
	}
	if focusOK && hasFocus && focusableOK && focusable && inlineEditableRole(inlineElementAriaRole(focused)) {
		return ""
	}
	if focusOK && hasFocus && focusableOK && focusable && inlineWritableTextPatternIsSafe(focused) {
		return ""
	}
	if inlineLegacyTextIsSafe(focused) {
		return ""
	}
	// Chromium-based editors can expose a generic UIA focus node while their
	// focused text role is available through the HWND's MSAA focus object.
	// UIA must still have verified that the focused element is enabled and is
	// not a password field before this independent role check can qualify it.
	if inlineMSAAFocusedTextIsSafe(focusWindow) || (foregroundWindow != focusWindow && inlineMSAAFocusedTextIsSafe(foregroundWindow)) {
		return ""
	}
	if !focusOK {
		return "focus_property_unavailable"
	}
	// Some desktop composers return a focusable UIA pane whose focus flag is
	// false even though the exact focused HWND reports a focused MSAA client.
	// That generic role alone never qualifies a field. It only permits a
	// bounded walk to an explicitly editable, focusable UIA ancestor below.
	var msaaClientRole, msaaClientState uint32
	var msaaClientOK bool
	if !hasFocus && focusableOK && focusable && int32(kindHR) >= 0 && kind == 50033 {
		msaaClientRole, msaaClientState, msaaClientOK = inlineMSAAFocusedRoleState(focusWindow)
	}
	msaaPaneFocus := msaaClientOK && inlineMSAAClientEditorFocusConfirmed(msaaClientRole, msaaClientState, focusable, focusableOK, true, true)
	if !hasFocus && !msaaPaneFocus {
		return inlineFocusDiagnostic(focused, kind, focusable, focusableOK, focusWindow, foregroundWindow)
	}
	if int32(kindHR) < 0 {
		return "control_type_unavailable"
	}
	if !inlineCanInheritEditorRole(kind) {
		return "editor_role_missing"
	}
	// Instagram and WhatsApp Web can put UIA focus on a generic child of a
	// contenteditable composer. Inspect only a short ancestor chain; a known
	// textbox/searchbox parent must itself be enabled, focusable, and not a
	// password field. Unknown editors still abstain.
	var walker uintptr
	hr = inlineCOMCall(comMethod(automation, 16), automation, uintptr(unsafe.Pointer(&walker))) // RawViewWalker
	if int32(hr) < 0 || walker == 0 {
		return "editor_role_missing"
	}
	defer inlineCOMRelease(walker)
	element := focused
	path := fmt.Sprintf("%d", kind)
	for range 6 {
		var parent uintptr
		hr = inlineCOMCall(comMethod(walker, 3), walker, element, uintptr(unsafe.Pointer(&parent))) // GetParentElement
		if int32(hr) < 0 || parent == 0 {
			return "editor_role_missing|path=" + path
		}
		defer inlineCOMRelease(parent)
		password, ok := inlineElementBool(parent, 35)
		if !ok {
			return "password_check_unavailable"
		}
		if password {
			return "password_field"
		}
		enabled, ok := inlineElementBool(parent, 28)
		if !ok {
			return "enabled_check_unavailable"
		}
		if !enabled {
			return "field_disabled"
		}
		var parentKind int32
		kindOK := inlineCOMCall(comMethod(parent, 21), parent, uintptr(unsafe.Pointer(&parentKind)))
		if int32(kindOK) < 0 {
			return "control_type_unavailable"
		}
		path += fmt.Sprintf(">%d", parentKind)
		if inlineLegacyTextIsSafe(parent) {
			return ""
		}
		if parentKind == 50004 || inlineEditableRole(inlineElementAriaRole(parent)) || inlineWritableTextPatternIsSafe(parent) {
			focusable, ok := inlineElementBool(parent, 27)
			parentFocused, parentFocusOK := inlineElementBool(parent, 26)
			// A non-focusable editor container may own the focused, focusable
			// child returned by GetFocusedElement. Require both focus flags on
			// that child instead of accepting an unverified container.
			childFocusable, childOK := inlineElementBool(focused, 27)
			if inlineEditorFocusConfirmed(hasFocus, focusOK, focusable, ok, childFocusable, childOK) {
				return ""
			}
			if parentFocusOK && parentFocused && ok && focusable {
				return ""
			}
			if msaaClientOK && inlineMSAAClientEditorFocusConfirmed(msaaClientRole, msaaClientState, childFocusable, childOK, focusable, ok) {
				return ""
			}
			if !ok {
				return "editor_focusability_unavailable"
			}
			return "editor_parent_not_focusable"
		}
		if !inlineCanInheritEditorRole(parentKind) {
			if msaaPaneFocus && parentKind == 50032 { // Window; never search below a button or other unknown parent.
				if verified, detail := inlineFocusedEditorDescendant(walker, focused); verified {
					return ""
				} else {
					return "editor_role_missing|path=" + path + "," + detail
				}
			}
			return "editor_role_missing|path=" + path
		}
		element = parent
	}
	return "editor_role_missing|path=" + path
}

func injectInline(alias, content string) bool {
	inputs := make([]keyboardInput, 0, (len(alias)+2)*2+len(content)*4)
	for range len(alias) + 2 {
		inputs = append(inputs, keyboardInput{Type: 1, VK: vkBack}, keyboardInput{Type: 1, VK: vkBack, Flags: keyEventUp})
	}
	for _, unit := range utf16.Encode([]rune(content)) {
		inputs = append(inputs, keyboardInput{Type: 1, Scan: unit, Flags: keyEventUnicode}, keyboardInput{Type: 1, Scan: unit, Flags: keyEventUnicode | keyEventUp})
	}
	inputs = append(inputs, keyboardInput{Type: 1, VK: vkSpace}, keyboardInput{Type: 1, VK: vkSpace, Flags: keyEventUp})
	return sendInlineInputs(inputs)
}

func injectInlineImage(alias string) bool {
	inputs := make([]keyboardInput, 0, (len(alias)+2)*2+4)
	for range len(alias) + 2 {
		inputs = append(inputs, keyboardInput{Type: 1, VK: vkBack}, keyboardInput{Type: 1, VK: vkBack, Flags: keyEventUp})
	}
	inputs = append(inputs, keyboardInput{Type: 1, VK: 0x11}, keyboardInput{Type: 1, VK: 0x56}, keyboardInput{Type: 1, VK: 0x56, Flags: keyEventUp}, keyboardInput{Type: 1, VK: 0x11, Flags: keyEventUp})
	return sendInlineInputs(inputs)
}
