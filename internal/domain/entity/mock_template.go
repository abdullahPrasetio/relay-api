package entity

import "regexp"

// mockTemplatePattern matches {{request.query.name}}, {{request.header.x-token}},
// {{request.body.items.0.id}}, {{request.method}} and {{request.path}}.
var mockTemplatePattern = regexp.MustCompile(`\{\{\s*request\.([A-Za-z]+)(?:\.([A-Za-z0-9_.\-]+))?\s*\}\}`)

// RenderMockTemplate expands request placeholders in a mock response body.
// Unknown sources and missing values render as an empty string, so a template
// never leaks the literal braces into an API response.
func RenderMockTemplate(template string, req MockRequest) string {
	if !mockTemplatePattern.MatchString(template) {
		return template
	}
	return mockTemplatePattern.ReplaceAllStringFunc(template, func(token string) string {
		groups := mockTemplatePattern.FindStringSubmatch(token)
		switch groups[1] {
		case "method":
			return req.Method
		case "path":
			return req.Path
		case MockSourceQuery, MockSourceHeader, MockSourceBody:
			if groups[2] == "" {
				return ""
			}
			value, _ := req.Value(groups[1], groups[2])
			return value
		default:
			return ""
		}
	})
}
