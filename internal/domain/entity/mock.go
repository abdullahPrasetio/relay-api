package entity

import (
	"time"

	"github.com/google/uuid"
)

// MockEndpoint is one server-side stub owned by a workspace. It is defined
// from the Relay UI and served by the public /mock/<workspaceId><path> route,
// so other services can call it while the desktop app is closed.
type MockEndpoint struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"`
	Method      string    `json:"method"`
	// Path is the mock path as written by the user, always with a leading
	// slash; `{name}` segments match any single segment at serve time.
	Path            string            `json:"path"`
	StatusCode      int               `json:"statusCode"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	ResponseBody    string            `json:"responseBody"`
	DelayMS         int               `json:"delayMs"`
	// DelayMaxMS, when greater than DelayMS, makes the delay a uniform random
	// value in [DelayMS, DelayMaxMS].
	DelayMaxMS int `json:"delayMaxMs"`
	// ErrorRate (0-100) is the percentage of requests answered with
	// ErrorStatusCode instead of the configured response.
	ErrorRate       int  `json:"errorRate"`
	ErrorStatusCode int  `json:"errorStatusCode"`
	Enabled         bool `json:"enabled"`
	// EvaluationMode is auto (ordered condition matching) or manual (pinned
	// scenario). ActiveScenarioID is only read in manual mode.
	EvaluationMode   string         `json:"evaluationMode"`
	ActiveScenarioID *uuid.UUID     `json:"activeScenarioId,omitempty"`
	Scenarios        []MockScenario `json:"scenarios,omitempty"`
	CreatedBy        uuid.UUID      `json:"createdBy"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
}

// MockRequestLog is one hit on the public mock route. Only matched calls are
// logged: a miss may name a workspace that does not exist, which the workspace
// foreign key cannot hold.
type MockRequestLog struct {
	ID          int64      `json:"id"`
	WorkspaceID string     `json:"workspaceId"`
	EndpointID  *uuid.UUID `json:"endpointId,omitempty"`
	Method      string     `json:"method"`
	Path        string     `json:"path"`
	Matched     bool       `json:"matched"`
	StatusCode  int        `json:"statusCode"`
	LatencyMS   int        `json:"latencyMs"`
	RemoteIP    string     `json:"remoteIp"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// MockResponse is the resolved answer the public route writes back. A miss has
// Matched=false and an empty EndpointID.
type MockResponse struct {
	Matched       bool
	EndpointID    uuid.UUID
	ScenarioID    uuid.UUID
	Scenario      string
	StatusCode    int
	Headers       map[string]string
	Body          []byte
	DelayMS       int
	InjectedError bool
	// FileName is set for a file response; the handler adds Content-Disposition.
	FileName string
}
