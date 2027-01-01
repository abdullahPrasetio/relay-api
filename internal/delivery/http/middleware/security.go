package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

func SecurityHeaders() fiber.Handler {
	return helmet.New(helmet.Config{
		XSSProtection:         "1; mode=block",
		ContentTypeNosniff:    "nosniff",
		XFrameOptions:         "DENY",
		HSTSMaxAge:            31536000,
		HSTSExcludeSubdomains: false,
		HSTSPreloadEnabled:    false,
		ContentSecurityPolicy: "default-src 'self'",
		ReferrerPolicy:        "strict-origin-when-cross-origin",
		PermissionPolicy:      "geolocation=(), microphone=(), camera=()",
	})
}

// RateLimiter is the global limit, per minute. Requests with a valid access
// token are counted per user, so people behind one office IP or proxy do not
// share a quota; everything else is counted per client IP. The token is verified
// here because an unverified subject would let a caller mint fresh quotas.
//
// Session refreshes have their own per-IP count. They carry no valid access token
// by nature, so they would otherwise compete with every anonymous or expired
// request from the same office IP, and a 429 there leaves the app without a token.
func RateLimiter(perMinute int, authCfg *auth.Config) fiber.Handler {
	// The public mock route has its own, higher limit: other servers call it
	// in bursts and the workspace id in the path scopes it.
	return newLimiter(perMinute, isMockPath, func(c *fiber.Ctx) string {
		if isRefreshPath(c) {
			return "refresh:" + c.IP()
		}
		if raw, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "); ok {
			if claims, err := auth.Verify(raw, authCfg); err == nil && claims.Subject != "" {
				return "user:" + claims.Subject
			}
		}
		return "ip:" + c.IP()
	})
}

func isRefreshPath(c *fiber.Ctx) bool {
	return strings.TrimSuffix(strings.ToLower(c.Path()), "/") == "/api/v1/auth/refresh"
}

// CredentialRateLimiter is the strict per-IP limit, per minute, for endpoints
// that accept a password. It slows down password guessing and bulk sign-ups.
func CredentialRateLimiter(perMinute int) fiber.Handler {
	return newLimiter(perMinute, nil, func(c *fiber.Ctx) string { return c.IP() })
}

func newLimiter(perMinute int, next func(*fiber.Ctx) bool, key func(*fiber.Ctx) string) fiber.Handler {
	return limiter.New(limiter.Config{
		Max:          perMinute,
		Expiration:   1 * time.Minute,
		Next:         next,
		KeyGenerator: key,
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"status":  false,
				"message": "too many requests, please slow down",
			})
		},
	})
}
