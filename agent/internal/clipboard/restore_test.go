package clipboard

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/agent/internal/store"
	"github.com/snipwise/pkg/snipmodel"
)

type restoreRepo struct {
	snip  snipmodel.Snip
	err   error
	image []byte
}

func (r restoreRepo) GetSnip(context.Context, uuid.UUID) (snipmodel.Snip, error) {
	return r.snip, r.err
}
func (r restoreRepo) GetImageAsset(context.Context, uuid.UUID) ([]byte, error) { return r.image, r.err }

type restoreClipboard struct {
	written string
	writes  int
	err     error
}

func (c *restoreClipboard) Watch(context.Context) <-chan platform.ClipboardData {
	return nil
}

func (c *restoreClipboard) WriteText(_ context.Context, text string) (<-chan struct{}, error) {
	c.writes++
	c.written = text
	return make(chan struct{}), c.err
}
func (c *restoreClipboard) WriteImage(_ context.Context, _ []byte) (<-chan struct{}, error) {
	c.writes++
	return make(chan struct{}), c.err
}

func TestRestoreCopiesStoredText(t *testing.T) {
	id := uuid.New()
	clip := &restoreClipboard{}
	r := NewRestorer(clip, restoreRepo{snip: snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeCode, Content: "print(1)"}})
	if err := r.Restore(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if clip.writes != 1 || clip.written != "print(1)" {
		t.Fatalf("clipboard writes=%d content=%q", clip.writes, clip.written)
	}
}

func TestRestoreRejectsDeletedAndImage(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name string
		snip snipmodel.Snip
		want error
	}{
		{"deleted", snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeText, Content: "deleted", Deleted: true}, store.ErrNotFound},
		{"image", snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeImage, Content: "placeholder"}, ErrUnsupportedRestore},
		{"empty", snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeText}, ErrUnsupportedRestore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clip := &restoreClipboard{}
			err := NewRestorer(clip, restoreRepo{snip: tc.snip}).Restore(context.Background(), id)
			if !errors.Is(err, tc.want) || clip.writes != 0 {
				t.Fatalf("error=%v writes=%d", err, clip.writes)
			}
		})
	}
}

func TestRestorePropagatesReadAndWriteFailures(t *testing.T) {
	id := uuid.New()
	readFailure := errors.New("read failed")
	writeFailure := errors.New("write failed")
	clip := &restoreClipboard{}
	if err := NewRestorer(clip, restoreRepo{err: readFailure}).Restore(context.Background(), id); !errors.Is(err, readFailure) || clip.writes != 0 {
		t.Fatalf("read error=%v writes=%d", err, clip.writes)
	}
	clip.err = writeFailure
	if err := NewRestorer(clip, restoreRepo{snip: snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeLink, Content: "https://example.com"}}).Restore(context.Background(), id); !errors.Is(err, writeFailure) {
		t.Fatalf("write error=%v", err)
	}
}
