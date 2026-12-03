// Package classify maps clipboard MIME data to Snipwise's shared five-type model.
// It has no platform or storage dependency, so every future importer can use
// the same classification rules as the desktop capture path.
package classify

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/snipwise/pkg/snipmodel"
)

var hexColor = regexp.MustCompile(`(?i)^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$`)

// Detect uses a real MIME hint first, then narrow text heuristics. A clipboard
// item may advertise several formats; the platform adapter chooses the best
// representation before calling this function.
func Detect(mime, content string) snipmodel.SnipType {
	mime = strings.ToLower(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]))
	content = strings.TrimSpace(content)
	if strings.HasPrefix(mime, "image/") {
		return snipmodel.SnipTypeImage
	}
	if mime == "application/json" || mime == "application/javascript" || mime == "text/javascript" || mime == "text/html" {
		return snipmodel.SnipTypeCode
	}
	if hexColor.MatchString(content) || looksLikeCSSColor(content) {
		return snipmodel.SnipTypeColor
	}
	if isWebURL(content) {
		return snipmodel.SnipTypeLink
	}
	if mime == "text/uri-list" {
		return snipmodel.SnipTypeText
	}
	if looksLikeCode(content) {
		return snipmodel.SnipTypeCode
	}
	return snipmodel.SnipTypeText
}

func isWebURL(value string) bool {
	if strings.ContainsAny(value, "\r\n\t ") {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

func looksLikeCSSColor(value string) bool {
	lower := strings.ToLower(value)
	return (strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(") || strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(")) && strings.HasSuffix(lower, ")") && len(value) <= 64
}

func looksLikeCode(value string) bool {
	if strings.HasPrefix(value, "```") || strings.HasPrefix(value, "#!/") {
		return true
	}
	if !strings.Contains(value, "\n") {
		return false
	}
	lower := strings.ToLower(value)
	return strings.Contains(lower, "function ") || strings.Contains(lower, "const ") || strings.Contains(lower, "let ") || strings.Contains(lower, "import ") || strings.Contains(lower, "package ") || strings.Contains(lower, "def ") || strings.Contains(lower, "class ") || strings.Contains(lower, "</")
}
