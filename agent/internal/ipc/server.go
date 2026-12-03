// Package ipc exposes a private loopback bridge between the embedded UI and
// the local read model. It never connects to a Snipwise service.
package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/account"
	"github.com/snipwise/agent/internal/cloud"
	"github.com/snipwise/agent/internal/driveauth"
	"github.com/snipwise/agent/internal/nearby"
	nearbyplatform "github.com/snipwise/agent/internal/platform/nearby"
	"github.com/snipwise/agent/internal/store"
	localv1 "github.com/snipwise/gen/go/snipwise/local/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type Restorer interface {
	RestoreSnip(context.Context, uuid.UUID) error
}

type ImageWriter func(context.Context, []byte) error
type TextWriter func(context.Context, string) error

type Server struct {
	store                *store.Store
	nearby               *nearby.Manager
	account              *account.Client
	drive                *driveauth.Connector
	googleMu             sync.Mutex
	googlePending        *driveauth.Authorization // consent awaiting recovery words
	googlePendingAt      time.Time
	cloud                *cloud.Engine
	restorer             Restorer
	webRoot              string
	hide                 func()
	openDashboard        func()
	openConversion       func(string)
	openIslandConversion func(string)
	imageWriter          ImageWriter
	textWriter           TextWriter
	openShelf            func()
	dockDragStart        func()
	dockDragMove         func()
	dockDragEnd          func()
	dockPlace            func(string)
	beginSnipDrag        func(uuid.UUID, string) error
	showDragHandle       func(surface, id string, x, y, width, height float64) error
	hideDragHandle       func()
	pasteIntoApp         func() error
	dashboardAction      func(string)
	conversionAction     func(string)
	islandAction         func(string)
	setShortcut          func(string) (string, error)
	activeShortcut       func() string
	setStartup           func(bool) error
	setMascot            func(bool, string)
	setSound             func(bool)
	setInline            func(bool, string) error
	inlineStatus         func() any
	updateStatus         func() string
	installUpdate        func() bool
	settingsMu           sync.Mutex
	http                 *http.Server
	listener             net.Listener
	token                string
	baseURL              string
}

func New(localStore *store.Store, restorer Restorer, webRoot string, hide func()) (*Server, error) {
	if localStore == nil || restorer == nil {
		return nil, errors.New("ipc: store and restorer are required")
	}
	if info, err := os.Stat(filepath.Join(webRoot, "index.html")); err != nil || info.IsDir() {
		return nil, fmt.Errorf("ipc: UI bundle missing at %s", webRoot)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return &Server{nearby: nearby.New(nearbyplatform.LAN{}, localStore), store: localStore, restorer: restorer, webRoot: webRoot, hide: hide, token: hex.EncodeToString(secret)}, nil
}

func (s *Server) Start() error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("ipc: listen: %w", err)
	}
	s.listener = listener
	s.baseURL = "http://" + listener.Addr().String()
	s.http = &http.Server{Handler: s.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := s.http.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("local bridge stopped", slog.Any("err", err))
		}
	}()
	return nil
}

func (s *Server) URL() string                                  { return s.baseURL }
func (s *Server) Token() string                                { return s.token }
func (s *Server) SetOpenDashboard(fn func())                   { s.openDashboard = fn }
func (s *Server) SetOpenIslandConversion(fn func(string))      { s.openIslandConversion = fn }
func (s *Server) SetOpenConversion(fn func(string))            { s.openConversion = fn }
func (s *Server) SetImageWriter(fn ImageWriter)                { s.imageWriter = fn }
func (s *Server) SetTextWriter(fn TextWriter)                  { s.textWriter = fn }
func (s *Server) SetOpenShelf(fn func())                       { s.openShelf = fn }
func (s *Server) SetSnipDrag(fn func(uuid.UUID, string) error) { s.beginSnipDrag = fn }

// SetPaste connects paste-on-pick: focus the previous app and send Ctrl+V.
func (s *Server) SetPaste(fn func() error) { s.pasteIntoApp = fn }

