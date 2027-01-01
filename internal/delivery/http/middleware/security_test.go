package middleware

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

var testAuth = &auth.Config{Secret: strings.Repeat("k", 32), Issuer: "relay-test", Audience: "relay-api"}

// do sends a request; app.Test connections come from 0.0.0.0.
func do(t *testing.T, app *fiber.App, bearer string, forwardedFor ...string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for _, v := range forwardedFor {
		req.Header.Add("X-Forwarded-For", v)
	}
	res, err := app.Test(req)
	require.NoError(t, err)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(body)
}

func status(t *testing.T, app *fiber.App, bearer string) int {
	t.Helper()
	code, _ := do(t, app, bearer)
	return code
}

func TestRateLimiterCountsUsersSeparatelyOnOneIP(t *testing.T) {
	app := fiber.New()
	app.Use(RateLimiter(2, testAuth))
	app.Get("/", func(c *fiber.Ctx) error { return c.SendStatus(200) })

	ada, err := auth.Sign("ada", nil, testAuth)
	require.NoError(t, err)
	ada2, err := auth.Sign("ada", nil, testAuth)
	require.NoError(t, err)
	bob, err := auth.Sign("bob", nil, testAuth)
	require.NoError(t, err)

	assert.Equal(t, 200, status(t, app, ada))
	assert.Equal(t, 200, status(t, app, ada2))
	assert.Equal(t, 429, status(t, app, ada), "a new token must not reset the user's quota")
	assert.Equal(t, 200, status(t, app, bob), "another user on the same IP keeps their own quota")

	// Forged subjects share the anonymous IP quota.
	forgedCfg := *testAuth
	forgedCfg.Secret = strings.Repeat("x", 32)
	for i, want := range []int{200, 200, 429} {
		forged, err := auth.Sign(string(rune('a'+i)), nil, &forgedCfg)
		require.NoError(t, err)
		assert.Equal(t, want, status(t, app, forged))
	}
	assert.Equal(t, 429, status(t, app, ""))
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name, proxies string
		forwardedFor  []string
		want          string
	}{
		{"header ignored without trusted proxies", "", []string{"1.1.1.1"}, "0.0.0.0"},
		{"header ignored from an untrusted peer", "10.0.0.1", []string{"1.1.1.1"}, "0.0.0.0"},
		{"client behind a trusted proxy", "0.0.0.0", []string{"203.0.113.7"}, "203.0.113.7"},
		{"forged left-most entry", "0.0.0.0", []string{"1.1.1.1, 203.0.113.7"}, "203.0.113.7"},
		{"forged separate header line", "0.0.0.0", []string{"1.1.1.1", "203.0.113.7"}, "203.0.113.7"},
		{"chain of trusted proxies", "0.0.0.0, 10.0.0.0/8", []string{"1.1.1.1, 203.0.113.7, 10.2.3.4"}, "203.0.113.7"},
		{"ipv6 client", "0.0.0.0", []string{"2001:db8::1"}, "2001:db8::1"},
		{"garbage falls back to the proxy", "0.0.0.0", []string{"1.1.1.1, unknown"}, "0.0.0.0"},
		{"missing header", "0.0.0.0", nil, "0.0.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proxies, err := ParseTrustedProxies(tt.proxies)
			require.NoError(t, err)
			app := fiber.New(WithTrustedProxies(fiber.Config{}, proxies))
			app.Use(ClientIP(proxies))
			app.Get("/", func(c *fiber.Ctx) error { return c.SendString(c.IP()) })

			_, ip := do(t, app, "", tt.forwardedFor...)
			assert.Equal(t, tt.want, ip)
		})
	}
}

func TestParseTrustedProxiesRejectsGarbage(t *testing.T) {
	_, err := ParseTrustedProxies("10.0.0.1, nginx")
	assert.ErrorContains(t, err, "nginx")
}

func TestRateLimiterExemptsMockPathsOnly(t *testing.T) {
	app := fiber.New()
	app.Use(RateLimiter(1, testAuth))
	app.Get("/api/v1/workspaces", func(c *fiber.Ctx) error { return c.SendStatus(200) })
	app.Get("/mock/ws_1/orders", func(c *fiber.Ctx) error { return c.SendStatus(200) })

	for i := 0; i < 3; i++ {
		res, err := app.Test(httptest.NewRequest("GET", "/mock/ws_1/orders", nil))
		require.NoError(t, err)
		assert.Equal(t, 200, res.StatusCode, "mock routes use their own limiter")
	}

	res, err := app.Test(httptest.NewRequest("GET", "/api/v1/workspaces", nil))
	require.NoError(t, err)
	assert.Equal(t, 200, res.StatusCode)

	res, err = app.Test(httptest.NewRequest("GET", "/api/v1/workspaces", nil))
	require.NoError(t, err)
	assert.Equal(t, 429, res.StatusCode)

	// Credential limiter must never skip /mock/ paths.
	credApp := fiber.New()
	credApp.Use(CredentialRateLimiter(1))
	credApp.Get("/mock/ws_1/orders", func(c *fiber.Ctx) error { return c.SendStatus(200) })

	res, err = credApp.Test(httptest.NewRequest("GET", "/mock/ws_1/orders", nil))
	require.NoError(t, err)
	assert.Equal(t, 200, res.StatusCode)

	res, err = credApp.Test(httptest.NewRequest("GET", "/mock/ws_1/orders", nil))
	require.NoError(t, err)
	assert.Equal(t, 429, res.StatusCode)
}

func TestRateLimiterCountsSessionRefreshSeparately(t *testing.T) {
	app := fiber.New()
	app.Use(RateLimiter(2, testAuth))
	app.Post("/api/v1/auth/refresh", func(c *fiber.Ctx) error { return c.SendStatus(200) })
	app.Get("/", func(c *fiber.Ctx) error { return c.SendStatus(200) })

	refresh := func() int {
		res, err := app.Test(httptest.NewRequest("POST", "/api/v1/auth/refresh", nil))
		require.NoError(t, err)
		return res.StatusCode
	}

	for _, want := range []int{200, 200, 429} {
		assert.Equal(t, want, status(t, app, ""))
	}
	assert.Equal(t, 200, refresh(), "an exhausted anonymous quota must not block refreshes")
	assert.Equal(t, 200, refresh())
	assert.Equal(t, 429, refresh(), "refreshes are still limited")
}
