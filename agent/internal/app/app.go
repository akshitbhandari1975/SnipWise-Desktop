// Package app wires the agent's components together and owns its lifecycle.
//
// It is the only place that knows the whole shape of the running agent. Every
// other package is handed the interfaces it needs, which keeps them testable
// without a tray, a clipboard, or a display.
package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform"
)

// Version is stamped at build time by the release pipeline. The linker target
// is this fully qualified symbol, not "main.version":
//
//	-ldflags "-X github.com/snipwise/agent/internal/app.Version=1.2.3"
//
// An unknown -X symbol is ignored without an error, so a wrong target produces
// an agent that reports "dev" forever rather than a build failure. It is the
// agent's build identity and is reported to the API so the console can list
// paired devices with something more useful than "unknown".
var Version = "dev"

// Config is the agent's startup configuration. Phase 1 grows this; today it
// carries only the identity that must be stable before anything else runs.
//
// Log level is deliberately absent: it belongs to the *slog.Logger, and
// duplicating it here would let the two disagree.
type Config struct {
	// DeviceID is this machine's stable id, generated on first run and then
	// persisted. It is the author identity stamped onto every op this device
	// writes, so changing it would orphan the device's own history.
	DeviceID string
}

// App is the agent's top-level lifecycle.
type App struct {
	cfg      Config
	log      *slog.Logger
	tray     platform.Tray
	hotkey   platform.Hotkey
	capture  CaptureRunner
	restorer SnipRestorer

	mu      sync.Mutex
	running bool
	// Window visibility is updated by the native webview host. A stored snip
	// may have arrived while either window is in use; in that case the UI's
	// live insert is the feedback, rather than a system notification.
	windowsVisible    map[platform.WindowKind]bool
	copyToastsEnabled bool
}

// CaptureRunner is the local capture loop. It owns no tray or webview calls;
// the app is told only when a guarded transaction has committed.
type CaptureRunner interface{ Run(context.Context) error }

// SnipRestorer writes a selected local snip through the native clipboard
// adapter. It is called by the future IPC bridge without touching the server.
type SnipRestorer interface {
	Restore(context.Context, uuid.UUID) error
}

// SetCaptureRunner wires capture before Run. It cannot be swapped while the
// agent is running, which avoids losing an in-flight clipboard event.
func (a *App) SetCaptureRunner(r CaptureRunner) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return errors.New("app: cannot change capture while running")
	}
	a.capture = r
	return nil
}

func (a *App) SetSnipRestorer(r SnipRestorer) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return errors.New("app: cannot change restorer while running")
	}
	a.restorer = r
	return nil
}

func (a *App) RestoreSnip(ctx context.Context, id uuid.UUID) error {
	a.mu.Lock()
	restorer := a.restorer
	a.mu.Unlock()
	if restorer == nil {
		return errors.New("app: snip restorer is not configured")
	}
	return restorer.Restore(ctx, id)
}

// New builds an App. tray and hotkey may be nil, in which case Run will start
// but do nothing observable; that keeps unit tests and headless CI simple.
func New(cfg Config, log *slog.Logger, tray platform.Tray, hotkey platform.Hotkey) *App {
	if log == nil {
		log = slog.Default()
	}
	return &App{
		cfg: cfg, log: log, tray: tray, hotkey: hotkey,
		windowsVisible:    make(map[platform.WindowKind]bool),
		copyToastsEnabled: true,
	}
}

// Run blocks until ctx is canceled or the user quits from the tray.
//
// The ordering here is deliberate. The hotkey is registered last, because
// registering it before the tray exists means a chord press arrives with
// nowhere to render, and the user sees nothing happen.
func (a *App) Run(ctx context.Context) error {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return errors.New("app: already running")
	}
	a.running = true
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.running = false
		a.mu.Unlock()
	}()

	a.log.Info("snipwise agent starting",
		slog.String("version", Version),
		slog.String("device", a.cfg.DeviceID),
	)

	if a.tray != nil {
		if err := a.tray.Show(ctx); err != nil && !errors.Is(err, platform.ErrUnsupported) {
			return err
		}
		// Not `_ = a.tray.Hide()`: a tray that fails to hide leaves an icon the
		// user cannot remove without a task-manager trip, which is worth a
		// warning rather than a silent discard.
		defer func() {
			if err := a.tray.Hide(); err != nil {
				a.log.Warn("failed to hide tray", slog.Any("err", err))
			}
		}()
	}

	quit := a.waitForQuit(ctx)
	captureCtx, cancelCapture := context.WithCancel(ctx)
	defer cancelCapture()
	var captureDone chan error
	if a.capture != nil {
		captureDone = make(chan error, 1)
		go func() { captureDone <- a.capture.Run(captureCtx) }()
	}
	if a.hotkey != nil {
		// Phase 1 wires Win+V / Cmd+Shift+V here. The chord must not be
		// registered until the tray is up, so this stays after the Show call.
		a.log.Debug("hotkeys not yet registered; phase 1")
	}

	a.log.Info("snipwise agent running; press the tray icon to quit")
	captureExited := false
	select {
	case <-ctx.Done():
		a.log.Info("context canceled, shutting down")
	case <-quit:
		a.log.Info("quit requested from tray")
	case err := <-captureDone:
		captureExited = true
		if err == nil && ctx.Err() == nil {
			return errors.New("app: capture stopped unexpectedly")
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	cancelCapture()
	if captureDone != nil && !captureExited {
		if err := <-captureDone; err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}

	if a.hotkey != nil {
		if err := a.hotkey.UnregisterAll(); err != nil {
			a.log.Warn("failed to release hotkeys", slog.Any("err", err))
		}
	}
	return ctx.Err()
}

// waitForQuit returns a channel closed when the tray asks to quit, or a
// never-closed channel when there is no tray.
func (a *App) waitForQuit(ctx context.Context) <-chan struct{} {
	if a.tray == nil {
		return make(chan struct{})
	}
	return a.tray.Quit()
}