// SetDragHandle connects the native image drag handle (see the desktop host).
func (s *Server) SetDragHandle(show func(surface, id string, x, y, width, height float64) error, hide func()) {
	s.showDragHandle, s.hideDragHandle = show, hide
}
func (s *Server) SetDockControls(start, move, end func(), place func(string)) {
	s.dockDragStart, s.dockDragMove, s.dockDragEnd, s.dockPlace = start, move, end, place
}
func (s *Server) SetDashboardControls(action func(string))  { s.dashboardAction = action }
func (s *Server) SetIslandControls(action func(string))     { s.islandAction = action }
func (s *Server) SetConversionControls(action func(string)) { s.conversionAction = action }
func (s *Server) SetSettingsControls(shortcut func(string) (string, error), active func() string, startup func(bool) error) {
	s.setShortcut, s.activeShortcut, s.setStartup = shortcut, active, startup
}
func (s *Server) SetMascotControls(set func(bool, string))      { s.setMascot = set }
func (s *Server) SetSoundControl(set func(bool))                { s.setSound = set }
func (s *Server) SetInlineControl(set func(bool, string) error) { s.setInline = set }
func (s *Server) SetInlineStatus(get func() any)                { s.inlineStatus = get }
func (s *Server) SetUpdateControls(status func() string, install func() bool) {
	s.updateStatus, s.installUpdate = status, install
}
func (s *Server) SetAccount(client *account.Client)       { s.account = client }
func (s *Server) SetDrive(connector *driveauth.Connector) { s.drive = connector }
func (s *Server) SetCloud(engine *cloud.Engine)           { s.cloud = engine }
func (s *Server) Close(ctx context.Context) error {
	if s.nearby != nil {
		s.nearby.Stop()
	}
	if s.http == nil {
		return nil
	}
	return s.http.Shutdown(ctx)
}

