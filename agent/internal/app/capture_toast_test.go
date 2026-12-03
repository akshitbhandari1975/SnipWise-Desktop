package app

import (
	"context"
	"testing"

	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/pkg/snipmodel"
)

type notification struct {
	title string
	body  string
}

type recordingTray struct {
	notifications []notification
}

func (*recordingTray) Show(context.Context) error        { return nil }
func (*recordingTray) Hide() error                       { return nil }
func (*recordingTray) SetTitle(string) error             { return nil }
func (*recordingTray) SetMenu([]platform.MenuItem) error { return nil }
func (*recordingTray) Quit() <-chan struct{}             { return make(chan struct{}) }
func (*recordingTray) OnMenuItem(string, func()) error   { return nil }
func (t *recordingTray) Notify(title, body string) error {
	t.notifications = append(t.notifications, notification{title, body})
	return nil
}

func TestCopyFeedbackHasOneDestination(t *testing.T) {
	for _, window := range []platform.WindowKind{platform.WindowPopup, platform.WindowMain, platform.WindowIsland} {
		for _, palVisible := range []bool{false, true} {
			tray := &speakingTray{present: palVisible}
			a := New(Config{}, nil, tray, nil)
			a.SetWindowVisible(window, true)
			a.OnSnipStored(snipmodel.SnipTypeText)
			a.OnRecognizedCopy()
			if palVisible {
				if len(tray.said) != 2 || len(tray.notifications) != 0 {
					t.Fatalf("visible Pal should be the only destination: %#v", tray)
				}
			} else if len(tray.notifications) != 2 || len(tray.said) != 0 {
				t.Fatalf("hidden Pal should use only fallback notices: %#v", tray)
			}
		}
	}
}

func TestCopyToastPreferenceAndUnavailableTray(t *testing.T) {
	tray := &recordingTray{}
	a := New(Config{}, nil, tray, nil)
	a.SetCopyToastsEnabled(false)
	a.OnSnipStored(snipmodel.SnipTypeText)
	if got := len(tray.notifications); got != 0 {
		t.Fatalf("disabled copy toasts should not notify: got %d", got)
	}

	// Headless tests and unsupported systems still accept a stored snip.
	New(Config{}, nil, nil, nil).OnSnipStored(snipmodel.SnipTypeText)
}

type speakingTray struct {
	recordingTray
	said    []notification
	present bool
}

func (t *speakingTray) Say(title, body string) bool {
	if !t.present {
		return false
	}
	t.said = append(t.said, notification{title, body})
	return true
}

func TestCompanionSpeaksEvenWhileWindowsAreOpen(t *testing.T) {
	tray := &speakingTray{present: true}
	a := New(Config{}, nil, tray, nil)
	a.SetWindowVisible(platform.WindowMain, true)

	a.OnSnipStored(snipmodel.SnipTypeImage)
	if len(tray.said) != 1 || tray.said[0].title != "Image saved" {
		t.Fatalf("pal should speak while the Dashboard is open, got %#v", tray.said)
	}
	if len(tray.notifications) != 0 {
		t.Fatalf("the toast must not double up with the pal, got %#v", tray.notifications)
	}

	tray.present = false
	a.OnSnipStored(snipmodel.SnipTypeText)
	if len(tray.notifications) != 1 || len(tray.said) != 1 {
		t.Fatal("hiding Pal must immediately route to a single fallback notice")
	}
	if tray.notifications[0].title != "Text saved" || tray.notifications[0].body != "Kept privately on this device" {
		t.Fatal("fallback notice must never include copied content")
	}
}
