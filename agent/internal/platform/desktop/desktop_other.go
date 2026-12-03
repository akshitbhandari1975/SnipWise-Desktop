//go:build !windows

package desktop

import (
	"context"
	"github.com/snipwise/agent/internal/platform"
)

// The headless development agent keeps capture and local storage available on
// non-Windows hosts until their native window adapters are implemented.
type Host struct{ quit chan struct{} }

func New(func(platform.WindowKind, bool)) *Host                { return &Host{quit: make(chan struct{})} }
func (*Host) Show(context.Context) error                       { return platform.ErrUnsupported }
func (*Host) Hide() error                                      { return nil }
func (*Host) SetTitle(string) error                            { return nil }
func (*Host) SetMenu([]platform.MenuItem) error                { return nil }
func (*Host) OnMenuItem(string, func()) error                  { return nil }
func (*Host) Notify(string, string) error                      { return platform.ErrUnsupported }
func (h *Host) Quit() <-chan struct{}                          { return h.quit }
func (*Host) RequestQuit()                                     {}
func (*Host) HideWindow()                                      {}
func (*Host) NotifyCapture()                                   {}
func (*Host) NotifyLibraryChanged()                            {}
func (*Host) Emit(string, string, any)                         {}
func (*Host) Say(string, string) bool                          { return false }
func (*Host) SetSoundEnabled(bool)                             {}
func (*Host) OpenDashboard()                                   {}
func (*Host) OpenConversion(string)                            {}
func (*Host) ShowShelf()                                       {}
func (*Host) BeginDockDrag()                                   {}
func (*Host) MoveDockDrag()                                    {}
func (*Host) EndDockDrag()                                     {}
func (*Host) BeginSnipDrag(platform.DragPayload, string) error { return platform.ErrUnsupported }
func (*Host) ShowDragHandle(string, string, float64, float64, float64, float64) error {
	return platform.ErrUnsupported
}
func (*Host) HideDragHandle() {}
func (*Host) SetDragHandle(func(string, string) (platform.DragPayload, error), func(string, string, bool)) {
}
func (*Host) PasteIntoPrevious() error                               { return platform.ErrUnsupported }
func (*Host) PlaceDock(string)                                       {}
func (*Host) DashboardAction(string)                                 {}
func (*Host) Shortcut() string                                       { return "Unavailable" }
func (*Host) SetPreferredShortcut(string)                            {}
func (*Host) SetStartHidden(bool)                                    {}
func (*Host) SetMascot(bool, string)                                 {}
func (*Host) SetMascotCornerHandler(func(string))                    {}
func (*Host) SetMascotToggleHandler(func())                          {}
func (*Host) SetInlineLookup(func(string) (InlineClip, bool, error)) {}
func (*Host) SetInlineImageRestore(func(string) error)               {}
func (*Host) SetInlinePauseHandler(func())                           {}
func (*Host) SetInlineOptions(bool, string) error                    { return platform.ErrUnsupported }
func (*Host) InlineStatus() InlineStatus                             { return InlineStatus{State: "off"} }
func (*Host) SetShortcut(string) (string, error)                     { return "Unavailable", platform.ErrUnsupported }
func (*Host) ConversionAction(string)                                {}
func (*Host) Run(ctx context.Context, _, _ string) error             { <-ctx.Done(); return ctx.Err() }

func (*Host) IslandAction(string) {}

func (*Host) OpenIslandConversion(string) {}
