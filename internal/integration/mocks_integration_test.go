//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	dbrepo "github.com/abdullahPrasetio/relay-api/internal/repository/db"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
)

// TestMockEndpointsLifecycle exercises the mock server end to end on Postgres:
// CRUD with role rules, unique method+path, public resolution preferring the
// literal path, and the hit log.
func TestMockEndpointsLifecycle(t *testing.T) {
	h := newCommentHarness(t)
	ctx := context.Background()

	mocks := usecase.NewMockUseCase(dbrepo.NewWorkspaceRepository(h.db), dbrepo.NewMockRepository(h.db))

	// A viewer can read but not write.
	_, err := mocks.Create(ctx, h.viewer, h.workspaceID, usecase.CreateMockInput{Method: "GET", Path: "/orders"})
	require.ErrorIs(t, err, usecase.ErrForbidden)

	status := 201
	delay := 5
	body := `{"ok":true}`
	created, err := mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Name:            "List orders",
		Method:          "GET",
		Path:            "/orders",
		StatusCode:      &status,
		ResponseHeaders: map[string]string{"X-Test": "yes"},
		ResponseBody:    &body,
		DelayMS:         &delay,
	})
	require.NoError(t, err)
	require.Equal(t, "GET", created.Method)
	require.Equal(t, "/orders", created.Path)

	// The unique index rejects a second mock for the same method and path.
	_, err = mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{Method: "GET", Path: "/orders"})
	require.ErrorIs(t, err, usecase.ErrConflict)

	// A parameterised mock answers paths the literal mock does not own.
	_, err = mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Method: "GET", Path: "/orders/{id}", ResponseBody: &body,
	})
	require.NoError(t, err)

	list, err := mocks.List(ctx, h.viewer, h.workspaceID)
	require.NoError(t, err)
	require.Len(t, list, 2)

	// Literal wins over {param}; the param mock answers the other id.
	resolved, err := mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.True(t, resolved.Matched)
	require.Equal(t, created.ID, resolved.EndpointID)
	require.Equal(t, 201, resolved.StatusCode)
	require.Equal(t, "yes", resolved.Headers["X-Test"])
	require.Equal(t, 5, resolved.DelayMS)

	resolved, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders/42"})
	require.NoError(t, err)
	require.True(t, resolved.Matched)
	require.NotEqual(t, created.ID, resolved.EndpointID)

	// A different method or an unknown workspace is a miss, not an error.
	resolved, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "DELETE", Path: "/orders"})
	require.NoError(t, err)
	require.False(t, resolved.Matched)

	resolved, err = mocks.Resolve(ctx, "ws_missing", entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.False(t, resolved.Matched)

	// Hits are logged and readable by a viewer.
	endpointID := created.ID
	require.NoError(t, mocks.RecordHit(ctx, &entity.MockRequestLog{
		WorkspaceID: h.workspaceID,
		EndpointID:  &endpointID,
		Method:      "GET",
		Path:        "/orders",
		Matched:     true,
		StatusCode:  201,
		LatencyMS:   3,
		RemoteIP:    "127.0.0.1",
	}))
	logs, err := mocks.ListLogs(ctx, h.viewer, h.workspaceID, 10)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.True(t, logs[0].Matched)
	require.Equal(t, 201, logs[0].StatusCode)
	require.NotNil(t, logs[0].EndpointID)
	require.Equal(t, created.ID, *logs[0].EndpointID)

	// Disabling stops serving; deleting is editor-only and idempotently 404s.
	disabled := false
	updated, err := mocks.Update(ctx, h.editor, created.ID, usecase.UpdateMockInput{Enabled: &disabled})
	require.NoError(t, err)
	require.False(t, updated.Enabled)

	resolved, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.False(t, resolved.Matched, "a disabled mock must not be served")

	require.NoError(t, mocks.Delete(ctx, h.editor, created.ID))
	require.ErrorIs(t, mocks.Delete(ctx, h.editor, created.ID), usecase.ErrNotFound)
}

// TestMockEndpointWorkspaceIsolation proves one workspace never serves
// another workspace's mock, even with the same path.
func TestMockEndpointWorkspaceIsolation(t *testing.T) {
	h := newCommentHarness(t)
	ctx := context.Background()

	mocks := usecase.NewMockUseCase(dbrepo.NewWorkspaceRepository(h.db), dbrepo.NewMockRepository(h.db))

	body := `{"team":"a"}`
	_, err := mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Method: "GET", Path: "/shared", ResponseBody: &body,
	})
	require.NoError(t, err)

	other, err := h.workspaceUC.CreateWorkspace(ctx, h.owner, "Other Team")
	require.NoError(t, err)

	resolved, err := mocks.Resolve(ctx, other.ID, entity.MockRequest{Method: "GET", Path: "/shared"})
	require.NoError(t, err)
	require.False(t, resolved.Matched)

	// Listing the other workspace never exposes the first one's mocks.
	list, err := mocks.List(ctx, h.owner, other.ID)
	require.NoError(t, err)
	require.Empty(t, list)

}

