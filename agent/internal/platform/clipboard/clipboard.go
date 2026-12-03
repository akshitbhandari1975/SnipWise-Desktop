// Package clipboard adapts the session clipboard to the platform boundary.
// The library uses WM_CLIPBOARDUPDATE on Windows and a one-second watcher on
// macOS. Text and PNG image data are observed in the same native session.
package clipboard

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"github.com/snipwise/agent/internal/platform"
	sysclip "golang.design/x/clipboard"
)

type Adapter struct {
	mu        sync.Mutex
	ownHash   [32]byte
	ownActive bool
	ownSeq    uint32
	ownGen    uint64
}

func New() (*Adapter, error) {
	if err := sysclip.Init(); err != nil {
		return nil, err
	}
	return &Adapter{}, nil
}

func (a *Adapter) Watch(ctx context.Context) <-chan platform.ClipboardData {
	out := make(chan platform.ClipboardData)
	go func() {
		defer close(out)
		events := sysclip.Watch(ctx, sysclip.FmtText, sysclip.FmtImage)
		sequence, hasSequence := clipboardSequence()
		var delivered clipboardDelivery
		// A listener can receive WM_CLIPBOARDUPDATE while another process still
		// owns the clipboard. The library drops that failed read; retry the same
		// sequence until it is readable. This also recovers a missed listener event.
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		emit := func(data sysclip.Data, sequence uint32, sequenceKnown bool) bool {
			// Sensitive is checked before touching or hashing Bytes. Keep the
			// flag on the event so the capture pipeline has its own guard too.
			sensitive, err := sysclip.Sensitive(ctx)
			if data.Sensitive || sensitive || (hasSequence && err != nil) {
				select {
				case out <- platform.ClipboardData{Sensitive: true}:
				case <-ctx.Done():
				}
				return ctx.Err() == nil
			}
			hash := sha256.Sum256(data.Bytes)
			if delivered.duplicate(sequence, sequenceKnown, data.Format, hash) {
				return true
			}
			a.mu.Lock()
			currentSeq, _ := clipboardSequence()
			self := a.ownActive && a.ownHash == hash && (a.ownSeq == 0 || currentSeq == 0 || a.ownSeq == currentSeq)
			if self {
				a.ownActive = false
			}
			a.mu.Unlock()
			event := platform.ClipboardData{MIME: data.Format.MIME(), Bytes: append([]byte(nil), data.Bytes...), SelfWrite: self}
			select {
			case out <- event:
				delivered = clipboardDelivery{sequence: sequence, known: sequenceKnown, format: data.Format, hash: hash}
			case <-ctx.Done():
				return false
			}
			return true
		}
		for {
			select {
			case <-ctx.Done():
				return
			case data, ok := <-events:
				if !ok {
					events = nil
					if !hasSequence {
						return
					}
					continue
				}
				current, currentOK := clipboardSequence()

				if !emit(data, current, currentOK) {
					return
				}
				if currentOK {
					sequence = current
				}
			case <-ticker.C:
				if !hasSequence {
					continue
				}
				current, ok := clipboardSequence()
				if !ok || current == sequence {
					continue
				}
				sensitive, err := sysclip.Sensitive(ctx)
				if err != nil {
					continue
				} // Never inspect bytes on an uncertain guard.
				if sensitive {
					sequence = current
					if !emit(sysclip.Data{Sensitive: true}, current, true) {
						return
					}
					continue
				}
				// Prefer the image format when apps also publish alt text.
				image, imageErr := sysclip.Read(ctx, sysclip.FmtImage)
				if imageErr == nil {
					sequence = current
					if !emit(sysclip.Data{Format: sysclip.FmtImage, Bytes: image}, current, true) {
						return
					}
					continue
				}
				text, textErr := sysclip.Read(ctx, sysclip.FmtText)
				if textErr == nil {
					sequence = current
					if !emit(sysclip.Data{Format: sysclip.FmtText, Bytes: text}, current, true) {
						return
					}
					continue
				}
				if errors.Is(imageErr, sysclip.ErrNoData) && errors.Is(textErr, sysclip.ErrNoData) {
					sequence = current // Unsupported clipboard formats are not retried forever.
				}
			}
		}
	}()
	return out
}

func (a *Adapter) WriteText(ctx context.Context, text string) (<-chan struct{}, error) {
	return a.write(ctx, sysclip.FmtText, []byte(text))
}

func (a *Adapter) WriteImage(ctx context.Context, png []byte) (<-chan struct{}, error) {
	return a.write(ctx, sysclip.FmtImage, png)
}

func (a *Adapter) write(ctx context.Context, format sysclip.Format, bytes []byte) (<-chan struct{}, error) {
	hash := sha256.Sum256(bytes)
	a.mu.Lock()
	a.ownHash, a.ownActive = hash, true
	a.ownSeq = 0
	a.ownGen++
	generation := a.ownGen
	a.mu.Unlock()
	changed, err := sysclip.Write(ctx, format, bytes)
	if err != nil {
		a.mu.Lock()
		if a.ownGen == generation {
			a.ownActive = false
		}
		a.mu.Unlock()
		return nil, err
	}
	if sequence, ok := clipboardSequence(); ok {
		a.mu.Lock()
		if a.ownGen == generation && a.ownActive {
			a.ownSeq = sequence
		}
		a.mu.Unlock()
	}
	go func() {
		// The request context may finish immediately after the HTTP response;
		// it must not clear the self-write guard before WM_CLIPBOARDUPDATE arrives.
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-changed:
		case <-timer.C:
		}
		a.mu.Lock()
		if a.ownGen == generation {
			a.ownActive = false
		}
		a.mu.Unlock()
	}()
	return changed, nil
}

var _ platform.Clipboard = (*Adapter)(nil)

// Listener delivery and contention recovery can observe the same OS change.
// Compare content as well as sequence: library events are queued without their
// original sequence, so a different queued text must never be mistaken for a
// repeat. Sensitive events always bypass this helper and cancel pending capture.
type clipboardDelivery struct {
	sequence uint32
	known    bool
	format   sysclip.Format
	hash     [32]byte
}

func (d clipboardDelivery) duplicate(sequence uint32, known bool, format sysclip.Format, hash [32]byte) bool {
	if !known || !d.known || sequence != d.sequence {
		return false
	}
	if d.format == sysclip.FmtImage && format == sysclip.FmtText {
		return true
	}
	return format == d.format && hash == d.hash
}
