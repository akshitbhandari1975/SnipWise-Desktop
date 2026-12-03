package clipboard

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/pkg/snipmodel"
)

type fakeSource struct{ events chan platform.ClipboardData }

func (s *fakeSource) Watch(context.Context) <-chan platform.ClipboardData { return s.events }
func (*fakeSource) WriteText(context.Context, string) (<-chan struct{}, error) {
	return make(chan struct{}), nil
}
func (*fakeSource) WriteImage(context.Context, []byte) (<-chan struct{}, error) {
	return make(chan struct{}), nil
}

type fakeRepo struct {
	mu       sync.Mutex
	items    []snipmodel.Snip
	lastHash string
	saveErr  error
	image    []byte
}

func (r *fakeRepo) LatestContentHash(context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastHash, nil
}
func (r *fakeRepo) SaveCaptured(ctx context.Context, item snipmodel.Snip) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	r.items = append(r.items, item)
	r.lastHash = item.ContentHash
	return nil
}
func (r *fakeRepo) SaveCapturedImage(ctx context.Context, item snipmodel.Snip, png []byte) error {
	if err := r.SaveCaptured(ctx, item); err != nil {
		return err
	}
	r.mu.Lock()
	r.image = append([]byte(nil), png...)
	r.mu.Unlock()
	return nil
}

func TestImageCaptureCommitsAssetAndOnlyThenNotifies(t *testing.T) {
	var encoded bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	source := &fakeSource{events: make(chan platform.ClipboardData, 3)}
	repo := &fakeRepo{}
	notifications := 0
	source.events <- platform.ClipboardData{MIME: "image/png", Bytes: encoded.Bytes()}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("image co-format")}
	close(source.events)
	err := NewProcessor(source, repo, func(snipmodel.SnipType) { notifications++ }).Run(context.Background())
	if !errors.Is(err, ErrWatchClosed) {
		t.Fatal(err)
	}
	if repo.count() != 1 || repo.items[0].Type != snipmodel.SnipTypeImage || repo.items[0].BlobRef != repo.items[0].ContentHash || notifications != 1 {
		t.Fatalf("image capture: %+v, notifications=%d", repo.items, notifications)
	}
	if _, err := png.Decode(bytes.NewReader(repo.image)); err != nil {
		t.Fatalf("saved asset is not PNG: %v", err)
	}
}

func TestSensitiveImageNeverPersistsOrNotifies(t *testing.T) {
	source := &fakeSource{events: make(chan platform.ClipboardData, 1)}
	repo := &fakeRepo{}
	notifications := 0
	source.events <- platform.ClipboardData{MIME: "image/png", Bytes: []byte("secret"), Sensitive: true}
	close(source.events)
	err := NewProcessor(source, repo, func(snipmodel.SnipType) { notifications++ }).Run(context.Background())
	if !errors.Is(err, ErrWatchClosed) || repo.count() != 0 || notifications != 0 {
		t.Fatalf("guard failed: %v, count=%d, notifications=%d", err, repo.count(), notifications)
	}
}
func (r *fakeRepo) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.items) }

func TestSensitiveAndSelfWriteNeverPersist(t *testing.T) {
	source := &fakeSource{events: make(chan platform.ClipboardData, 8)}
	repo := &fakeRepo{}
	notifications := 0
	p := NewProcessor(source, repo, func(snipmodel.SnipType) { notifications++ })
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("ordinary")}
	source.events <- platform.ClipboardData{Sensitive: true, Bytes: []byte("secret")}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("our copy"), SelfWrite: true}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte(strings.Repeat("x", MaxTextBytes+1))}
	close(source.events)
	if err := p.Run(context.Background()); !errors.Is(err, ErrWatchClosed) {
		t.Fatalf("closed watcher error=%v", err)
	}
	if repo.count() != 0 || notifications != 0 {
		t.Fatalf("guarded events persisted=%d notified=%d", repo.count(), notifications)
	}
}

func TestBurstCoalescesAndDuplicateAcknowledgedWithoutNewRow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &fakeSource{events: make(chan platform.ClipboardData, 8)}
	repo := &fakeRepo{}
	saved := make(chan struct{}, 4)
	repeated := make(chan struct{}, 1)
	p := NewProcessor(source, repo, func(snipmodel.SnipType) { saved <- struct{}{} })
	p.SetOnRepeat(func() { repeated <- struct{}{} })
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("first")}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("first")}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("https://example.com")}
	select {
	case <-saved:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not commit")
	}
	if repo.count() != 1 || repo.items[0].Type != snipmodel.SnipTypeLink || repo.items[0].Title != "example.com" {
		t.Fatalf("burst captured %+v", repo.items)
	}
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("https://example.com")}
	select {
	case <-repeated:
	case <-time.After(2 * time.Second):
		t.Fatal("repeat copy was not acknowledged")
	}
	if repo.count() != 1 {
		t.Fatal("duplicate created another row")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("run stopped with %v", err)
	}
}

func TestSaveFailureDoesNotNotify(t *testing.T) {
	source := &fakeSource{events: make(chan platform.ClipboardData, 1)}
	repo := &fakeRepo{saveErr: errors.New("disk unavailable")}
	notified := false
	p := NewProcessor(source, repo, func(snipmodel.SnipType) { notified = true })
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("draft")}
	close(source.events)
	if err := p.Run(context.Background()); err == nil {
		t.Fatal("save failure was hidden")
	}
	if notified {
		t.Fatal("failed transaction sent notification")
	}
}

func TestShutdownDrainsPendingGuardedCapture(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	source := &fakeSource{events: make(chan platform.ClipboardData)}
	repo := &fakeRepo{}
	done := make(chan error, 1)
	go func() { done <- NewProcessor(source, repo, nil).Run(ctx) }()
	source.events <- platform.ClipboardData{MIME: "text/plain", Bytes: []byte("saved on shutdown")}
	cancel()
	close(source.events)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown error=%v", err)
	}
	if repo.count() != 1 {
		t.Fatalf("pending approved capture lost: %d rows", repo.count())
	}
}
