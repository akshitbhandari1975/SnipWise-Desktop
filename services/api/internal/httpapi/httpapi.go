// Package httpapi is the control plane's HTTP surface.
//
// Everything reachable from here is a question the server is allowed to ask on
// the user's behalf: who are you, is this device allowed, what is your plan,
// where is your data. Clipboard content must never be accepted, stored, or
// logged by this package. That boundary is the whole point of the design; see
// PROJECT.md §4.2.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Deps are the collaborators the HTTP layer needs. Passing an interface rather
// than a concrete store keeps the handlers testable without a database.
type Deps struct {
	Log      *slog.Logger
	Accounts *Accounts
	// Readiness reports whether dependencies are usable. /readyz answers 503
	// while this is false, which is what an orchestrator waits on; /healthz
	// stays 200 as long as the process is alive.
	Readiness func(ctx context.Context) error
	// Version is the build identity, reported by /version.
	Version string
}

// New builds the router.
func New(deps Deps) http.Handler {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	// middleware.RealIP is deliberately NOT installed. It rewrites
	// r.RemoteAddr to the leftmost X-Forwarded-For value whether or not
	// anything in front of us sets that header (GHSA-3fxj-6jh8-hvhx), so
	// sessions.ip_address would be attacker-controlled and would land in an
	// audit trail as if it were trustworthy. Phase 4 reads the socket peer from
	// r.RemoteAddr, and adds trusted-proxy handling only once the deployment
	// topology is fixed and the proxy's own address is configured explicitly.

	// NOTE: the request logger must never be swapped for one that dumps
	// headers or bodies. Auth tokens and, in a future phase, ciphertext land
	// in both. PROJECT.md §10.1.
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if deps.Readiness != nil {
			if err := deps.Readiness(r.Context()); err != nil {
				deps.Log.Warn("readiness check failed", slog.Any("err", err))
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{
					"status": "unavailable",
					"reason": err.Error(),
				})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	r.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": deps.Version})
	})
	if deps.Accounts != nil {
		deps.Accounts.mount(r)
	}

	// Phase 4 mounts the real surface here:
	//   r.Route("/v1", func(r chi.Router) {
	//       r.Post("/auth/register", ...)
	//       r.Post("/auth/login", ...)
	//       r.Route("/devices", ...)
	//   })
	//
	// Deliberately absent in phase 0. An empty router that answers /healthz is
	// a smaller thing to get wrong than a half-built auth surface.
	return r
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Not `_ =`: these bodies are static string maps that cannot fail to
	// encode, and swallowing the error here would hide a real write failure on
	// every response if that ever stopped being true. The header is already
	// committed at this point, so there is nothing to send instead.
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("failed to encode response", slog.Any("err", err))
	}
}
