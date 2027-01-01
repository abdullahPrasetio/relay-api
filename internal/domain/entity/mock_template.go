package entity

import (
	"errors"
	"regexp"
	"strings"
)

// MaxMockResponseBytes caps a rendered mock response. Placeholders copy request
// data into the body, so a small template and request can otherwise expand
// without bound. It matches the 2 MiB cap on file responses.
const MaxMockResponseBytes = 2 << 20

// ErrMockResponseTooLarge reports a template that renders past
// MaxMockResponseBytes.
var ErrMockResponseTooLarge = errors.New("rendered mock response is too large")

// mockTemplatePattern matches {{request.query.name}}, {{request.header.x-token}},
// {{request.body.items.0.id}}, {{request.method}} and {{request.path}}.
var mockTemplatePattern = regexp.MustCompile(`\{\{\s*request\.([A-Za-z]+)(?:\.([A-Za-z0-9_.\-]+))?\s*\}\}`)

// RenderMockTemplate expands request placeholders in a mock response body.
// Unknown sources and missing values render as an empty string, so a template
// never leaks the literal braces into an API response. Rendering stops with
// ErrMockResponseTooLarge before the output grows past MaxMockResponseBytes.
func RenderMockTemplate(template string, req MockRequest) (string, error) {
	var out strings.Builder
	write := func(part string) error {
		if len(part) > MaxMockResponseBytes-out.Len() {
			return ErrMockResponseTooLarge
		}
		out.WriteString(part)
		return nil
	}

	rest := template
	for {
		match := mockTemplatePattern.FindStringSubmatchIndex(rest)
		if match == nil {
			break
		}
		if err := write(rest[:match[0]]); err != nil {
			return "", err
		}
		key := ""
		if match[4] >= 0 {
			key = rest[match[4]:match[5]]
		}
		if err := write(mockPlaceholderValue(&req, rest[match[2]:match[3]], key)); err != nil {
			return "", err
		}
		rest = rest[match[1]:]
	}
	if err := write(rest); err != nil {
		return "", err
	}
	return out.String(), nil
}

func mockPlaceholderValue(req *MockRequest, source, key string) string {
	switch source {
	case "method":
		return req.Method
	case "path":
		return req.Path
	case MockSourceQuery, MockSourceHeader, MockSourceBody:
		if key == "" {
			return ""
		}
		value, _ := req.Value(source, key)
		return value
	default:
		return ""
	}
}
