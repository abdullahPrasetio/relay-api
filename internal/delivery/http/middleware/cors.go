package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func isMockPath(c *fiber.Ctx) bool {
	return strings.HasPrefix(strings.ToLower(c.Path()), "/mock/")
}

// CORS restricts the API to allowedOrigins. Public mocks under /mock are
// excluded; they use MockCORS.
func CORS(allowedOrigins string) fiber.Handler {
	if allowedOrigins == "" {
		allowedOrigins = "http://localhost:3000"
	}
	return cors.New(cors.Config{
		Next:             isMockPath,
		AllowOrigins:     allowedOrigins,
		AllowMethods:     "GET,POST,PUT,PATCH,DELETE,OPTIONS",
		AllowHeaders:     "Origin,Content-Type,Accept,Authorization,X-Request-ID",
		ExposeHeaders:    "X-Request-ID",
		AllowCredentials: false,
		MaxAge:           300,
	})
}

// MockCORS lets a browser app on any origin call mocks served under /mock.
// Request headers are reflected because mocks may expect arbitrary ones, and
// credentials stay off so cookies are never involved.
func MockCORS() fiber.Handler {
	return cors.New(cors.Config{
		Next:             func(c *fiber.Ctx) bool { return !isMockPath(c) },
		AllowOrigins:     "*",
		AllowMethods:     "GET,POST,PUT,PATCH,DELETE,HEAD,OPTIONS",
		ExposeHeaders:    "*",
		AllowCredentials: false,
		MaxAge:           300,
	})
}
