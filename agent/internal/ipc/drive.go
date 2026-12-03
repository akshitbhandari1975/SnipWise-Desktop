package ipc

import "net/http"

func (s *Server) driveStatus(w http.ResponseWriter, r *http.Request) {
	if s.drive == nil {
		writeLocalJSON(w, map[string]bool{"configured": false, "connected": false})
		return
	}
	result := map[string]bool{"configured": s.drive.Configured(), "connected": false}
	if s.account != nil {
		account, err := s.account.Status(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if account.SignedIn {
			result["connected"], err = s.drive.Connected(account.UserID)
			if err != nil {
				http.Error(w, "credential store unavailable", http.StatusServiceUnavailable)
				return
			}
		}
	}
	writeLocalJSON(w, result)
}

func (s *Server) driveConnect(w http.ResponseWriter, r *http.Request) {
	if s.drive == nil || s.account == nil || !s.drive.Configured() {
		http.Error(w, googleSetupMessage, http.StatusServiceUnavailable)
		return
	}
	status, err := s.account.Status(r.Context())
	if err != nil || !status.SignedIn {
		http.Error(w, "sign in to SnipWise first", http.StatusUnauthorized)
		return
	}
	authorized, err := s.drive.Authorize(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	userID, err := s.account.LinkGoogle(r.Context(), authorized.IDToken)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err := s.drive.SaveToken(userID, authorized.Token); err != nil {
		http.Error(w, "Google Drive credential could not be saved", http.StatusServiceUnavailable)
		return
	}
	writeLocalJSON(w, map[string]bool{"connected": true})
}
