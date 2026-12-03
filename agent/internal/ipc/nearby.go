package ipc

import (
	"context"
	"net/http"
	"time"

	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
)

func (s *Server) nearbyStatus(w http.ResponseWriter, r *http.Request) {
	if s.nearby == nil {
		http.Error(w, "nearby sharing unavailable", http.StatusServiceUnavailable)
		return
	}
	writeProto(w, s.nearby.Status())
}
func (s *Server) nearbyPeers(w http.ResponseWriter, r *http.Request) {
	if s.nearby == nil {
		http.Error(w, "nearby sharing unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	peers, err := s.nearby.Discover(ctx)
	if err != nil {
		http.Error(w, "Could not search the local network", http.StatusServiceUnavailable)
		return
	}
	writeProto(w, &wire.PeerList{Peers: peers})
}
func (s *Server) nearbyAction(w http.ResponseWriter, r *http.Request) {
	if s.nearby == nil {
		http.Error(w, "nearby sharing unavailable", http.StatusServiceUnavailable)
		return
	}
	request := &wire.NearbyRequest{}
	if !readProto(w, r, request) {
		return
	}
	var err error
	switch r.PathValue("action") {
	case "receive":
		err = s.nearby.Receive()
	case "send":
		err = s.nearby.Send(r.Context(), request.Address, request.SnipId)
	case "confirm":
		err = s.nearby.Confirm(request.SessionId, request.Accept)
	case "stop":
		err = s.nearby.StopSession(request.SessionId)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeProto(w, s.nearby.Status())
}

// DisableNearby removes the experimental transfer service from release drafts.
func (s *Server) DisableNearby() {
	if s.nearby != nil {
		s.nearby.Stop()
		s.nearby = nil
	}
}
