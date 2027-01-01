package entity

import (
	"encoding/json"
	"net/url"
	"strings"
)

// RequestTarget is what a mock inherits from a saved request entity.
type RequestTarget struct {
	Method string
	Path   string
}

// requestPathKeys are the payload fields a saved request may use for its URL.
// The payload itself is client-owned, so the parser accepts the common names
// and lets an explicit override win.
var requestPathKeys = []string{"url", "path", "uri", "endpoint"}

// ParseRequestTarget reads the method and mock path out of a synced request
// payload. ok is false when the payload has no usable URL/path, so callers can
// ask for an explicit path instead of inventing one.
func ParseRequestTarget(payload []byte) (target RequestTarget, ok bool) {
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		return RequestTarget{}, false
	}

	target.Method = "GET"
	if raw, ok := fields["method"].(string); ok && strings.TrimSpace(raw) != "" {
		target.Method = strings.ToUpper(strings.TrimSpace(raw))
	}

	raw := ""
	for _, key := range requestPathKeys {
		if value, found := fields[key].(string); found && strings.TrimSpace(value) != "" {
			raw = value
			break
		}
	}
	if raw == "" {
		return target, false
	}
	target.Path = MockPathFromURL(raw)
	return target, true
}

// MockPathFromURL turns a saved request URL into a mock path: only the path
// survives (no scheme/host/query/fragment), and `{{var}}` templating becomes a
// `{var}` path segment so one mock covers every value.
func MockPathFromURL(raw string) string {
	value := strings.TrimSpace(raw)
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if parsed, err := url.Parse(value); err == nil {
			value = parsed.Path
			if value == "" {
				value = "/"
			}
		}
	}
	if i := strings.IndexAny(value, "?#"); i >= 0 {
		value = value[:i]
	}
	value = strings.ReplaceAll(value, "{{", "{")
	value = strings.ReplaceAll(value, "}}", "}")
	return NormalizeMockPath(value)
}
