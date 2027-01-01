package journal

import (
	"net/url"
	"regexp"
	"strings"
)

// sensitiveHeaders are masked (value replaced with "[redacted]") wherever headers
// are logged. Names are compared case-insensitively.
var sensitiveHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"x-api-key":           true,
	"x-auth-token":        true,
}

const redactedMarker = "[redacted]"

// RedactHeaders returns a copy of h with sensitive header values masked.
func RedactHeaders(h map[string]string) map[string]string {
	if len(h) == 0 {
		return h
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		if sensitiveHeaders[strings.ToLower(k)] {
			out[k] = redactedMarker
		} else {
			out[k] = v
		}
	}
	return out
}

// IsSensitiveHeader reports whether a header name should be masked.
func IsSensitiveHeader(name string) bool {
	return sensitiveHeaders[strings.ToLower(name)]
}

var (
	// secretName matches query parameter names that carry credentials.
	secretName = regexp.MustCompile(`(?i)password|passwd|secret|token|api[-_.]?key|authorization|credential|signature|^(key|sig|auth|code)$`)

	// secretJSONField matches a JSON string member whose key names a credential.
	// The closing quote is optional so a value cut by the size cap is masked too.
	secretJSONField = regexp.MustCompile(`(?i)("[^"]*(?:password|passwd|secret|token|api[-_.]?key|authorization)[^"]*"\s*:\s*)"(?:\\.|[^"\\])*"?`)

	// credentialPath matches routes whose whole body is a credential exchange:
	// /auth/* (password, access/refresh tokens) and */invites (invite token).
	credentialPath = regexp.MustCompile(`(?i)/(auth|invites)(/|$)`)

	invitePathToken = regexp.MustCompile(`(?i)(/invites/)[^/]+`)
	mockPath        = regexp.MustCompile(`(?i)^/mock/`)
)

// IsCredentialPath reports whether bodies on this path must never be logged,
// whatever the body-capture setting.
func IsCredentialPath(path string) bool {
	return credentialPath.MatchString(path)
}

// RedactPath masks the invite token, which is a bearer secret in the URL path.
func RedactPath(path string) string {
	return invitePathToken.ReplaceAllString(path, "${1}"+redactedMarker)
}

// RedactQuery masks credential values in a raw query string, keeping parameter
// names and order. Mock callers choose their own key name, so every value under
// /mock/ is masked.
func RedactQuery(path, rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	all := mockPath.MatchString(path)
	params := strings.Split(rawQuery, "&")
	for i, param := range params {
		rawName, _, hasValue := strings.Cut(param, "=")
		if !hasValue {
			continue
		}
		name, err := url.QueryUnescape(rawName)
		if all || err != nil || secretName.MatchString(name) {
			params[i] = rawName + "=" + redactedMarker
		}
	}
	return strings.Join(params, "&")
}

func redactBody(body []byte) string {
	return secretJSONField.ReplaceAllString(string(body), `${1}"`+redactedMarker+`"`)
}

// binaryContentTypes are content types whose bodies are never logged verbatim.
var binaryContentTypes = []string{
	"application/octet-stream",
	"multipart/form-data",
	"image/",
	"video/",
	"audio/",
	"application/pdf",
	"application/zip",
}

// CapBody truncates body to max bytes (appending a marker when truncated), masks
// credential fields in JSON and skips binary content entirely. max <= 0 disables capture and returns "[omitted]".
func CapBody(body []byte, contentType string, max int) string {
	if max <= 0 {
		return "[omitted]"
	}
	ct := strings.ToLower(contentType)
	for _, b := range binaryContentTypes {
		if strings.Contains(ct, b) {
			return "[binary omitted]"
		}
	}
	if len(body) > max {
		return redactBody(body[:max]) + "...[truncated]"
	}
	return redactBody(body)
}