func (s *Server) getUpdate(w http.ResponseWriter, _ *http.Request) {
	version := ""
	if s.updateStatus != nil {
		version = s.updateStatus()
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(struct {
		Available bool   `json:"available"`
		Version   string `json:"version"`
	}{Available: version != "", Version: version}); err != nil {
		slog.Warn("could not write update status", slog.Any("err", err))
	}
}

func (s *Server) requestUpdateInstall(w http.ResponseWriter, _ *http.Request) {
	if s.installUpdate == nil || !s.installUpdate() {
		http.Error(w, "No verified update is ready", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/nearby", s.auth(s.nearbyStatus))
	mux.HandleFunc("GET /v1/nearby/peers", s.auth(s.nearbyPeers))
	mux.HandleFunc("POST /v1/nearby/{action}", s.auth(s.nearbyAction))
	mux.HandleFunc("GET /v1/library", s.auth(s.library))
	mux.HandleFunc("GET /v1/settings", s.auth(s.getSettings))
	mux.HandleFunc("GET /v1/inline-shortcuts", s.auth(s.listInlineShortcuts))
	mux.HandleFunc("GET /v1/inline/status", s.auth(s.getInlineStatus))
	mux.HandleFunc("GET /v1/update", s.auth(s.getUpdate))
	mux.HandleFunc("POST /v1/update/install", s.auth(s.requestUpdateInstall))
	mux.HandleFunc("GET /v1/account", s.auth(s.accountStatus))
	mux.HandleFunc("POST /v1/account/recovery", s.auth(s.accountRecovery))
	mux.HandleFunc("POST /v1/account/register", s.auth(s.accountRegister))
	mux.HandleFunc("POST /v1/account/login", s.auth(s.accountLogin))
	mux.HandleFunc("POST /v1/account/google", s.auth(s.accountGoogle))
	mux.HandleFunc("POST /v1/account/logout", s.auth(s.accountLogout))
	mux.HandleFunc("GET /v1/drive", s.auth(s.driveStatus))
	mux.HandleFunc("POST /v1/drive/connect", s.auth(s.driveConnect))
	mux.HandleFunc("POST /v1/sync/run", s.auth(s.runSync))
	mux.HandleFunc("GET /v1/sync/status", s.auth(s.syncStatus))
	mux.HandleFunc("GET /v1/sync/history", s.auth(s.syncHistory))
	mux.HandleFunc("GET /v1/sync/history/pending", s.auth(s.syncHistoryPending))
	mux.HandleFunc("GET /v1/sync/history/{id}/items", s.auth(s.syncHistoryItems))
	mux.HandleFunc("POST /v1/settings", s.auth(s.saveSettings))
	mux.HandleFunc("POST /v1/snips/{id}/inline-shortcut", s.auth(s.setInlineShortcut))
	mux.HandleFunc("POST /v1/cleanup", s.auth(s.cleanupHistory))
	mux.HandleFunc("GET /v1/snips/{id}/asset", s.auth(s.imageAsset))
	mux.HandleFunc("POST /v1/snips/{id}/drag", s.auth(s.snipDrag))
	mux.HandleFunc("POST /v1/drag-handle", s.auth(s.dragHandle))
	mux.HandleFunc("POST /v1/snips/{id}/paste", s.auth(s.pasteSnip))
	mux.HandleFunc("POST /v1/drag-handle/hide", s.auth(s.dragHandleHide))
	mux.HandleFunc("POST /v1/folders", s.auth(s.createFolder))
	mux.HandleFunc("POST /v1/folders/{id}/rename", s.auth(s.renameFolder))
	mux.HandleFunc("POST /v1/snips/{id}/{action}", s.auth(s.changeSnip))
	mux.HandleFunc("POST /v1/hide", s.auth(func(w http.ResponseWriter, r *http.Request) {
		if s.hide != nil {
			s.hide()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/open-dashboard", s.auth(func(w http.ResponseWriter, r *http.Request) {
		if s.openDashboard != nil {
			s.openDashboard()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/open-conversion/{id}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			http.Error(w, "invalid clip id", http.StatusBadRequest)
			return
		}
		if _, err := s.store.GetSnip(r.Context(), id); err != nil {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("surface") == "island" && s.openIslandConversion != nil {
			s.openIslandConversion(id.String())
		} else if s.openConversion != nil {
			s.openConversion(id.String())
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/clipboard/image", s.auth(s.copyImage))
	mux.HandleFunc("POST /v1/clipboard/text", s.auth(s.copyText))
	mux.HandleFunc("POST /v1/open-shelf", s.auth(func(w http.ResponseWriter, r *http.Request) {
		if s.openShelf != nil {
			s.openShelf()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/dock/{action}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "drag-start":
			if s.dockDragStart != nil {
				s.dockDragStart()
			}
		case "drag-move":
			if s.dockDragMove != nil {
				s.dockDragMove()
			}
		case "drag-end":
			if s.dockDragEnd != nil {
				s.dockDragEnd()
			}
		case "top", "bottom":
			if s.dockPlace != nil {
				s.dockPlace(r.PathValue("action"))
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/island/{action}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "ready", "open", "close", "preview", "compact", "motion-off", "motion-on":
			if s.islandAction != nil {
				s.islandAction(r.PathValue("action"))
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/dashboard/{action}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "drag", "minimize", "maximize", "close":
			if s.dashboardAction != nil {
				s.dashboardAction(r.PathValue("action"))
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /v1/conversion/{action}", s.auth(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "drag", "minimize", "close":
			if s.conversionAction != nil {
				s.conversionAction(r.PathValue("action"))
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	assets := http.FileServer(http.Dir(s.webRoot))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		assets.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
}

// copyText provides reliable converter text copy from the native WebView.
func (s *Server) copyText(w http.ResponseWriter, r *http.Request) {
	if s.textWriter == nil {
		http.Error(w, "text clipboard unavailable", http.StatusServiceUnavailable)
		return
	}
	defer r.Body.Close()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || len(data) == 0 || !utf8.Valid(data) {
		http.Error(w, "invalid text", http.StatusBadRequest)
		return
	}
	if err := s.textWriter(r.Context(), string(data)); err != nil {
		http.Error(w, "could not copy text", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// copyImage allows an offline converter result to use the native clipboard.
// The authenticated loopback bridge accepts only a bounded, valid PNG.
func (s *Server) copyImage(w http.ResponseWriter, r *http.Request) {
	if s.imageWriter == nil {
		http.Error(w, "image clipboard unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Header.Get("Content-Type") != "image/png" {
		http.Error(w, "PNG required", http.StatusUnsupportedMediaType)
		return
	}
	defer r.Body.Close()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20<<20))
	if err != nil || len(data) == 0 {
		http.Error(w, "invalid image", http.StatusBadRequest)
		return
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 10000 || config.Height > 10000 {
		http.Error(w, "invalid PNG", http.StatusBadRequest)
		return
	}
	if err := s.imageWriter(r.Context(), data); err != nil {
		slog.Warn("local image clipboard write failed", slog.Any("err", err))
		http.Error(w, "could not copy image", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			if referer, err := url.Parse(r.Referer()); err == nil && referer != nil {
				origin = referer.Scheme + "://" + referer.Host
			}
		}
		if origin != s.baseURL || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

var marshal = protojson.MarshalOptions{EmitDefaultValues: true}

func writeProto(w http.ResponseWriter, message proto.Message) {
	data, err := marshal.Marshal(message)
	if err != nil {
		http.Error(w, "encoding error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(data); err != nil {
		return
	}
}

func readProto(w http.ResponseWriter, r *http.Request, message proto.Message) bool {
	defer r.Body.Close()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || protojson.Unmarshal(data, message) != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	snips, err := s.store.ListSnips(ctx, store.SnipQuery{Limit: 200})
	if err != nil {
		http.Error(w, "could not load clips", 500)
		return
	}
	folders, err := s.store.ListFolders(ctx)
	if err != nil {
		http.Error(w, "could not load folders", 500)
		return
	}
	result := &localv1.LibrarySnapshot{Snips: make([]*localv1.LocalSnip, 0, len(snips)), Folders: make([]*localv1.LocalFolder, 0, len(folders))}
	for _, f := range folders {
		entry := &localv1.LocalFolder{Id: f.ID.String(), Name: f.Name}
		if f.ParentID != nil {
			entry.ParentId = f.ParentID.String()
		}
		result.Folders = append(result.Folders, entry)
	}
	for _, snip := range snips {
		labels, err := s.store.ListLabels(ctx, snip.ID)
		if err != nil {
			http.Error(w, "could not load labels", 500)
			return
		}
		item := &localv1.LocalSnip{Id: snip.ID.String(), Type: snip.Type.String(), Title: snip.Title, Content: snip.Content, Pinned: snip.Pinned, Favorite: snip.Favorite, CreatedAtMs: snip.CreatedAt.UnixMilli(), Labels: labels}
		if snip.FolderID != nil {
			item.FolderId = snip.FolderID.String()
		}
		result.Snips = append(result.Snips, item)
	}
	writeProto(w, result)
}

func (s *Server) imageAsset(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid clip id", http.StatusBadRequest)
		return
	}
	png, err := s.store.GetImageAsset(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "could not load image", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := w.Write(png); err != nil {
		return
	}
}

// snipDrag hands one snip to the native drag source. The payload is read only
// from the local store; the response returns as soon as the request is queued
// because the OLE loop is modal on the window thread.
func (s *Server) snipDrag(w http.ResponseWriter, r *http.Request) {
	if s.beginSnipDrag == nil {
		http.Error(w, "drag source unavailable", http.StatusServiceUnavailable)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid clip id", http.StatusBadRequest)
		return
	}
	surface := r.URL.Query().Get("surface")
	if surface != "shelf" && surface != "dashboard" && surface != "island" {
		http.Error(w, "invalid drag surface", http.StatusBadRequest)
		return
	}
	if err := s.beginSnipDrag(id, surface); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		slog.Warn("snip drag request failed", slog.Any("err", err))
		http.Error(w, "could not start drag", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	input := new(localv1.CreateFolderRequest)
	if !readProto(w, r, input) {
		return
	}
	var parentID *uuid.UUID
	if input.ParentId != "" {
		id, err := uuid.Parse(input.ParentId)
		if err != nil {
			http.Error(w, "invalid parent folder", http.StatusBadRequest)
			return
		}
		parentID = &id
	}
	folder, err := s.store.CreateFolder(r.Context(), input.Name, parentID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	entry := &localv1.LocalFolder{Id: folder.ID.String(), Name: folder.Name}
	if folder.ParentID != nil {
		entry.ParentId = folder.ParentID.String()
	}
	writeProto(w, entry)
}

func (s *Server) renameFolder(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid folder id", http.StatusBadRequest)
		return
	}
	// Reuse the existing protobuf name field; parent changes are not accepted
	// by this action, and folder identifiers stay stable for nested clips.
	input := new(localv1.CreateFolderRequest)
	if !readProto(w, r, input) {
		return
	}
	if input.ParentId != "" {
		http.Error(w, "rename cannot change the parent folder", http.StatusBadRequest)
		return
	}
	if err := s.store.RenameFolder(r.Context(), id, input.Name); err != nil {
		if errors.Is(err, store.ErrFolderNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) changeSnip(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid clip id", 400)
		return
	}
	ctx := r.Context()
	switch r.PathValue("action") {
	case "restore":
		err = s.restorer.RestoreSnip(ctx, id)
	case "trash":
		err = s.store.TrashSnip(ctx, id)
	case "pin", "favorite":
		input := new(localv1.UpdateFlagRequest)
		if !readProto(w, r, input) {
			return
		}
		if r.PathValue("action") == "pin" {
			err = s.store.SetPinned(ctx, id, input.Value)
		} else {
			err = s.store.SetFavorite(ctx, id, input.Value)
		}
	case "move":
		input := new(localv1.MoveSnipRequest)
		if !readProto(w, r, input) {
			return
		}
		var folderID *uuid.UUID
		if input.FolderId != "" {
			parsed, parseErr := uuid.Parse(input.FolderId)
			if parseErr != nil {
				http.Error(w, "invalid folder id", 400)
				return
			}
			folderID = &parsed
		}
		err = s.store.MoveSnip(ctx, id, folderID)
	case "rename":
		input := new(localv1.RenameSnipRequest)
		if !readProto(w, r, input) {
			return
		}
		err = s.store.RenameSnip(ctx, id, input.Title)
	case "add-label", "remove-label":
		input := new(localv1.LabelRequest)
		if !readProto(w, r, input) {
			return
		}
		if r.PathValue("action") == "add-label" {
			err = s.store.AddLabel(ctx, id, input.Label)
		} else {
			err = s.store.RemoveLabel(ctx, id, input.Label)
		}
	default:
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "clip not found", 404)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
