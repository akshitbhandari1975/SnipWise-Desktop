package clipboard

import (
	"crypto/sha256"
	"testing"

	sysclip "golang.design/x/clipboard"
)

func TestListenerAndRecoveryDelivery(t *testing.T) {
	a, b := sha256.Sum256([]byte("first")), sha256.Sum256([]byte("second"))
	text := clipboardDelivery{sequence: 42, known: true, format: sysclip.FmtText, hash: a}
	for _, tt := range []struct {
		name     string
		sequence uint32
		known    bool
		format   sysclip.Format
		hash     [32]byte
		want     bool
	}{
		{"recovery then listener", 42, true, sysclip.FmtText, a, true},
		{"delayed event with different content", 42, true, sysclip.FmtText, b, false},
		{"deliberate second Copy", 43, true, sysclip.FmtText, a, false},
		{"unknown sequence", 42, false, sysclip.FmtText, a, false},
		{"image upgrades alt text", 42, true, sysclip.FmtImage, b, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := text.duplicate(tt.sequence, tt.known, tt.format, tt.hash); got != tt.want {
				t.Fatalf("duplicate = %v, want %v", got, tt.want)
			}
		})
	}
	image := clipboardDelivery{sequence: 42, known: true, format: sysclip.FmtImage, hash: b}
	if !image.duplicate(42, true, sysclip.FmtText, a) {
		t.Fatal("alt text must not replace the image from the same change")
	}
	if (clipboardDelivery{}).duplicate(0, true, sysclip.FmtText, a) {
		t.Fatal("uninitialized state cannot suppress the first copy")
	}
}
