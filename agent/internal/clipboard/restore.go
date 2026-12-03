package clipboard

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/agent/internal/store"
	"github.com/snipwise/pkg/snipmodel"
)

var ErrUnsupportedRestore = errors.New("clipboard: snip has no text to restore")

// RestoreRepository is the small read surface needed to put a saved snip back
// on the session clipboard. The native adapter marks this write as SelfWrite,
// so the capture loop will not create a second row for it.
type RestoreRepository interface {
	GetSnip(context.Context, uuid.UUID) (snipmodel.Snip, error)
	GetImageAsset(context.Context, uuid.UUID) ([]byte, error)
}

type Restorer struct {
	clipboard platform.Clipboard
	repo      RestoreRepository
}

func NewRestorer(clipboard platform.Clipboard, repo RestoreRepository) *Restorer {
	return &Restorer{clipboard: clipboard, repo: repo}
}

// Restore copies a visible text-based snip back to the user's clipboard. Image
// restoration waits for the binary asset path; a placeholder would destroy the
// user's current clipboard content without supplying the requested image.
func (r *Restorer) Restore(ctx context.Context, id uuid.UUID) error {
	if r == nil || r.clipboard == nil || r.repo == nil {
		return errors.New("clipboard: restorer is not configured")
	}
	if id == uuid.Nil {
		return store.ErrNotFound
	}
	snip, err := r.repo.GetSnip(ctx, id)
	if err != nil {
		return fmt.Errorf("clipboard: load snip: %w", err)
	}
	if !snip.Visible() {
		return store.ErrNotFound
	}
	if snip.Type == snipmodel.SnipTypeImage {
		png, err := r.repo.GetImageAsset(ctx, id)
		if err != nil {
			return fmt.Errorf("clipboard: load image: %w", err)
		}
		if len(png) == 0 {
			return ErrUnsupportedRestore
		}
		if _, err := r.clipboard.WriteImage(ctx, png); err != nil {
			return fmt.Errorf("clipboard: restore image: %w", err)
		}
		return nil
	}
	if snip.Content == "" {
		return ErrUnsupportedRestore
	}
	if _, err := r.clipboard.WriteText(ctx, snip.Content); err != nil {
		return fmt.Errorf("clipboard: restore text: %w", err)
	}
	return nil
}
