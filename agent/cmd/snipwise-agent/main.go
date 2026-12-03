// Command snipwise-agent is the Snipwise desktop process.
//
// It runs in the user's interactive login session, never as a Windows service
// and never as a launchd system daemon: Session 0 has a clipboard the user
// never sees, so a service-hosted agent would be invisible by construction.
// See PROJECT.md §4.4 and the Agent run rule in AGENTS.md.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/account"
	"github.com/snipwise/agent/internal/app"
	"github.com/snipwise/agent/internal/clipboard"
	"github.com/snipwise/agent/internal/cloud"
	"github.com/snipwise/agent/internal/driveauth"
	"github.com/snipwise/agent/internal/ipc"
	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/agent/internal/platform/bootapi"
	"github.com/snipwise/agent/internal/platform/browser"
	nativeclipboard "github.com/snipwise/agent/internal/platform/clipboard"
	"github.com/snipwise/agent/internal/platform/desktop"
	"github.com/snipwise/agent/internal/platform/paths"
	"github.com/snipwise/agent/internal/platform/secrets"
	platformupdates "github.com/snipwise/agent/internal/platform/updates"
	"github.com/snipwise/agent/internal/store"
	"github.com/snipwise/agent/internal/update"
	"github.com/snipwise/pkg/snipmodel"
)

var updateOnExit *update.Ready

func main() {
	// os.Exit lives here, not in run, so that run's defers have already
	// executed by the time we bail out. Calling os.Exit from inside run would
	// skip `defer stop()` and leave the default signal handler unrestored.
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "snipwise-agent: %v\n", err)
		os.Exit(1)
	}
	if updateOnExit != nil {
		if err := launchVerifiedUpdate(updateOnExit, platformupdates.Installer{}); err != nil {
			fmt.Fprintf(os.Stderr, "snipwise-agent: %v\n", err)
			os.Exit(1)
		}
	}
}

func launchVerifiedUpdate(ready *update.Ready, installer platform.UpdateInstaller) error {
	if ready == nil || !ready.Verify() {
		return errors.New("update: staged installer failed final verification")
	}
	return installer.Launch(ready.Path)
}

func run() error {
	desktop.EnableDPIAwareness()
	// Capture-path chatter is Debug and must not be on by default: the
	// watcher fires constantly and would drown everything else. The file
	// stream keeps field failures analyzable; GUI builds have no stderr.
	diag, diagErr := (paths.Local{}).DiagnosticsLog()
	logFile := diagnosticsSink(diag, diagErr)
	if diag != nil {
		defer diag.Close()
	}
	log := slog.New(newMultiHandler(os.Stderr, logFile, slog.LevelInfo))
	slog.SetDefault(log)

	// SIGINT/SIGTERM cancel the context so Run can release hotkeys and flush
	// the op log before exiting. os.Exit in a signal handler would skip that.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath, err := (paths.Local{}).DatabasePath()
	if err != nil {
		return err
	}
	localStore, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer localStore.Close()
	clip, err := nativeclipboard.New()
	if err != nil {
		return fmt.Errorf("initialize session clipboard: %w", err)
	}
	var a *app.App
	host := desktop.New(func(kind platform.WindowKind, visible bool) {
		if a != nil {
			a.SetWindowVisible(kind, visible)
		}
	})
	a = app.New(app.Config{}, log, host, nil)
	processor := clipboard.NewProcessor(clip, localStore, func(kind snipmodel.SnipType) {
		a.OnSnipStored(kind)
		host.NotifyCapture()
	})
	processor.SetOnRepeat(a.OnRecognizedCopy)
	if err := a.SetCaptureRunner(processor); err != nil {
		return err
	}
	if err := a.SetSnipRestorer(clipboard.NewRestorer(clip, localStore)); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return runDesktop(ctx, a, host, localStore, clip)
	}
	if err := a.Run(ctx); err != nil && !isExpectedShutdown(err) {
		log.Error("agent exited with an error", slog.Any("err", err))
		return err
	}
	return nil
}

