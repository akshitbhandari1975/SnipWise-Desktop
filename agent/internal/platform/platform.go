// Package platform is the agent's boundary with the operating system.
//
// Every OS call the agent makes goes through one of these interfaces, and the
// implementations live in subpackages. That rule is not stylistic: the tray
// dependency this project depends on is young (gogpu/systray v0.1.2) and may
// stall, and the interface is what keeps that risk contained to one package.
//
// Nothing in this file may import a platform-specific package. If an
// implementation needs one, it belongs in platform/<name>, not here.
package platform

import (
	"context"
	"errors"
	"io"
)

// ErrUnsupported is returned by an implementation that cannot provide a
// capability on the current OS. Callers are expected to degrade rather than
// fail: the agent must still run, just with less.
//
// This is what lets a Linux developer build run the full test suite while
// watching behavior that is genuinely Windows- or macOS-only.
var ErrUnsupported = errors.New("platform: capability not supported on this OS")

// Tray is the system notification-area icon and its menu.
type Tray interface {
	// Show puts the icon in the notification area.
	Show(ctx context.Context) error
	// Hide removes it. On macOS this also controls whether the app appears in
	// the Dock, so it is not purely cosmetic.
	Hide() error
	// SetTitle updates the tooltip / label.
	SetTitle(title string) error
	// SetMenu replaces the menu. A nil item disables that entry.
	SetMenu(items []MenuItem) error
	// Notify shows a transient notification.
	Notify(title, body string) error
	// Quit signals the agent should exit. It is delivered on the returned
	// channel rather than by calling os.Exit, so shutdown can flush the op
	// log first.
	Quit() <-chan struct{}
	// OnMenuItem registers a handler. It is separate from SetMenu so that a
	// rebuild of the menu does not drop handlers.
	OnMenuItem(id string, fn func()) error
}

// MenuItem is one entry in the tray menu. An item with an empty ID is a
// separator.
type MenuItem struct {
	ID      string
	Label   string
	Enabled bool
	// Checked renders a checkmark. Only meaningful when IsCheck is true.
	Checked bool
	IsCheck bool
	// Accelerator is displayed right-aligned, e.g. "Ctrl+Shift+V".
	Accelerator string
}

// ClipboardData is an observed clipboard change. Sensitive and SelfWrite are
// trusted flags supplied by the native adapter, never inferred from content.
// In particular, the capture pipeline must reject Sensitive before hashing or
// persisting Bytes.
type ClipboardData struct {
	MIME      string
	Bytes     []byte
	Sensitive bool
	SelfWrite bool
}

// Clipboard is the agent's session-local clipboard boundary. Watch is native
// event-driven on Windows. WriteText returns a channel fired when another app
// later replaces the copy; the adapter also marks our write as SelfWrite so it
// cannot loop back into capture.
type Clipboard interface {
	Watch(ctx context.Context) <-chan ClipboardData
	WriteText(ctx context.Context, text string) (<-chan struct{}, error)
	WriteImage(ctx context.Context, png []byte) (<-chan struct{}, error)
}

// DragPayload describes the content the agent asks the native drag source to
// carry out of our windows. It is assembled from local store reads only; no
// drag path ever touches the live clipboard, so no capture guard is involved.
// PNG bytes are already downscaled at capture time.
type DragPayload struct {
	Kind DragKind
	PNG  []byte // image payload
	Text string // text, code, and color payloads; the link target for DragLink
	// InternalID, when set, lets our own Dashboard accept the drop as a folder
	// move. It is a clip identifier, never content.
	InternalID string
	// FileName names the temporary file image drops deliver (no extension).
	FileName string
}

// DragKind selects which native clipboard formats the drag source offers.
type DragKind uint8

const (
	DragText DragKind = iota + 1
	DragImage
	DragLink
)

// DataPaths resolves private local storage in the user's login profile.
type DataPaths interface {
	DatabasePath() (string, error)
}

// UpdateInstaller starts a verified installer after the agent has shut down.
type UpdateInstaller interface {
	Launch(path string) error
}

// UpdateStore owns filesystem operations for staged installers.
type UpdateStore interface {
	Path(name string) (string, error)
	Verify(path string, expectedHash []byte, size int64) bool
	Stage(name string, source io.Reader, expectedHash []byte, size int64) (string, error)
}

// Hotkey is a system-wide keyboard shortcut.
//
// Registration must be global but scoped to the current user's session. The
// agent is never a service precisely because Session 0 cannot see the
// interactive desktop's clipboard or hotkeys.
type Hotkey interface {
	// Register claims a chord. It must fail, not silently steal, if the chord
	// is already owned by another process.
	Register(id string, chord Chord) error
	// Unregister releases it.
	Unregister(id string) error
	// Pressed returns a channel of fired hotkey ids.
	Pressed() <-chan string
	// UnregisterAll releases everything, for clean shutdown.
	UnregisterAll() error
}

// Chord is a key combination. Modifiers are held separately from the key so
// that the same struct can express "Win+V" and "Cmd+Shift+V".
type Chord struct {
	Mod Mod
	Key Key
}

// Mod is a bitmask of modifier keys.
type Mod uint8

const (
	ModShift Mod = 1 << iota
	ModControl
	ModAlt
	ModSuper // Windows key or Command
)

// String renders the chord the way platform docs and UI copy write it.
func (m Mod) String() string {
	var out string
	if m&ModControl != 0 {
		out += "Ctrl+"
	}
	if m&ModAlt != 0 {
		out += "Alt+"
	}
	if m&ModShift != 0 {
		out += "Shift+"
	}
	if m&ModSuper != 0 {
		out += "Super+"
	}
	return out
}

// Key is a non-modifier key.
type Key uint16

const (
	KeyUnknown Key = iota
	KeyA
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
	Key0
	Key1
	Key2
	Key3
	Key4
	Key5
	Key6
	Key7
	Key8
	Key9
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyEscape
	KeyEnter
	KeySpace
	KeyTab
	KeyBackspace
	KeyDelete
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
)

// Webview hosts the agent's React UI inside the agent process.
//
// It is a view, not a browser: there is no address bar, no navigation, and no
// way to reach the network. The only content it ever loads is the bundle
// compiled into the agent binary.
type Webview interface {
	// Show makes the view visible and focuses it.
	Show() error
	// Hide makes it invisible without tearing it down. The hotkey path
	// depends on this being cheap: showing the popup must be well under
	// 100ms, and rebuilding a webview is not.
	Hide() error
	// Toggle flips visibility, which is what the default hotkey binds to.
	Toggle() error
	// Navigate replaces the rendered document.
	Navigate(url string) error
	// Eval runs JavaScript in the view and returns its result as JSON.
	Eval(js string) ([]byte, error)
	// Bounds reports the view's current size, so the popup can size itself to
	// its content.
	Bounds() (w, h int, err error)
	// OnMessage registers a handler for messages sent by the UI over the
	// injected bridge.
	OnMessage(fn func(payload []byte))
	// Close tears the view down.
	Close() error
}

// WindowKind distinguishes the agent's views, which have different
// lifetimes and focus behavior.
type WindowKind string

const (
	// WindowPopup is the hotkey surface. It is created once, then shown and
	// hidden. Focus follows the user; losing focus hides it.
	WindowPopup WindowKind = "popup"
	// WindowMain is the full dashboard.
	WindowMain WindowKind = "main"
	// WindowIsland is the expanded notch tray, separate from the hotkey dock.
	WindowIsland WindowKind = "island"
)
