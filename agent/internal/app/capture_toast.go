package app

import (
	"errors"
	"log/slog"

	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/pkg/snipmodel"
)

// SetWindowVisible records the native host's current window state. Call it
// after a successful Show or Hide, including focus-loss hiding of the popup.
// Dashboard and island visibility are tracked independently. Copy feedback is
// routed separately: Pal speaks when visible, otherwise one centered notice.
func (a *App) SetWindowVisible(kind platform.WindowKind, visible bool) {
	a.mu.Lock()
	a.windowsVisible[kind] = visible
	a.mu.Unlock()
}

// SetCopyToastsEnabled applies the user's local notification preference.
func (a *App) SetCopyToastsEnabled(enabled bool) {
	a.mu.Lock()
	a.copyToastsEnabled = enabled
	a.mu.Unlock()
}

// OnSnipStored is the capture pipeline's post-commit hook. Never call it for
// a raw clipboard event: that would reveal activity from sensitive sources.
//
// The notice names only the clip's type. It never includes clipboard content
// or source metadata. Showing it is optional feedback, so an unavailable
// notification backend never turns a successful local save into a failure.
func (a *App) OnSnipStored(kind snipmodel.SnipType) {
	a.notifySafeCopy(savedTitle(kind), "Kept privately on this device")
}

// OnRecognizedCopy acknowledges a guarded duplicate of the newest stored
// clip. It gives feedback on repeated Copy without creating a duplicate row.
func (a *App) OnRecognizedCopy() {
	a.notifySafeCopy("Already saved", "It's at the top of your history")
}

func savedTitle(kind snipmodel.SnipType) string {
	switch kind {
	case snipmodel.SnipTypeImage:
		return "Image saved"
	case snipmodel.SnipTypeLink:
		return "Link saved"
	case snipmodel.SnipTypeCode:
		return "Code saved"
	case snipmodel.SnipTypeColor:
		return "Color saved"
	default:
		return "Text saved"
	}
}

// Companion is an optional on-screen character that can speak a notice. It
// is separate from the app windows, so it speaks even while they are open.
type Companion interface {
	Say(title, body string) bool
}

func (a *App) notifySafeCopy(title, body string) {
	a.mu.Lock()
	enabled := a.copyToastsEnabled
	tray := a.tray
	a.mu.Unlock()

	if !enabled || tray == nil {
		return
	}
	if companion, ok := tray.(Companion); ok && companion.Say(title, body) {
		return
	}
	if err := tray.Notify(title, body); err != nil && !errors.Is(err, platform.ErrUnsupported) {
		a.log.Warn("failed to show copy notification", slog.Any("err", err))
	}
}
