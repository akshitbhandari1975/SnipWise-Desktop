package ipc

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

func (s *Server) getInlineStatus(w http.ResponseWriter, _ *http.Request) {
	if s.inlineStatus == nil {
		http.Error(w, "inline status unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(s.inlineStatus()); err != nil {
		return
	}
}

func (s *Server) listInlineShortcuts(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListInlineShortcuts(r.Context())
	if err != nil {
		http.Error(w, "could not load inline shortcuts", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(items); err != nil {
		return
	}
}

func (s *Server) setInlineShortcut(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid clip", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	var input struct {
		Alias   string   `json:"alias"`
		SnipIDs []string `json:"snipIds"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid shortcut", http.StatusBadRequest)
		return
	}
	var ids []uuid.UUID
	if input.SnipIDs != nil {
		ids = make([]uuid.UUID, 0, len(input.SnipIDs))
		for _, raw := range input.SnipIDs {
			item, err := uuid.Parse(raw)
			if err != nil {
				http.Error(w, "invalid clip in shortcut", http.StatusBadRequest)
				return
			}
			ids = append(ids, item)
		}
	}
	if err := s.store.SetInlineShortcutClips(r.Context(), id, input.Alias, ids); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