func runDesktop(ctx context.Context, a *app.App, host *desktop.Host, localStore *store.Store, clip platform.Clipboard) error {
	settings, err := localStore.GetSettings(ctx)
	if err != nil {
		return err
	}
	host.SetPreferredShortcut(settings.Shortcut)
	host.SetMascot(settings.MascotEnabled, settings.MascotCorner)
	host.SetSoundEnabled(settings.SoundEnabled)
	host.SetInlineLookup(func(alias string) (desktop.InlineClip, bool, error) {
		lookupCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		clip, found, err := localStore.LookupInlineShortcut(lookupCtx, alias)
		result := desktop.InlineClip{ID: clip.ID, Type: clip.Type.String(), Content: clip.Content}
		for _, item := range clip.Items {
			result.Items = append(result.Items, desktop.InlineItem{ID: item.ID, Type: item.Type.String(), Content: item.Content})
		}
		return result, found, err
	})
	host.SetInlineImageRestore(func(id string) error {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return err
		}
		restoreCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return a.RestoreSnip(restoreCtx, parsed)
	})
	host.SetInlinePauseHandler(func() {
		_ = host.SetInlineOptions(false, "")
		current, err := localStore.GetSettings(context.Background())
		if err == nil && current.InlineEnabled {
			current.InlineEnabled = false
			if err := localStore.SaveSettings(context.Background(), current); err != nil {
				slog.Warn("could not save paused inline shortcuts", slog.Any("err", err))
			}
		}
		host.Emit("dashboard", "snipwise-settings-changed", nil)
		host.Emit("shelf", "snipwise-settings-changed", nil)
	})
	if settings.InlineEnabled {
		if err := host.SetInlineOptions(true, settings.InlineExcludedApps); err != nil {
			slog.Warn("inline shortcuts unavailable; disabling until turned on again", slog.Any("err", err))
			settings.InlineEnabled = false
			if saveErr := localStore.SaveSettings(ctx, settings); saveErr != nil {
				slog.Warn("could not save inline shortcut state", slog.Any("err", saveErr))
			}
		}
	}
	host.SetMascotCornerHandler(func(corner string) {
		current, err := localStore.GetSettings(context.Background())
		if err != nil {
			slog.Warn("could not read mascot settings", slog.Any("err", err))
			return
		}
		current.MascotCorner = corner
		if err := localStore.SaveSettings(context.Background(), current); err != nil {
			slog.Warn("could not save mascot position", slog.Any("err", err))
		}
	})
	for _, arg := range os.Args[1:] {
		if arg == "--background" {
			host.SetStartHidden(true)
			break
		}
	}
	if err := desktop.ConfigureStartup(settings.StartAtLogin); err != nil {
		slog.Warn("could not configure start at login", slog.Any("err", err))
	}
	cleanup := func() {
		current, err := localStore.GetSettings(ctx)
		if err != nil {
			slog.Warn("could not read cleanup setting", slog.Any("err", err))
			return
		}
		if _, err := localStore.CleanupHistory(ctx, current.Retention, time.Now().UTC()); err != nil {
			slog.Warn("history cleanup failed", slog.Any("err", err))
		}
	}
	cleanup()
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	}()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	webRoot := filepath.Join(filepath.Dir(executable), "www")
	bridge, err := ipc.New(localStore, a, webRoot, host.HideWindow)
	if err != nil {
		return err
	}
	bridge.SetOpenDashboard(host.OpenDashboard)
	bridge.SetOpenConversion(host.OpenConversion)
	bridge.SetOpenIslandConversion(host.OpenIslandConversion)
	if releaseBuild {
		bridge.DisableNearby()
	}
	bridge.SetImageWriter(func(ctx context.Context, png []byte) error {
		_, err := clip.WriteImage(ctx, png)
		return err
	})
	bridge.SetTextWriter(func(ctx context.Context, value string) error {
		_, err := clip.WriteText(ctx, value)
		return err
	})
	bridge.SetOpenShelf(host.ShowShelf)
	bridge.SetDockControls(host.BeginDockDrag, host.MoveDockDrag, host.EndDockDrag, host.PlaceDock)
	bridge.SetDashboardControls(host.DashboardAction)
	bridge.SetConversionControls(host.ConversionAction)
	bridge.SetIslandControls(host.IslandAction)
	// dragPayload reads one clip for a native drag; the clipboard is never touched.
	dragPayload := func(id uuid.UUID) (platform.DragPayload, error) {
		snip, err := localStore.GetSnip(ctx, id)
		if err != nil {
			return platform.DragPayload{}, err
		}
		payload := platform.DragPayload{Kind: platform.DragText, Text: snip.Content, FileName: snip.Title}
		switch snip.Type {
		case snipmodel.SnipTypeImage:
			png, err := localStore.GetImageAsset(ctx, id)
			if err != nil {
				return platform.DragPayload{}, err
			}
			payload = platform.DragPayload{Kind: platform.DragImage, PNG: png, FileName: snip.Title}
		case snipmodel.SnipTypeLink:
			payload = platform.DragPayload{Kind: platform.DragLink, Text: snip.Content}
		}
		return payload, nil
	}
	bridge.SetSnipDrag(func(id uuid.UUID, surface string) error {
		payload, err := dragPayload(id)
		if err != nil {
			return err
		}
		payload.InternalID = id.String()
		return host.BeginSnipDrag(payload, surface)
	})
	bridge.SetDragHandle(host.ShowDragHandle, host.HideDragHandle)
	bridge.SetPaste(host.PasteIntoPrevious)
	host.SetDragHandle(func(_ string, id string) (platform.DragPayload, error) {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return platform.DragPayload{}, err
		}
		payload, err := dragPayload(parsed)
		payload.InternalID = id
		return payload, err
	}, func(surface, id string, double bool) {
		host.Emit(surface, "snipwise-handle-click", map[string]any{"id": id, "double": double})
	})
	bridge.SetSettingsControls(host.SetShortcut, host.Shortcut, desktop.ConfigureStartup)
	bridge.SetInlineControl(host.SetInlineOptions)
	bridge.SetInlineStatus(func() any { return host.InlineStatus() })
	bridge.SetMascotControls(host.SetMascot)
	host.SetMascotToggleHandler(func() {
		toggleCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := bridge.ToggleMascot(toggleCtx)
		cancel()
		if err != nil {
			slog.Warn("could not toggle pixel pal", slog.Any("err", err))
			return
		}
		host.Emit("dashboard", "snipwise-settings-changed", nil)
		host.Emit("shelf", "snipwise-settings-changed", nil)
	})
	bridge.SetSoundControl(host.SetSoundEnabled)
	apiURL := controlPlaneURL()
	var accountClient *account.Client
	if apiURL != "" {
		accountClient, err = account.New(apiURL, secrets.Keyring{})
		if err != nil {
			return err
		}
	}
	bridge.SetAccount(accountClient)
	clientID, clientSecret := strings.TrimSpace(os.Getenv("SNIPWISE_GOOGLE_CLIENT_ID")), strings.TrimSpace(os.Getenv("SNIPWISE_GOOGLE_CLIENT_SECRET"))
	if releaseBuild || (clientID == "" && clientSecret == "") {
		clientID, clientSecret = releaseGoogleClientID, releaseGoogleClientSecret
	}
	if (clientID == "" || clientSecret == "") && usesLocalAPI(apiURL) {
		storedID, storedSecret, err := (bootapi.LocalAPI{}).OAuthClient()
		if err != nil {
			slog.Warn("could not read Google test configuration", slog.Any("err", err))
		} else {
			if clientID == "" {
				clientID = strings.TrimSpace(storedID)
			}
			if clientSecret == "" {
				clientSecret = strings.TrimSpace(storedSecret)
			}
		}
	}
	drive := &driveauth.Connector{ClientID: clientID, ClientSecret: clientSecret, Secrets: secrets.Keyring{}, Browser: browser.System{}}
	slog.Info("Google OAuth availability", slog.Bool("clientIDPresent", clientID != ""), slog.Bool("clientSecretPresent", clientSecret != ""))
	bridge.SetDrive(drive)
	var cloudEngine *cloud.Engine
	if accountClient != nil {
		cloudEngine = &cloud.Engine{Local: localStore, Account: accountClient, Drive: drive, OnChanged: host.NotifyLibraryChanged}
		var syncNoticeMu sync.Mutex
		lastSyncFailure := ""
		cloudEngine.OnComplete = func(result cloud.Result, runErr error) {
			syncNoticeMu.Lock()
			if runErr != nil {
				if runErr.Error() == lastSyncFailure {
					syncNoticeMu.Unlock()
					return
				}
				lastSyncFailure = runErr.Error()
			} else {
				lastSyncFailure = ""
			}
			syncNoticeMu.Unlock()
			if runErr != nil {
				host.Say("Sync needs attention", "Open Dashboard for details")
				host.Emit("dashboard", "snipwise-sync", map[string]any{"outcome": "failed"})
				return
			}
			if result.UploadedClips+result.DownloadedClips+result.UploadedFolders+result.DownloadedFolders == 0 {
				return
			}
			body := fmt.Sprintf("%d clips up · %d down", result.UploadedClips, result.DownloadedClips)
			host.Say("Sync complete", body)
			host.Emit("dashboard", "snipwise-sync", map[string]any{"outcome": "completed", "uploadedClips": result.UploadedClips, "downloadedClips": result.DownloadedClips, "uploadedFolders": result.UploadedFolders, "downloadedFolders": result.DownloadedFolders})
		}
		bridge.SetCloud(cloudEngine)
	}
	var updateMu sync.Mutex
	var staged *update.Ready
	bridge.SetUpdateControls(func() string {
		updateMu.Lock()
		defer updateMu.Unlock()
		if staged == nil {
			return ""
		}
		return staged.Version
	}, func() bool {
		updateMu.Lock()
		ready := staged
		updateMu.Unlock()
		if ready == nil || !ready.Verify() {
			return false
		}
		// Let the HTTP response reach the webview before closing its window.
		go host.RequestQuit()
		return true
	})
	if err := bridge.Start(); err != nil {
		return err
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = bridge.Close(shutdown)
	}()
	agentCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	updateDone := make(chan struct{})
	if releaseBuild {
		publicKey, decodeErr := base64.StdEncoding.DecodeString(releaseUpdatePublicKey)
		if decodeErr != nil || len(publicKey) != 32 {
			return errors.New("release update public key is missing or invalid")
		}
		stageDir, pathErr := (paths.Local{}).UpdateDirectory()
		if pathErr != nil {
			return pathErr
		}
		client := update.Client{FeedURL: releaseUpdateFeedURL, PublicKey: publicKey, Current: app.Version, Store: platformupdates.FileStore{Dir: stageDir}}
		go func() {
			defer close(updateDone)
			check := func() {
				ready, err := client.Check(agentCtx)
				if err != nil {
					if !errors.Is(err, context.Canceled) {
						slog.Warn("update check unavailable", slog.Any("err", err))
					}
					return
				}
				if ready == nil {
					return
				}
				updateMu.Lock()
				alreadyStaged := staged != nil && staged.Version == ready.Version
				staged = ready
				updateMu.Unlock()
				if !alreadyStaged {
					host.Emit("dashboard", "snipwise-update", map[string]any{"version": ready.Version})
					host.Emit("island", "snipwise-update", map[string]any{"version": ready.Version})
					host.OpenDashboard()
					const title = "SnipWise update ready"
					body := "Open Dashboard to install version " + ready.Version + " now, or quit from the tray later"
					if !host.Say(title, body) {
						if notifyErr := host.Notify(title, body); notifyErr != nil {
							slog.Warn("could not show update notice", slog.Any("err", notifyErr))
						}
					}
				}
			}
			check()
			ticker := time.NewTicker(30 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-agentCtx.Done():
					return
				case <-ticker.C:
					check()
				}
			}
		}()
	} else {
		close(updateDone)
	}
	if usesLocalAPI(apiURL) {
		// Keep the bundled account API running: start it now and bring it
		// back if it stops, so sign-in never needs the launcher again.
		go func() {
			ensure := func() {
				if err := (bootapi.LocalAPI{}).Ensure(agentCtx); err != nil && !errors.Is(err, context.Canceled) {
					slog.Warn("local account API unavailable", slog.Any("err", err))
				}
			}
			ensure()
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-agentCtx.Done():
					return
				case <-ticker.C:
					ensure()
				}
			}
		}()
	}
	go func() {
		attempt := func() {
			if accountClient == nil || cloudEngine == nil {
				return
			}
			preferences, err := localStore.GetSettings(agentCtx)
			if err != nil || preferences.SyncMode != "automatic" {
				return
			}
			status, err := accountClient.Status(agentCtx)
			if err != nil || !status.SignedIn {
				return
			}
			connected, err := drive.Connected(status.UserID)
			if err != nil || !connected {
				return
			}
			if _, err := cloudEngine.RunAutomatic(agentCtx); err != nil {
				slog.Warn("automatic sync will retry", slog.Any("err", err))
			}
		}
		attempt()
		ticker := time.NewTicker(90 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-agentCtx.Done():
				return
			case <-ticker.C:
				attempt()
			}
		}
	}()
	agentDone := make(chan error, 1)
	go func() { agentDone <- a.Run(agentCtx) }()
	windowErr := host.Run(agentCtx, bridge.URL(), bridge.Token())
	cancel()
	agentErr := <-agentDone
	<-updateDone
	if windowErr != nil && !isExpectedShutdown(windowErr) {
		return windowErr
	}
	if agentErr != nil && !isExpectedShutdown(agentErr) {
		return agentErr
	}
	select {
	case <-host.Quit():
		updateMu.Lock()
		updateOnExit = staged
		updateMu.Unlock()
	default:
	}
	return nil
}

// isExpectedShutdown reports whether err is just the ordinary end of the
// process. errors.Is rather than == : App.Run returns the context error
// directly today, but a wrapped context.Canceled is still a clean shutdown and
// treating it as a crash would show the user an error dialog on every quit.
func isExpectedShutdown(err error) bool {
	return errors.Is(err, context.Canceled) || os.IsTimeout(err)
}
