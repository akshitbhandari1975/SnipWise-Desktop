package ipc

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/snipwise/agent/internal/store"
)

// pasteSnip puts a clip on the clipboard through the normal restore path and,
// when paste-on-pick is on and an app was in front when the dock opened,
// pastes it there. The reply says whether a paste happened, so the page can
// fall back to a "copied" message.
func (s *Server) pasteSnip(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid clip id", http.StatusBadRequest)
		return
	}
	if err := s.restorer.RestoreSnip(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not copy clip", http.StatusInternalServerError)
		return
	}
	pasted := false
	settings, err := s.store.GetSettings(r.Context())
	if err == nil && settings.PasteOnPick && s.pasteIntoApp != nil {
		if pasteErr := s.pasteIntoApp(); pasteErr == nil {
			pasted = true
		} else {
			slog.Info("paste on pick skipped", slog.Any("reason", pasteErr))
		}
	}
	writeLocalJSON(w, map[string]bool{"pasted": pasted})
}
