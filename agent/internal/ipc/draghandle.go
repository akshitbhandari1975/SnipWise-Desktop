package ipc

import (
	"encoding/json"
	"math"
	"net/http"

	"github.com/google/uuid"
)

// dragHandle places the native drag handle over a card preview. The
// page sends only a clip id and a rectangle in its own CSS pixels.
func (s *Server) dragHandle(w http.ResponseWriter, r *http.Request) {
	if s.showDragHandle == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512)
	var body struct {
		Surface string  `json:"surface"`
		ID      string  `json:"id"`
		X       float64 `json:"x"`
		Y       float64 `json:"y"`
		Width   float64 `json:"width"`
		Height  float64 `json:"height"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid drag handle", http.StatusBadRequest)
		return
	}
	if body.Surface != "shelf" && body.Surface != "dashboard" && body.Surface != "island" {
		http.Error(w, "invalid drag surface", http.StatusBadRequest)
		return
	}
	if _, err := uuid.Parse(body.ID); err != nil {
		http.Error(w, "invalid clip id", http.StatusBadRequest)
		return
	}
	for _, v := range []float64{body.X, body.Y, body.Width, body.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < -10000 || v > 10000 {
			http.Error(w, "invalid drag handle", http.StatusBadRequest)
			return
		}
	}
	if err := s.showDragHandle(body.Surface, body.ID, body.X, body.Y, body.Width, body.Height); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dragHandleHide(w http.ResponseWriter, _ *http.Request) {
	if s.hideDragHandle != nil {
		s.hideDragHandle()
	}
	w.WriteHeader(http.StatusNoContent)
}
