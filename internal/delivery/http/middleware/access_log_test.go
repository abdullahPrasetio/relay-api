package middleware

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	applogger "github.com/abdullahPrasetio/relay-api/pkg/logger"
)

// accessLogLine sends one request through AccessLog with body capture ON (the
// worst case) and returns what was written to api.log.
func accessLogLine(t *testing.T, method, target, body, responseBody string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, applogger.SetupSinks(applogger.SinkConfig{Dir: dir}))

	app := fiber.New()
	app.Use(AccessLog(AccessLogOptions{BodyMaxBytes: 16384, CaptureBodies: true}))
	app.All("/*", func(c *fiber.Ctx) error {
		c.Type("json")
		return c.SendString(responseBody)
	})

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer SECRET-header")
	_, err := app.Test(req)
	require.NoError(t, err)

	line, err := os.ReadFile(filepath.Join(dir, "api.log"))
	require.NoError(t, err)
	require.NotEmpty(t, line)
	return string(line)
}

func TestAccessLogNeverRecordsCredentials(t *testing.T) {
	tests := []struct {
		name, method, target, body, response string
		want                                 string // proves the request was still logged
	}{
		{
			name: "login", method: "POST", target: "/api/v1/auth/login",
			body:     `{"email":"a@example.com","password":"SECRET-password"}`,
			response: `{"data":{"accessToken":"SECRET-access","refreshToken":"SECRET-refresh"}}`,
			want:     "/api/v1/auth/login",
		},
		{
			name: "routing ignores case", method: "POST", target: "/API/v1/Auth/Register/",
			body: `{"pass":"SECRET-oddly-named"}`, response: `{}`, want: "/API/v1/Auth/Register/",
		},
		{
			name: "refresh", method: "POST", target: "/api/v1/auth/refresh",
			body: `{"refreshToken":"SECRET-refresh"}`, response: `{}`, want: "/api/v1/auth/refresh",
		},
		{
			name: "invite creation", method: "POST", target: "/api/v1/workspaces/ws_1/invites",
			body: `{"role":"viewer"}`, response: `{"data":{"acceptPath":"/invites/SECRET-token/accept"}}`,
			want: "/api/v1/workspaces/ws_1/invites",
		},
		{
			name: "invite token in path", method: "POST", target: "/api/v1/invites/SECRET-token/accept?x=1",
			response: `{}`, want: "/api/v1/invites/[redacted]/accept?x=1",
		},
		{
			name: "query credentials", method: "GET", target: "/api/v1/x?limit=5&api%5Fkey=SECRET-1&access_token=SECRET-2",
			response: `{}`, want: "limit=5",
		},
		{
			name: "mock key with a custom name", method: "GET", target: "/mock/ws_1/orders?customer=SECRET-key",
			response: `{}`, want: "customer=[redacted]",
		},
		{
			name: "credential fields elsewhere", method: "POST", target: "/api/v1/other",
			body:     `{"name":"visible","client_secret" : "SECRET-\"quoted","nested":{"Password":"SECRET-nested"}}`,
			response: `{"apiKey":"SECRET-key"}`, want: "visible",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line := accessLogLine(t, tt.method, tt.target, tt.body, tt.response)
			assert.NotContains(t, line, "SECRET")
			assert.Contains(t, line, tt.want)
		})
	}
}
