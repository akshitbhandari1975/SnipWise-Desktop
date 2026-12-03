package clipboard

import (
	"bytes"
	"errors"
	"image"
	"image/png"

	"golang.org/x/image/draw"
)

// normalizeImage bounds screenshots before saving them. The clipboard adapter
// supplies PNG; re-encoding strips incidental metadata and gives stable bytes.
func normalizeImage(input []byte) ([]byte, int, int, error) {
	config, err := png.DecodeConfig(bytes.NewReader(input))
	if err != nil {
		return nil, 0, 0, err
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 32_000_000 {
		return nil, 0, 0, errors.New("image dimensions exceed capture limit")
	}
	imageData, err := png.Decode(bytes.NewReader(input))
	if err != nil {
		return nil, 0, 0, err
	}
	w, h := config.Width, config.Height
	const maxEdge = 1568
	if w > maxEdge || h > maxEdge {
		scale := float64(maxEdge) / float64(max(w, h))
		w, h = max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
		resized := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(resized, resized.Bounds(), imageData, imageData.Bounds(), draw.Over, nil)
		imageData = resized
	}
	var output bytes.Buffer
	if err := png.Encode(&output, imageData); err != nil {
		return nil, 0, 0, err
	}
	if output.Len() > MaxImageBytes {
		return nil, 0, 0, errors.New("encoded image exceeds capture limit")
	}
	return output.Bytes(), w, h, nil
}