// TestMockScenariosLifecycle covers scenario storage, condition evaluation over
// real HTTP-shaped requests, manual pinning and cascade deletion.
func TestMockScenariosLifecycle(t *testing.T) {
	h := newCommentHarness(t)
	ctx := context.Background()

	mocks := usecase.NewMockUseCase(dbrepo.NewWorkspaceRepository(h.db), dbrepo.NewMockRepository(h.db))

	body := `{"state":"default"}`
	endpoint, err := mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Method: "GET", Path: "/orders", ResponseBody: &body,
	})
	require.NoError(t, err)

	paidStatus := 409
	paidBody := `{"state":"paid","tenant":"{{request.query.tenant}}"}`
	paid, err := mocks.CreateScenario(ctx, h.editor, endpoint.ID, usecase.CreateScenarioInput{
		Name:         "already paid",
		StatusCode:   &paidStatus,
		ResponseBody: &paidBody,
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceQuery, Key: "state", Operator: entity.MockOpEquals, Value: "paid"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 0, paid.OrderIndex)

	// A second scenario with the same name is a conflict (unique per mock).
	_, err = mocks.CreateScenario(ctx, h.editor, endpoint.ID, usecase.CreateScenarioInput{Name: "already paid"})
	require.ErrorIs(t, err, usecase.ErrConflict)

	defaultStatus := 202
	fallback, err := mocks.CreateScenario(ctx, h.editor, endpoint.ID, usecase.CreateScenarioInput{
		Name:       "fallback",
		StatusCode: &defaultStatus,
		IsDefault:  boolPtr(true),
	})
	require.NoError(t, err)
	require.Equal(t, 1, fallback.OrderIndex)

	// Auto mode: condition match, then default.
	got, err := mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{
		Method: "GET", Path: "/orders",
		Query: map[string]string{"state": "paid", "tenant": "acme"},
	})
	require.NoError(t, err)
	require.Equal(t, 409, got.StatusCode)
	require.Equal(t, paid.ID, got.ScenarioID)
	require.JSONEq(t, `{"state":"paid","tenant":"acme"}`, string(got.Body))

	got, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.Equal(t, 202, got.StatusCode)
	require.Equal(t, fallback.ID, got.ScenarioID)

	// Manual mode pins a scenario even when its conditions do not match.
	mode := entity.MockModeManual
	_, err = mocks.Update(ctx, h.editor, endpoint.ID, usecase.UpdateMockInput{
		EvaluationMode:    &mode,
		ActiveScenarioID:  &paid.ID,
		ActiveScenarioSet: true,
	})
	require.NoError(t, err)

	got, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.Equal(t, 409, got.StatusCode)
	require.Equal(t, paid.ID, got.ScenarioID)

	// Deleting the pinned scenario clears the pointer via the FK, so the
	// endpoint answers with its own response again.
	require.NoError(t, mocks.DeleteScenario(ctx, h.editor, paid.ID))
	stored, err := mocks.ListScenarios(ctx, h.viewer, endpoint.ID)
	require.NoError(t, err)
	require.Len(t, stored, 1)

	got, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/orders"})
	require.NoError(t, err)
	require.Equal(t, 202, got.StatusCode)
	require.Equal(t, fallback.ID, got.ScenarioID)

	// Deleting the endpoint cascades both scenarios away.
	require.NoError(t, mocks.Delete(ctx, h.editor, endpoint.ID))
	var remaining int64
	require.NoError(t, h.db.Raw(`SELECT COUNT(*) FROM mock_scenarios WHERE mock_id = ?`, endpoint.ID).Scan(&remaining).Error)
	require.Zero(t, remaining)
}

