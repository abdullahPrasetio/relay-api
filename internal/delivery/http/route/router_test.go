package route

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/abdullahPrasetio/relay-api/internal/delivery/http/handler"
	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
	"github.com/abdullahPrasetio/relay-api/pkg/auth"
)

type stubInviteUseCase struct{}

func (stubInviteUseCase) CreateInvite(context.Context, uuid.UUID, string, entity.Role, time.Duration) (string, time.Time, error) {
	return "", time.Time{}, nil
}

func (stubInviteUseCase) GetInvite(context.Context, string) (*entity.InviteInfo, error) {
	return &entity.InviteInfo{WorkspaceID: "ws_x", WorkspaceName: "Team", Role: entity.RoleViewer, ExpiresAt: time.Now()}, nil
}

func (stubInviteUseCase) AcceptInvite(context.Context, uuid.UUID, string) (*entity.Workspace, entity.Role, error) {
	return nil, "", nil
}

// stubMockUseCase answers the public mock route without a database.
type stubMockUseCase struct{}

func (stubMockUseCase) List(context.Context, uuid.UUID, string) ([]entity.MockEndpoint, error) {
	return nil, nil
}

func (stubMockUseCase) Create(context.Context, uuid.UUID, string, usecase.CreateMockInput) (*entity.MockEndpoint, error) {
	return nil, nil
}

func (stubMockUseCase) Update(context.Context, uuid.UUID, uuid.UUID, usecase.UpdateMockInput) (*entity.MockEndpoint, error) {
	return nil, nil
}

