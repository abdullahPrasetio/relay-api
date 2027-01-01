package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
)

var (
	// ErrMockPathExists means the workspace already has a mock for this
	// method and path (unique constraint).
	ErrMockPathExists = errors.New("mock endpoint already exists for this method and path")

	// ErrScenarioNameExists means the endpoint already has a scenario with
	// this name (unique constraint).
	ErrScenarioNameExists = errors.New("mock scenario name already exists")
)

// MockRepository persists workspace mock endpoints, their scenarios and the
// hit log.
//
// MatchMock is the hot path of the public /mock route: it returns the enabled
// mock of a live workspace for one method and the caller's path, with its
// scenarios loaded.
type MockRepository interface {
	ListMocks(ctx context.Context, workspaceID string) ([]entity.MockEndpoint, error)
	GetMock(ctx context.Context, id uuid.UUID) (*entity.MockEndpoint, error)
	CreateMock(ctx context.Context, mock *entity.MockEndpoint) error
	UpdateMock(ctx context.Context, mock *entity.MockEndpoint) error
	DeleteMock(ctx context.Context, id uuid.UUID) error

	// MatchMock returns the most specific enabled mock for the workspace,
	// method and request path. An exact path wins over `{name}` segments. A
	// missing workspace or mock returns (nil, nil).
	MatchMock(ctx context.Context, workspaceID, method, path string) (*entity.MockEndpoint, error)

	ListScenarios(ctx context.Context, mockID uuid.UUID) ([]entity.MockScenario, error)
	GetScenario(ctx context.Context, id uuid.UUID) (*entity.MockScenario, error)
	CreateScenario(ctx context.Context, scenario *entity.MockScenario) error
	UpdateScenario(ctx context.Context, scenario *entity.MockScenario) error
	DeleteScenario(ctx context.Context, id uuid.UUID) error
	// HasScenario reports whether scenarioID belongs to mockID.
	HasScenario(ctx context.Context, mockID, scenarioID uuid.UUID) (bool, error)

	// RequestPayload returns the stored payload of one live `request` entity.
	RequestPayload(ctx context.Context, workspaceID, requestID string) ([]byte, error)

	// RequestsUnder returns every live `request` entity at or below rootID
	// (walking parent_id), in a stable order.
	RequestsUnder(ctx context.Context, workspaceID, rootID string) ([]entity.Entity, error)

	ListMockLogs(ctx context.Context, workspaceID string, limit int) ([]entity.MockRequestLog, error)
	RecordMockHit(ctx context.Context, log *entity.MockRequestLog) error
}
