package entity

import "strings"

// NormalizeMockPath shapes a user-supplied mock path into the canonical form
// used for storage and matching: leading slash, no trailing slash (except the
// root), no duplicated slashes, no query string or fragment.
func NormalizeMockPath(raw string) string {
	path := strings.TrimSpace(raw)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	segments := strings.Split(path, "/")
	kept := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment != "" {
			kept = append(kept, segment)
		}
	}
	if len(kept) == 0 {
		return "/"
	}
	return "/" + strings.Join(kept, "/")
}

// MatchesPath reports whether a request path hits this mock's path pattern.
// exact is true only for a literal match; a `{name}` segment matches any
// single non-empty segment and scores lower, so callers can prefer the literal
// route when a workspace defines both.
func (m MockEndpoint) MatchesPath(requestPath string) (matched bool, exact bool) {
	pattern := NormalizeMockPath(m.Path)
	target := NormalizeMockPath(requestPath)
	if pattern == target {
		return true, true
	}
	patternSegments := splitMockPath(pattern)
	targetSegments := splitMockPath(target)
	if len(patternSegments) != len(targetSegments) {
		return false, false
	}
	for i, segment := range patternSegments {
		if isMockParam(segment) {
			if targetSegments[i] == "" {
				return false, false
			}
			continue
		}
		if segment != targetSegments[i] {
			return false, false
		}
	}
	return true, false
}

func splitMockPath(path string) []string {
	if path == "/" {
		return nil
	}
	return strings.Split(strings.Trim(path, "/"), "/")
}

func isMockParam(segment string) bool {
	if len(segment) < 3 || segment[0] != '{' || segment[len(segment)-1] != '}' {
		return false
	}
	name := segment[1 : len(segment)-1]
	return strings.TrimSpace(name) != ""
}
