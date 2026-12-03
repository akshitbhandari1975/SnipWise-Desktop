// Package clipboard applies capture guards before any local persistence.
// It never makes a network request, and it never logs clipboard bytes.
package clipboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/platform"
	"github.com/snipwise/pkg/classify"
	"github.com/snipwise/pkg/snipmodel"
)

const MaxTextBytes = 1 << 20
const MaxImageBytes = 20 << 20
const Debounce = 150 * time.Millisecond

var ErrWatchClosed = errors.New("clipboard: watcher stopped unexpectedly")

type Repository interface {
	LatestContentHash(ctx context.Context) (string, error)
	SaveCaptured(ctx context.Context, snip snipmodel.Snip) error
	SaveCapturedImage(ctx context.Context, snip snipmodel.Snip, png []byte) error
}

type Processor struct {
	source   platform.Clipboard
	repo     Repository
	onSaved  func(snipmodel.SnipType)
	onRepeat func()
	now      func() time.Time
}

// onSaved receives only the committed snip's type, never its content, so
// feedback can say "Image saved" without describing what was copied.
func NewProcessor(source platform.Clipboard, repo Repository, onSaved func(snipmodel.SnipType)) *Processor {
	return &Processor{source: source, repo: repo, onSaved: onSaved, now: time.Now}
}

// SetOnRepeat acknowledges a guard-approved copy already at the front of
// local history. It never runs for sensitive, self-written, or rejected data.
func (p *Processor) SetOnRepeat(fn func()) { p.onRepeat = fn }

type candidate struct {
	content string
	mime    string
	hash    string
	image   []byte
}

// Run watches the session clipboard. Sensitive and self-write events cancel
// any pending burst before inspecting bytes. A successful SQLite insert is the
// only path to onSaved, which keeps notifications from exposing rejected copies.
func (p *Processor) Run(ctx context.Context) error {
	if p.source == nil || p.repo == nil {
		return errors.New("clipboard: source and repository are required")
	}
	lastHash, err := p.repo.LatestContentHash(ctx)
	if err != nil {
		return fmt.Errorf("clipboard: read latest hash: %w", err)
	}
	events := p.source.Watch(ctx)
	var pending *candidate
	var timer *time.Timer
	var timerCh <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		timerCh = nil
	}
	defer stopTimer()
	flush := func(saveCtx context.Context) error {
		if pending == nil {
			return nil
		}
		item := *pending
		pending = nil
		var imagePNG []byte
		if len(item.image) != 0 {
			png, width, height, err := normalizeImage(item.image)
			if err != nil {
				return nil
			} // malformed or oversized images are rejected, not retried
			imagePNG = png
			hash := sha256.Sum256(png)
			item.hash = "sha256:" + hex.EncodeToString(hash[:])
			item.content = fmt.Sprintf("%d × %d image", width, height)
		}
		if item.hash == lastHash {
			if p.onRepeat != nil {
				p.onRepeat()
			}
			return nil
		}
		typ := classify.Detect(item.mime, item.content)
		if len(item.image) != 0 {
			typ = snipmodel.SnipTypeImage
		}
		now := p.now().UTC()
		snip := snipmodel.Snip{ID: uuid.New(), Type: typ, Title: title(typ, item.content), Content: item.content, ContentHash: item.hash, CreatedAt: now, UpdatedAt: now}
		var err error
		if typ == snipmodel.SnipTypeImage {
			snip.Title = "Screenshot"
			snip.BlobRef = item.hash
			err = p.repo.SaveCapturedImage(saveCtx, snip, imagePNG)
		} else {
			err = p.repo.SaveCaptured(saveCtx, snip)
		}
		if err != nil {
			return fmt.Errorf("clipboard: save capture: %w", err)
		}
		lastHash = item.hash
		if p.onSaved != nil {
			p.onSaved(typ)
		}
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			// Preserve a guard-approved copy already in the 150ms window.
			flushCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := flush(flushCtx)
			cancel()
			if err != nil {
				return err
			}
			return ctx.Err()
		case event, ok := <-events:
			if !ok {
				if ctx.Err() != nil {
					flushCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					err := flush(flushCtx)
					cancel()
					if err != nil {
						return err
					}
					return ctx.Err()
				}
				if err := flush(ctx); err != nil {
					return err
				}
				return ErrWatchClosed
			}
			// The order is deliberate. No sensitive bytes reach a hash, a
			// classifier, a log, or a database.
			if event.Sensitive || event.SelfWrite {
				pending = nil
				stopTimer()
				continue
			}
			if strings.HasPrefix(strings.ToLower(event.MIME), "image/") {
				if len(event.Bytes) == 0 || len(event.Bytes) > MaxImageBytes {
					pending = nil
					stopTimer()
					continue
				}
				pending = &candidate{mime: "image/png", image: append([]byte(nil), event.Bytes...)}
				if timer == nil {
					timer = time.NewTimer(Debounce)
				} else {
					stopTimer()
					timer.Reset(Debounce)
				}
				timerCh = timer.C
				continue
			}
			if pending != nil && len(pending.image) != 0 {
				continue
			} // prefer image to its text co-format
			if len(event.Bytes) == 0 || len(event.Bytes) > MaxTextBytes || !utf8.Valid(event.Bytes) || strings.TrimSpace(string(event.Bytes)) == "" {
				pending = nil
				stopTimer()
				continue
			}
			hash := sha256.Sum256(event.Bytes)
			hashString := "sha256:" + hex.EncodeToString(hash[:])
			pending = &candidate{content: string(event.Bytes), mime: event.MIME, hash: hashString}
			if timer == nil {
				timer = time.NewTimer(Debounce)
			} else {
				stopTimer()
				timer.Reset(Debounce)
			}
			timerCh = timer.C
		case <-timerCh:
			timerCh = nil
			if err := flush(ctx); err != nil {
				return err
			}
		}
	}
}

func title(typ snipmodel.SnipType, content string) string {
	text := strings.TrimSpace(content)
	if typ == snipmodel.SnipTypeLink {
		if u, err := url.Parse(text); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	if typ == snipmodel.SnipTypeColor {
		return strings.ToUpper(text)
	}
	if cut := strings.IndexAny(text, "\r\n"); cut >= 0 {
		text = text[:cut]
	}
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return string(runes)
}