func (stubMockUseCase) Delete(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (stubMockUseCase) ListLogs(context.Context, uuid.UUID, string, int) ([]entity.MockRequestLog, error) {
	return nil, nil
}

func (stubMockUseCase) ListScenarios(context.Context, uuid.UUID, uuid.UUID) ([]entity.MockScenario, error) {
	return nil, nil
}

func (stubMockUseCase) CreateScenario(context.Context, uuid.UUID, uuid.UUID, usecase.CreateScenarioInput) (*entity.MockScenario, error) {
	return nil, nil
}

func (stubMockUseCase) UpdateScenario(context.Context, uuid.UUID, uuid.UUID, usecase.UpdateScenarioInput) (*entity.MockScenario, error) {
	return nil, nil
}

func (stubMockUseCase) DeleteScenario(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func (stubMockUseCase) CreateFromRequest(context.Context, uuid.UUID, string, string, usecase.MockFromRequestInput) (*entity.MockEndpoint, error) {
	return nil, nil
}

func (stubMockUseCase) GenerateFromCollection(context.Context, uuid.UUID, string, string, usecase.MockFromRequestInput) ([]entity.MockEndpoint, []usecase.SkippedMock, error) {
	return nil, nil, nil
}

func (stubMockUseCase) Resolve(context.Context, string, entity.MockRequest) (*entity.MockResponse, error) {
	return &entity.MockResponse{Matched: false, StatusCode: 404}, nil
}

func (stubMockUseCase) RecordHit(context.Context, *entity.MockRequestLog) error { return nil }

// TestSetupRegistersInviteAndAuditRoutes pins the phase-2 invite/audit surface
// and proves route registration does not conflict with the existing workspace
// or (separately mounted) realtime groups.
func TestSetupRegistersInviteAndAuditRoutes(t *testing.T) {
	app := fiber.New()
	Setup(
		app,
		&handler.AuthHandler{},
		&handler.WorkspaceHandler{},
		handler.NewInviteHandler(stubInviteUseCase{}),
		&handler.RealtimeHandler{},
		&handler.MonitorHandler{},
		&handler.CommentHandler{},
		&handler.KeyHandler{},
		&handler.HealthHandler{},
		handler.NewMockHandler(stubMockUseCase{}),
		&auth.Config{Secret: "test-secret-at-least-32-bytes-long!!"},
		func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusTooManyRequests) },
		"test",
	)

	registered := make(map[string]bool)
	for _, route := range app.GetRoutes() {
		registered[route.Method+" "+route.Path] = true
	}

	want := []string{
		"POST /api/v1/workspaces/:id/invites",
		"GET /api/v1/invites/:token",
		"POST /api/v1/invites/:token/accept",
		"GET /api/v1/workspaces/:id/audit",
		"GET /api/v1/workspaces/:id/stream",
		"POST /api/v1/workspaces/:id/presence",
		"GET /api/v1/workspaces/:id/presence",
		"GET /api/v1/workspaces/:id/monitors",
		"POST /api/v1/workspaces/:id/monitors",
		"GET /api/v1/monitors/:id",
		"PATCH /api/v1/monitors/:id",
		"DELETE /api/v1/monitors/:id",
		"GET /api/v1/monitors/:id/runs",
		"POST /api/v1/monitors/:id/run",
		"GET /api/v1/workspaces/:id/comments",
		"POST /api/v1/workspaces/:id/comments",
		"GET /api/v1/workspaces/:id/mentions",
		"PATCH /api/v1/comments/:id",
		"DELETE /api/v1/comments/:id",
		"GET /api/v1/workspaces/:id/mocks",
		"POST /api/v1/workspaces/:id/mocks",
		"GET /api/v1/workspaces/:id/mock-logs",
		"PATCH /api/v1/mocks/:mockId",
		"DELETE /api/v1/mocks/:mockId",
		"POST /api/v1/workspaces/:id/mocks/from-request/:requestId",
		"POST /api/v1/workspaces/:id/mocks/from-collection/:collectionId",
	}
	for _, route := range want {
		if !registered[route] {
			t.Errorf("route %q is not registered", route)
		}
	}

	// Password endpoints run behind the credential limiter (stubbed to 429).
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/register"} {
		res, err := app.Test(httptest.NewRequest("POST", path, nil))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		if res.StatusCode != fiber.StatusTooManyRequests {
			t.Errorf("POST %s status = %d, want 429 from the limiter", path, res.StatusCode)
		}
	}

	// The scaffold's user CRUD exposed every account without auth. It must stay
	// unmounted: account data is served by /auth/me and the member listing.
	for _, target := range []struct{ method, path string }{
		{"GET", "/api/v1/users"},
		{"POST", "/api/v1/users"},
		{"GET", "/api/v1/users/" + uuid.New().String()},
		{"PUT", "/api/v1/users/" + uuid.New().String()},
		{"DELETE", "/api/v1/users/" + uuid.New().String()},
	} {
		res, err := app.Test(httptest.NewRequest(target.method, target.path, nil))
		if err != nil {
			t.Fatalf("%s %s: %v", target.method, target.path, err)
		}
		if res.StatusCode != fiber.StatusNotFound {
			t.Errorf("%s %s status = %d, want 404", target.method, target.path, res.StatusCode)
		}
	}

	// The public metadata endpoint must not require a Bearer token, while
	// creation and acceptance must.
	res, err := app.Test(httptest.NewRequest("GET", "/api/v1/invites/token", nil))
	if err != nil {
		t.Fatalf("public invite request: %v", err)
	}
	if res.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /invites/:token status = %d, want 200", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("POST", "/api/v1/invites/token/accept", nil))
	if err != nil {
		t.Fatalf("accept request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("POST /invites/:token/accept status = %d, want 401", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("POST", "/api/v1/workspaces/ws_x/invites", nil))
	if err != nil {
		t.Fatalf("create invite request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("POST /workspaces/:id/invites status = %d, want 401", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("GET", "/api/v1/workspaces/ws_x/audit", nil))
	if err != nil {
		t.Fatalf("audit request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("GET /workspaces/:id/audit status = %d, want 401", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("POST", "/api/v1/workspaces/ws_x/comments", nil))
	if err != nil {
		t.Fatalf("create comment request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("POST /workspaces/:id/comments status = %d, want 401", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("PATCH", "/api/v1/comments/"+uuid.New().String(), nil))
	if err != nil {
		t.Fatalf("patch comment request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("PATCH /comments/:id status = %d, want 401", res.StatusCode)
	}

	res, err = app.Test(httptest.NewRequest("GET", "/api/v1/workspaces/ws_x/mentions", nil))
	if err != nil {
		t.Fatalf("mentions request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("GET /workspaces/:id/mentions status = %d, want 401", res.StatusCode)
	}

	// The public mock route needs no bearer token and reports a miss as 404
	// with a MOCK_NOT_FOUND body.
	res, err = app.Test(httptest.NewRequest("GET", "/mock/ws_x/orders/1", nil))
	if err != nil {
		t.Fatalf("public mock request: %v", err)
	}
	if res.StatusCode != fiber.StatusNotFound {
		t.Fatalf("GET /mock/:workspaceId/* status = %d, want 404", res.StatusCode)
	}
	body, _ := io.ReadAll(res.Body)
	if !bytes.Contains(body, []byte("MOCK_NOT_FOUND")) {
		t.Fatalf("mock miss body = %s, want MOCK_NOT_FOUND", body)
	}

	// Managing mocks still needs the bearer token.
	res, err = app.Test(httptest.NewRequest("POST", "/api/v1/workspaces/ws_x/mocks", nil))
	if err != nil {
		t.Fatalf("create mock request: %v", err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("POST /workspaces/:id/mocks status = %d, want 401", res.StatusCode)
	}
}

// Ensure the stubs satisfy the interfaces at compile time.
var _ usecase.InviteUseCase = stubInviteUseCase{}
var _ usecase.MockUseCase = stubMockUseCase{}
