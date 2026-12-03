package classify

import (
	"testing"

	"github.com/snipwise/pkg/snipmodel"
)

func TestDetectClipboardFormats(t *testing.T) {
	tests := []struct {
		mime, content string
		want          snipmodel.SnipType
	}{
		{"text/plain;charset=utf-8", "A thought worth keeping", snipmodel.SnipTypeText},
		{"text/plain", "https://example.com/path", snipmodel.SnipTypeLink},
		{"text/uri-list", "https://example.com/path", snipmodel.SnipTypeLink},
		{"text/plain", "#B69CFF", snipmodel.SnipTypeColor},
		{"text/plain", "rgb(12, 24, 36)", snipmodel.SnipTypeColor},
		{"application/json", `{"ready":true}`, snipmodel.SnipTypeCode},
		{"text/html", "<p>Hello</p>", snipmodel.SnipTypeCode},
		{"text/plain", "const value = 2;\nconsole.log(value)", snipmodel.SnipTypeCode},
		{"image/png", "", snipmodel.SnipTypeImage},
		{"image/svg+xml", "<svg></svg>", snipmodel.SnipTypeImage},
		{"text/plain", "https://example.com and more", snipmodel.SnipTypeText},
	}
	for _, test := range tests {
		if got := Detect(test.mime, test.content); got != test.want {
			t.Errorf("Detect(%q, %q) = %s, want %s", test.mime, test.content, got, test.want)
		}
	}
}