// TestMockChaosAndFileResponses covers the fault-injection columns and a file
// scenario round-tripping through Postgres.
func TestMockChaosAndFileResponses(t *testing.T) {
	h := newCommentHarness(t)
	ctx := context.Background()

	mocks := usecase.NewMockUseCase(dbrepo.NewWorkspaceRepository(h.db), dbrepo.NewMockRepository(h.db))

	delay, delayMax := 10, 25
	rate, errorStatus := 100, 503
	endpoint, err := mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Method:          "GET",
		Path:            "/flaky",
		DelayMS:         &delay,
		DelayMaxMS:      &delayMax,
		ErrorRate:       &rate,
		ErrorStatusCode: &errorStatus,
	})
	require.NoError(t, err)
	require.Equal(t, 25, endpoint.DelayMaxMS)

	// A delay above the stored range is the caller's mistake, not a constraint
	// failure from Postgres.
	tooLong := 500
	_, err = mocks.Update(ctx, h.editor, endpoint.ID, usecase.UpdateMockInput{DelayMS: &tooLong})
	require.ErrorIs(t, err, usecase.ErrValidation)

	stored, err := mocks.List(ctx, h.viewer, h.workspaceID)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, 100, stored[0].ErrorRate)
	require.Equal(t, 503, stored[0].ErrorStatusCode)

	got, err := mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/flaky"})
	require.NoError(t, err)
	require.True(t, got.InjectedError)
	require.Equal(t, 503, got.StatusCode)
	require.GreaterOrEqual(t, got.DelayMS, 10)
	require.LessOrEqual(t, got.DelayMS, 25)

	// A file scenario returns the decoded bytes and a guessed content type.
	fileEndpoint, err := mocks.Create(ctx, h.editor, h.workspaceID, usecase.CreateMockInput{
		Method: "GET", Path: "/download",
	})
	require.NoError(t, err)

	payload := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 fake"))
	_, err = mocks.CreateScenario(ctx, h.editor, fileEndpoint.ID, usecase.CreateScenarioInput{
		Name:         "pdf",
		ResponseType: entity.MockResponseFile,
		FileName:     "invoice.pdf",
		FileBase64:   payload,
		IsDefault:    boolPtr(true),
	})
	require.NoError(t, err)

	got, err = mocks.Resolve(ctx, h.workspaceID, entity.MockRequest{Method: "GET", Path: "/download"})
	require.NoError(t, err)
	require.Equal(t, []byte("%PDF-1.4 fake"), got.Body)
	require.Equal(t, "invoice.pdf", got.FileName)
	require.Contains(t, got.Headers["Content-Type"], "application/pdf")
}

// TestMockGeneratedFromSyncedRequests proves the saved-request paths work on
// real entities: one mock from a single request, and a bulk run that skips the
// duplicate while creating the rest.
func TestMockGeneratedFromSyncedRequests(t *testing.T) {
	h := newCommentHarness(t)
	ctx := context.Background()

	mocks := usecase.NewMockUseCase(dbrepo.NewWorkspaceRepository(h.db), dbrepo.NewMockRepository(h.db))

	changes := []entity.Change{
		{OpID: "op-col", ID: "col_orders", Kind: entity.KindCollection, Payload: json.RawMessage(`{"name":"Orders"}`)},
		{OpID: "op-r1", ID: "req_list", Kind: entity.KindRequest, ParentID: strPtr("col_orders"), Payload: json.RawMessage(`{"method":"GET","url":"https://api.test/orders?page=1"}`)},
		{OpID: "op-r2", ID: "req_get", Kind: entity.KindRequest, ParentID: strPtr("col_orders"), Payload: json.RawMessage(`{"method":"GET","url":"https://api.test/orders/{{id}}"}`)},
		{OpID: "op-r3", ID: "req_nourl", Kind: entity.KindRequest, ParentID: strPtr("col_orders"), Payload: json.RawMessage(`{"method":"POST"}`)},
	}
	results, _, err := h.workspaceUC.PushChanges(ctx, h.workspaceID, h.owner, changes)
	require.NoError(t, err)
	for _, result := range results {
		require.True(t, result.Applied, "seed change failed: %+v", result)
	}

	one, err := mocks.CreateFromRequest(ctx, h.editor, h.workspaceID, "req_get", usecase.MockFromRequestInput{})
	require.NoError(t, err)
	require.Equal(t, "/orders/{id}", one.Path)
	require.Equal(t, "GET", one.Method)

	created, skipped, err := mocks.GenerateFromCollection(ctx, h.editor, h.workspaceID, "col_orders", usecase.MockFromRequestInput{})
	require.NoError(t, err)
	require.Len(t, created, 1, "req_list should be the only new mock")
	require.Equal(t, "/orders", created[0].Path)
	require.Len(t, skipped, 2)
	reasons := map[string]string{}
	for _, entry := range skipped {
		reasons[entry.RequestID] = entry.Reason
	}
	require.Contains(t, reasons["req_get"], "already exists")
	require.Contains(t, reasons["req_nourl"], "no URL path")

	// Running it again creates nothing and skips all three.
	created, skipped, err = mocks.GenerateFromCollection(ctx, h.editor, h.workspaceID, "col_orders", usecase.MockFromRequestInput{})
	require.NoError(t, err)
	require.Empty(t, created)
	require.Len(t, skipped, 3)
}
