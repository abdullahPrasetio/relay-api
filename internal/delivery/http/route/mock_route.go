package route

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

// RegisterMockRoutes mounts workspace mock CRUD and the hit log under
// /api/v1, plus the public serving surface at /mock/<workspaceId>/<path>.
//
// The serving routes carry no bearer middleware: they are what another server
// calls, so the workspace id in the URL acts as the capability. They keep
// their own, higher rate limit instead of the global 100 req/min.
func RegisterMockRoutes(app *fiber.App, router fiber.Router, h *handler.MockHandler, authCfg *auth.Config) {
	ws := router.Group("/workspaces", auth.Middleware(authCfg))
	ws.Get("/:id/mocks", h.List)
	ws.Post("/:id/mocks", h.Create)
	ws.Get("/:id/mock-logs", h.ListLogs)
	ws.Post("/:id/mocks/from-request/:requestId", h.CreateFromRequest)
	ws.Post("/:id/mocks/from-collection/:collectionId", h.GenerateFromCollection)

	mocks := router.Group("/mocks", auth.Middleware(authCfg))
	mocks.Patch("/:mockId", h.Update)
	mocks.Delete("/:mockId", h.Delete)
	mocks.Get("/:mockId/scenarios", h.ListScenarios)
	mocks.Post("/:mockId/scenarios", h.CreateScenario)

	scenarios := router.Group("/scenarios", auth.Middleware(authCfg))
	scenarios.Patch("/:scenarioId", h.UpdateScenario)
	scenarios.Delete("/:scenarioId", h.DeleteScenario)

	serveLimiter := limiter.New(limiter.Config{
		Max:        600,
		Expiration: time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"status":  false,
				"code":    "MOCK_RATE_LIMITED",
				"message": "too many mock requests, please slow down",
			})
		},
	})

	app.All("/mock/:workspaceId/*", serveLimiter, h.Serve)
	app.All("/mock/:workspaceId", serveLimiter, h.Serve)
}
