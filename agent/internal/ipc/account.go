package ipc

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/snipwise/agent/internal/account"
)

func (s *Server) accountStatus(w http.ResponseWriter, r *http.Request) {
	if s.account == nil {
		http.Error(w, "local account API is not configured", http.StatusServiceUnavailable)
		return
	}
	status, err := s.account.Status(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writeLocalJSON(w, status)
}

func (s *Server) accountRecovery(w http.ResponseWriter, r *http.Request) {
	phrase, err := account.NewRecoveryPhrase()
	if err != nil {
		http.Error(w, "recovery phrase unavailable", http.StatusInternalServerError)
		return
	}
	writeLocalJSON(w, map[string]string{"phrase": phrase})
}

type accountCredentials struct {
	Email          string `json:"email"`
	Password       string `json:"password"`
	RecoveryPhrase string `json:"recoveryPhrase"`
}

func readAccountCredentials(w http.ResponseWriter, r *http.Request) (accountCredentials, bool) {
	var value accountCredentials
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&value) != nil {
		http.Error(w, "invalid account request", http.StatusBadRequest)
		return value, false
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		http.Error(w, "invalid account request", http.StatusBadRequest)
		return value, false
	}
	return value, true
}

func (s *Server) accountRegister(w http.ResponseWriter, r *http.Request) {
	if s.account == nil {
		http.Error(w, "local account API is not configured", http.StatusServiceUnavailable)
		return
	}
	value, ok := readAccountCredentials(w, r)
	if !ok {
		return
	}
	status, err := s.account.Register(r.Context(), value.Email, value.Password, value.RecoveryPhrase)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeLocalJSON(w, status)
}
func (s *Server) accountLogin(w http.ResponseWriter, r *http.Request) {
	if s.account == nil {
		http.Error(w, "local account API is not configured", http.StatusServiceUnavailable)
		return
	}
	value, ok := readAccountCredentials(w, r)
	if !ok {
		return
	}
	status, err := s.account.Login(r.Context(), value.Email, value.Password, value.RecoveryPhrase)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	writeLocalJSON(w, status)
}

const googlePendingFor = 10 * time.Minute

// googleSetupMessage explains the one fix when this PC has no Google OAuth
// client: the test launcher stores it, and opening SnipWise.exe directly
// after a reset leaves it unset.
const googleSetupMessage = "Google sign-in is not set up on this PC. Quit SnipWise from the tray, then start it with Start-SnipWise-Test.cmd and enter the Google client details."

func (s *Server) accountGoogle(w http.ResponseWriter, r *http.Request) {
	if s.account == nil || s.drive == nil || !s.drive.Configured() {
		http.Error(w, googleSetupMessage, http.StatusServiceUnavailable)
		return
	}
	var request struct {
		RecoveryPhrase string `json:"recoveryPhrase"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil {
		http.Error(w, "invalid account request", http.StatusBadRequest)
		return
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		http.Error(w, "invalid account request", http.StatusBadRequest)
		return
	}
	// A consent that stopped only for recovery words is reused, so the user
	// visits Google once. Google ID tokens last an hour; we keep ours ten minutes.
	s.googleMu.Lock()
	authorized, consentAt := s.googlePending, s.googlePendingAt
	if authorized != nil && (request.RecoveryPhrase == "" || time.Since(s.googlePendingAt) > googlePendingFor) {
		authorized = nil
	}
	s.googlePending = nil
	s.googleMu.Unlock()
	if authorized == nil {
		fresh, err := s.drive.Authorize(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		authorized, consentAt = &fresh, time.Now()
	}
	status, err := s.account.LoginGoogle(r.Context(), authorized.IDToken, request.RecoveryPhrase)
	if errors.Is(err, account.ErrNewVault) || errors.Is(err, account.ErrPhraseNeeded) {
		s.googleMu.Lock()
		s.googlePending, s.googlePendingAt = authorized, consentAt
		s.googleMu.Unlock()
		step := "create"
		if errors.Is(err, account.ErrPhraseNeeded) {
			step = "enter"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPreconditionRequired)
		if err := json.NewEncoder(w).Encode(map[string]string{"needsRecovery": step, "error": err.Error()}); err != nil {
			slog.Warn("could not write recovery prompt", slog.Any("err", err))
		}
		return
	}
	if err != nil {
		if request.RecoveryPhrase != "" {
			// A mistyped or mismatched phrase can be retried without a new consent.
			s.googleMu.Lock()
			s.googlePending, s.googlePendingAt = authorized, consentAt
			s.googleMu.Unlock()
		}
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	if err := s.drive.SaveToken(status.UserID, authorized.Token); err != nil {
		http.Error(w, "Google Drive credential could not be saved", http.StatusServiceUnavailable)
		return
	}
	writeLocalJSON(w, status)
}
func (s *Server) accountLogout(w http.ResponseWriter, r *http.Request) {
	if s.account == nil {
		http.Error(w, "local account API is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := s.account.Logout(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	// Inline expansion is a global input surface; signing out shuts it off.
	if s.setInline != nil {
		if err := s.setInline(false, ""); err != nil {
			slog.Error("could not disable inline shortcuts on sign-out", slog.Any("err", err))
		}
	}
	if settings, err := s.store.GetSettings(r.Context()); err == nil && settings.InlineEnabled {
		settings.InlineEnabled = false
		if err := s.store.SaveSettings(r.Context(), settings); err != nil {
			slog.Warn("could not save disabled inline state", slog.Any("err", err))
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
func writeLocalJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("could not send local account response", slog.Any("err", err))
	}
}
