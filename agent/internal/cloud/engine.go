// Package cloud joins the offline read model to encrypted user-owned storage.
// No clipboard byte is sent to the SnipWise control-plane API.
package cloud

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/account"
	"github.com/snipwise/agent/internal/driveauth"
	"github.com/snipwise/agent/internal/store"
	syncproto "github.com/snipwise/agent/internal/sync"
	"github.com/snipwise/pkg/op"
)

type Result struct {
	Prepared          int                 `json:"prepared"`
	Uploaded          int                 `json:"uploaded"`
	Downloaded        int                 `json:"downloaded"`
	UploadedClips     int                 `json:"uploadedClips"`
	DownloadedClips   int                 `json:"downloadedClips"`
	UploadedFolders   int                 `json:"uploadedFolders"`
	DownloadedFolders int                 `json:"downloadedFolders"`
	Items             []store.SyncRunItem `json:"-"`
	seen              map[string]int
}

func (r *Result) record(direction string, ops []op.Op) {
	if r.seen == nil {
		r.seen = make(map[string]int)
	}
	for _, item := range ops {
		kind := "clip"
		if item.Kind == op.KindFolderCreate || item.Kind == op.KindFolderRename || item.Kind == op.KindFolderTrash {
			kind = "folder"
		}
		title := "Updated clip"
		if kind == "folder" {
			title = "Updated folder"
		}
		if item.Kind == op.KindTrash || item.Kind == op.KindFolderTrash {
			title = "Deleted " + kind
		} else if item.Fields.Title != nil {
			title = *item.Fields.Title
		}
		key := direction + "/" + kind + "/" + item.Entity.String()
		if index, ok := r.seen[key]; ok {
			if item.Fields.Title != nil || item.Kind == op.KindTrash || item.Kind == op.KindFolderTrash {
				r.Items[index].Title = title
			}
			continue
		}
		r.seen[key] = len(r.Items)
		r.Items = append(r.Items, store.SyncRunItem{Direction: direction, EntityKind: kind, EntityID: item.Entity.String(), Title: title})
		switch {
		case direction == "uploaded" && kind == "clip":
			r.UploadedClips++
		case direction == "uploaded":
			r.UploadedFolders++
		case kind == "clip":
			r.DownloadedClips++
		default:
			r.DownloadedFolders++
		}
	}
}

type Engine struct {
	Local      *store.Store
	Account    Identity
	Drive      *driveauth.Connector
	OnChanged  func()
	OnComplete func(Result, error)
	mu         sync.Mutex
	running    atomic.Bool
}

// Scope selects what one run uploads: the whole library (zero value), one
// folder, or one clip. Downloads from other devices always run in full.
type Scope = store.SyncScope

// Running reports whether a sync is in progress, for the UI's status.
func (e *Engine) Running() bool { return e.running.Load() }

type Identity interface {
	Status(context.Context) (account.Status, error)
	VaultMaterial(context.Context) (uuid.UUID, uuid.UUID, ed25519.PrivateKey, [32]byte, error)
	Devices(context.Context) (map[uuid.UUID]ed25519.PublicKey, error)
}

// Run syncs with the signed-in user's Google Drive and records the outcome.
func (e *Engine) Run(ctx context.Context, scope Scope) (Result, error) {
	return e.runAndRecord(ctx, scope, true)
}

// RunAutomatic keeps quiet when a scheduled check finds no changes.
func (e *Engine) RunAutomatic(ctx context.Context) (Result, error) {
	return e.runAndRecord(ctx, Scope{}, false)
}

func (e *Engine) runAndRecord(ctx context.Context, scope Scope, manual bool) (Result, error) {
	result, err := e.run(ctx, scope)
	changed := result.Uploaded+result.Downloaded > 0
	if e.Local != nil {
		var recordErr error
		if manual || changed || err != nil {
			detail := store.SyncRunDetail{Scope: scope, Prepared: result.Prepared, UploadedOps: result.Uploaded, DownloadedOps: result.Downloaded,
				UploadedClips: result.UploadedClips, DownloadedClips: result.DownloadedClips, UploadedFolders: result.UploadedFolders, DownloadedFolders: result.DownloadedFolders, Items: result.Items}
			recordErr = e.Local.RecordSyncRunDetail(context.WithoutCancel(ctx), time.Now(), detail, err)
		} else {
			// Keep the last successful check current without filling history with
			// idle checks every 90 seconds.
			recordErr = e.Local.RecordSyncRun(context.WithoutCancel(ctx), time.Now(), nil)
		}
		if recordErr != nil && err == nil {
			err = recordErr
		}
	}
	if e.OnComplete != nil && (manual || changed || err != nil) {
		e.OnComplete(result, err)
	}
	return result, err
}

