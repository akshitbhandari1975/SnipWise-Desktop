package nearby

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/png"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/store"
	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
	"github.com/snipwise/pkg/classify"
	"github.com/snipwise/pkg/snipmodel"
)

func exportSnip(ctx context.Context, local *store.Store, id string) (*wire.Transfer, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, errors.New("choose a saved clip")
	}
	snip, err := local.GetSnip(ctx, parsed)
	if err != nil {
		return nil, err
	}
	if snip.Deleted {
		return nil, errors.New("clip was deleted")
	}
	payload := &wire.Transfer{Kind: "clip", SnipType: snip.Type.String(), Title: snip.Title, Content: snip.Content}
	if snip.Type == snipmodel.SnipTypeImage {
		payload.Image, err = local.GetImageAsset(ctx, parsed)
		if err != nil {
			return nil, err
		}
		payload.Content = ""
	}
	payload.Size = uint32(len(payload.Content) + len(payload.Image))
	if err = validate(payload); err != nil {
		return nil, err
	}
	return payload, nil
}
func validate(p *wire.Transfer) error {
	if p.Kind != "clip" || int(p.Size) != len(p.Content)+len(p.Image) || p.Size == 0 || p.Size > MaxPayload || len(p.Title) > 1024 || !utf8.ValidString(p.Title) {
		return errProtocol
	}
	if p.SnipType == "image" {
		if len(p.Content) != 0 {
			return errProtocol
		}
		config, err := png.DecodeConfig(bytes.NewReader(p.Image))
		if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || config.Width*config.Height > 4000000 {
			return errProtocol
		}
		return nil
	}
	if len(p.Image) != 0 || !utf8.ValidString(p.Content) || strings.TrimSpace(p.Content) == "" {
		return errProtocol
	}
	switch p.SnipType {
	case "text", "code":
		return nil
	case "link":
		if classify.Detect("text/plain", p.Content) == snipmodel.SnipTypeLink {
			return nil
		}
	case "color":
		if classify.Detect("text/plain", p.Content) == snipmodel.SnipTypeColor {
			return nil
		}
	}
	return errProtocol
}
func importSnip(ctx context.Context, local *store.Store, p *wire.Transfer) error {
	if err := validate(p); err != nil {
		return err
	}
	now := time.Now().UTC()
	snip := snipmodel.Snip{ID: uuid.New(), Title: p.Title, Content: p.Content, CreatedAt: now, UpdatedAt: now}
	for _, typ := range snipmodel.AllSnipTypes() {
		if typ.String() == p.SnipType {
			snip.Type = typ
		}
	}
	if strings.TrimSpace(snip.Title) == "" {
		snip.Title = "Received clip"
	}
	content := []byte(p.Content)
	if snip.Type == snipmodel.SnipTypeImage {
		img, err := png.Decode(bytes.NewReader(p.Image))
		if err != nil {
			return errProtocol
		}
		var clean bytes.Buffer
		if err = png.Encode(&clean, img); err != nil {
			return err
		}
		content = clean.Bytes()
		snip.Content = "Received image"
	}
	hash := sha256.Sum256(content)
	snip.ContentHash = "sha256:" + hex.EncodeToString(hash[:])
	if snip.Type == snipmodel.SnipTypeImage {
		snip.BlobRef = snip.ContentHash
		return local.SaveCapturedImage(ctx, snip, content)
	}
	return local.SaveCaptured(ctx, snip)
}
