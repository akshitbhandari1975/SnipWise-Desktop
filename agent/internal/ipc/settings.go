package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/snipwise/agent/internal/store"
)

type settingsResponse struct {
	store.Settings
	ActiveShortcut string `json:"activeShortcut"`
}

// ToggleMascot persists the tray menu's visibility change, so a hidden pal can
// always be restored without opening Settings.
func (s *Server) ToggleMascot(ctx context.Context) (store.Settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return store.Settings{}, err
	}
	settings.MascotEnabled = !settings.MascotEnabled
	if err := s.store.SaveSettings(ctx, settings); err != nil {
		return store.Settings{}, err
	}
	if s.setMascot != nil {
		s.setMascot(settings.MascotEnabled, settings.MascotCorner)
	}
	return settings, nil
}

func (s *Server) writeSettings(w http.ResponseWriter, settings store.Settings) {
	active := "Tray only"
	if s.activeShortcut != nil {
		active = s.activeShortcut()
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(settingsResponse{Settings: settings, ActiveShortcut: active}); err != nil {
		return
	}
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		http.Error(w, "could not read settings", http.StatusInternalServerError)
		return
	}
	s.writeSettings(w, settings)
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	next := store.DefaultSettings()
	if err := decoder.Decode(&next); err != nil {
		http.Error(w, "invalid settings", http.StatusBadRequest)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid settings", http.StatusBadRequest)
		return
	}
	if err := next.Validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	previous, err := s.store.GetSettings(r.Context())
	if err != nil {
		http.Error(w, "could not read settings", http.StatusInternalServerError)
		return
	}
	shortcutChanged := next.Shortcut != previous.Shortcut
	startupChanged := next.StartAtLogin != previous.StartAtLogin
	inlineChanged := next.InlineEnabled != previous.InlineEnabled || next.InlineExcludedApps != previous.InlineExcludedApps
	if shortcutChanged && s.setShortcut != nil {
		if _, err := s.setShortcut(next.Shortcut); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	}
	if startupChanged && s.setStartup != nil {
		if err := s.setStartup(next.StartAtLogin); err != nil {
			if shortcutChanged && s.setShortcut != nil {
				if _, revertErr := s.setShortcut(previous.Shortcut); revertErr != nil {
					slog.Error("could not restore previous hotkey", slog.Any("err", revertErr))
				}
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if inlineChanged && s.setInline != nil {
		if err := s.setInline(next.InlineEnabled, next.InlineExcludedApps); err != nil {
			if shortcutChanged && s.setShortcut != nil {
				if _, revertErr := s.setShortcut(previous.Shortcut); revertErr != nil {
					slog.Error("could not restore previous hotkey", slog.Any("err", revertErr))
				}
			}
			if startupChanged && s.setStartup != nil {
				if revertErr := s.setStartup(previous.StartAtLogin); revertErr != nil {
					slog.Error("could not restore start-at-login setting", slog.Any("err", revertErr))
				}
			}
			http.Error(w, "inline shortcuts unavailable: "+err.Error(), http.StatusConflict)
			return
		}
	}
	if err := s.store.SaveSettings(r.Context(), next); err != nil {
		if inlineChanged && s.setInline != nil {
			if revertErr := s.setInline(previous.InlineEnabled, previous.InlineExcludedApps); revertErr != nil {
				slog.Error("could not restore inline shortcut state", slog.Any("err", revertErr))
			}
		}
		if startupChanged && s.setStartup != nil {
			if revertErr := s.setStartup(previous.StartAtLogin); revertErr != nil {
				slog.Error("could not restore start-at-login setting", slog.Any("err", revertErr))
			}
		}
		if shortcutChanged && s.setShortcut != nil {
			if _, revertErr := s.setShortcut(previous.Shortcut); revertErr != nil {
				slog.Error("could not restore previous hotkey", slog.Any("err", revertErr))
			}
		}
		http.Error(w, "could not save settings", http.StatusInternalServerError)
		return
	}
	if s.setMascot != nil && (next.MascotEnabled != previous.MascotEnabled || next.MascotCorner != previous.MascotCorner) {
		s.setMascot(next.MascotEnabled, next.MascotCorner)
	}
	if s.setSound != nil && next.SoundEnabled != previous.SoundEnabled {
		s.setSound(next.SoundEnabled)
	}
	s.writeSettings(w, next)
}

func (s *Server) cleanupHistory(w http.ResponseWriter, r *http.Request) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		http.Error(w, "could not read settings", http.StatusInternalServerError)
		return
	}
	removed, err := s.store.CleanupHistory(r.Context(), settings.Retention, time.Now().UTC())
	if err != nil {
		http.Error(w, "could not clean history", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(struct {
		Removed int64 `json:"removed"`
	}{removed}); err != nil {
		return
	}
}