func (e *Engine) run(ctx context.Context, scope Scope) (Result, error) {
	if e.Drive == nil {
		return Result{}, errors.New("google Drive is not configured")
	}
	status, err := e.Account.Status(ctx)
	if err != nil {
		return Result{}, err
	}
	if !status.SignedIn {
		return Result{}, errors.New("sign in to SnipWise first")
	}
	files, err := e.Drive.Files(ctx, status.UserID)
	if err != nil {
		return Result{}, fmt.Errorf("connect Google Drive first: %w", err)
	}
	return e.RunWithStorage(ctx, scope, syncproto.NewDriveStore(files, nil))
}

// RunWithStorage is the same production path exercised by the local-folder
// harness. It keeps protocol tests independent of Google OAuth availability.
func (e *Engine) RunWithStorage(ctx context.Context, scope Scope, storage syncproto.ObjectStore) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running.Store(true)
	defer e.running.Store(false)
	var result Result
	if e.Local == nil || e.Account == nil || storage == nil {
		return result, errors.New("cloud: engine is incomplete")
	}
	userID, deviceID, private, key, err := e.Account.VaultMaterial(ctx)
	if err != nil {
		return result, err
	}
	if err := e.Local.BindSyncVault(ctx, userID); err != nil {
		return result, err
	}
	trusted, err := e.Account.Devices(ctx)
	if err != nil {
		return result, err
	}
	if _, ok := trusted[deviceID]; !ok {
		return result, errors.New("this device is no longer authorized for sync")
	}
	vault := syncproto.Vault{ID: userID, Key: key, DeviceID: deviceID, PrivateKey: private, TrustedKeys: trusted, Store: storage}
	result.Prepared, err = e.Local.PrepareSyncOps(ctx, deviceID, private, scope)
	if err != nil {
		return result, err
	}
	// A clip run also publishes anything earlier runs left queued: those
	// ops were already chosen for upload by the user.
	pending, err := e.Local.PendingSyncOps(ctx, scope.Folder)
	if err != nil {
		return result, err
	}
	ownCursor, err := e.Local.SyncCursor(ctx, deviceID)
	if err != nil {
		return result, err
	}
	// The persisted cursor makes head rollback visible even for our own device.
	ownOps, remoteOwnCursor, err := vault.PullDevice(ctx, deviceID, ownCursor)
	if err != nil {
		return result, err
	}
	if len(ownOps) > 0 {
		if err := e.Local.ApplyPulled(ctx, deviceID, ownOps, remoteOwnCursor, nil); err != nil {
			return result, err
		}
	}
	for _, item := range pending {
		if item.BlobRef == "" {
			continue
		}
		data, err := e.Local.GetImageAsset(ctx, item.Entity)
		if err != nil {
			return result, err
		}
		ref, err := vault.PutBlob(ctx, data)
		if err != nil {
			return result, err
		}
		if ref != item.BlobRef {
			return result, errors.New("local image hash differs from signed blob reference")
		}
	}
	for offset := 0; offset < len(pending); {
		// Segment JSON base64-encodes each op. A conservative 4 MiB raw
		// budget keeps the final encrypted object under the 8 MiB cap.
		end, rawSize := offset, 0
		for end < len(pending) {
			nextSize := len(pending[end].CanonicalBytes())
			if nextSize > 4<<20 {
				return result, errors.New("a clip is too large for one sync segment")
			}
			if end > offset && rawSize+nextSize > 4<<20 {
				break
			}
			rawSize += nextSize
			end++
		}
		batch := pending[offset:end]
		cursor, err := vault.Publish(ctx, batch)
		if err != nil {
			return result, err
		}
		if err := e.Local.MarkPublished(ctx, deviceID, batch, cursor); err != nil {
			return result, err
		}
		result.Uploaded += len(batch)
		result.record("uploaded", batch)
		offset = end
	}
	for remoteID := range trusted {
		if remoteID == deviceID {
			continue
		}
		cursor, err := e.Local.SyncCursor(ctx, remoteID)
		if err != nil {
			return result, err
		}
		incoming, next, err := vault.PullDevice(ctx, remoteID, cursor)
		if err != nil {
			return result, err
		}
		if next.Seq == cursor.Seq {
			continue
		}
		assets := make(map[string][]byte)
		for _, item := range incoming {
			if item.BlobRef == "" {
				continue
			}
			if _, ok := assets[item.BlobRef]; ok {
				continue
			}
			have, err := e.Local.HasImageAsset(ctx, item.BlobRef)
			if err != nil {
				return result, err
			}
			if have {
				continue
			}
			assets[item.BlobRef], err = vault.GetBlob(ctx, item.BlobRef)
			if err != nil {
				return result, err
			}
		}
		if err := e.Local.ApplyPulled(ctx, remoteID, incoming, next, assets); err != nil {
			return result, err
		}
		result.Downloaded += len(incoming)
		result.record("downloaded", incoming)
	}
	if result.Downloaded > 0 && e.OnChanged != nil {
		e.OnChanged()
	}
	return result, nil
}
