package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCORSSeparatesMocksFromTheAPI(t *testing.T) {
	app := fiber.New()
	app.Use(CORS("https://app.example.com"))
	app.Use(MockCORS())
	app.All("/*", func(c *fiber.Ctx) error { return c.SendString("ok") })

	preflight := func(path, origin string) (origins, methods, headers string) {
		req := httptest.NewRequest("OPTIONS", path, nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "PATCH")
		req.Header.Set("Access-Control-Request-Headers", "X-Tenant")
		res, err := app.Test(req)
		require.NoError(t, err)
		return res.Header.Get("Access-Control-Allow-Origin"),
			res.Header.Get("Access-Control-Allow-Methods"),
			res.Header.Get("Access-Control-Allow-Headers")
	}

	origins, methods, headers := preflight("/mock/ws_1/orders", "https://other.example.com")
	assert.Equal(t, "*", origins)
	assert.Contains(t, methods, "PATCH")
	assert.Equal(t, "X-Tenant", headers)

	origins, _, _ = preflight("/api/v1/workspaces", "https://other.example.com")
	assert.Empty(t, origins, "the API must not open up to other origins")

	origins, methods, _ = preflight("/api/v1/workspaces", "https://app.example.com")
	assert.Equal(t, "https://app.example.com", origins)
	assert.Contains(t, methods, "PATCH")

	req := httptest.NewRequest("GET", "/mock/ws_1/orders", nil)
	req.Header.Set("Origin", "https://other.example.com")
	res, err := app.Test(req)
	require.NoError(t, err)
	assert.Equal(t, "*", res.Header.Get("Access-Control-Allow-Origin"))
}
