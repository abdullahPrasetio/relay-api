package usecase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	domainrepo "github.com/abdullahPrasetio/relay-api/internal/domain/repository"
)

type fakeMockAuth struct {
	roles map[uuid.UUID]entity.Role
}

func (f *fakeMockAuth) GetMember(_ context.Context, workspaceID string, userID uuid.UUID) (*entity.WorkspaceMember, error) {
	role, ok := f.roles[userID]
	if !ok || workspaceID != "ws_1" {
		return nil, gorm.ErrRecordNotFound
	}
	return &entity.WorkspaceMember{WorkspaceID: workspaceID, UserID: userID, Role: role}, nil
}

type fakeMockStore struct {
	requestPayloads map[string][]byte
	requestsUnder   []entity.Entity
	mocks           []*entity.MockEndpoint
	scenarios       []*entity.MockScenario
	createErr       error
	updateErr       error
	logs            []entity.MockRequestLog
	logLimit        int
	recordedHits    []entity.MockRequestLog
	deleted         []uuid.UUID
	lastCreatedID   uuid.UUID
}

func (f *fakeMockStore) ListMocks(_ context.Context, workspaceID string) ([]entity.MockEndpoint, error) {
	out := make([]entity.MockEndpoint, 0, len(f.mocks))
	for _, mock := range f.mocks {
		if mock.WorkspaceID == workspaceID {
			out = append(out, *mock)
		}
	}
	return out, nil
}

func (f *fakeMockStore) GetMock(_ context.Context, id uuid.UUID) (*entity.MockEndpoint, error) {
	for _, mock := range f.mocks {
		if mock.ID == id {
			return mock, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeMockStore) CreateMock(_ context.Context, mock *entity.MockEndpoint) error {
	if f.createErr != nil {
		return f.createErr
	}
	// Mirror the (workspace, method, path) unique index.
	for _, existing := range f.mocks {
		if existing.WorkspaceID == mock.WorkspaceID && existing.Method == mock.Method && existing.Path == mock.Path {
			return domainrepo.ErrMockPathExists
		}
	}
	f.mocks = append(f.mocks, mock)
	f.lastCreatedID = mock.ID
	return nil
}

func (f *fakeMockStore) UpdateMock(_ context.Context, mock *entity.MockEndpoint) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	for i, existing := range f.mocks {
		if existing.ID == mock.ID {
			f.mocks[i] = mock
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeMockStore) DeleteMock(_ context.Context, id uuid.UUID) error {
	for i, mock := range f.mocks {
		if mock.ID == id {
			f.mocks = append(f.mocks[:i], f.mocks[i+1:]...)
			f.deleted = append(f.deleted, id)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeMockStore) MatchMock(_ context.Context, workspaceID, method, path string) (*entity.MockEndpoint, error) {
	var best *entity.MockEndpoint
	for _, mock := range f.mocks {
		if mock.WorkspaceID != workspaceID || mock.Method != method || !mock.Enabled {
			continue
		}
		matched, exact := mock.MatchesPath(path)
		if !matched {
			continue
		}
		if exact {
			best = mock
			break
		}
		if best == nil {
			best = mock
		}
	}
	if best == nil {
		return nil, nil
	}
	// Mimic the real repository: scenarios travel with the matched endpoint.
	// Inline scenarios on the literal keep working when the store has none.
	var stored []entity.MockScenario
	for _, scenario := range f.scenarios {
		if scenario.MockID == best.ID {
			stored = append(stored, *scenario)
		}
	}
	if len(stored) > 0 {
		best.Scenarios = stored
	}
	return best, nil
}

func (f *fakeMockStore) RequestPayload(_ context.Context, workspaceID, requestID string) ([]byte, error) {
	payload, ok := f.requestPayloads[requestID]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return payload, nil
}

func (f *fakeMockStore) RequestsUnder(_ context.Context, workspaceID, rootID string) ([]entity.Entity, error) {
	return f.requestsUnder, nil
}

func (f *fakeMockStore) ListMockLogs(_ context.Context, workspaceID string, limit int) ([]entity.MockRequestLog, error) {
	f.logLimit = limit
	out := make([]entity.MockRequestLog, 0, len(f.logs))
	for _, entry := range f.logs {
		if entry.WorkspaceID == workspaceID {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeMockStore) RecordMockHit(_ context.Context, log *entity.MockRequestLog) error {
	f.recordedHits = append(f.recordedHits, *log)
	return nil
}

func (f *fakeMockStore) ListScenarios(_ context.Context, mockID uuid.UUID) ([]entity.MockScenario, error) {
	out := make([]entity.MockScenario, 0)
	for _, scenario := range f.scenarios {
		if scenario.MockID == mockID {
			out = append(out, *scenario)
		}
	}
	return out, nil
}

func (f *fakeMockStore) GetScenario(_ context.Context, id uuid.UUID) (*entity.MockScenario, error) {
	for _, scenario := range f.scenarios {
		if scenario.ID == id {
			return scenario, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeMockStore) CreateScenario(_ context.Context, scenario *entity.MockScenario) error {
	f.scenarios = append(f.scenarios, scenario)
	return nil
}

func (f *fakeMockStore) UpdateScenario(_ context.Context, scenario *entity.MockScenario) error {
	for i, existing := range f.scenarios {
		if existing.ID == scenario.ID {
			f.scenarios[i] = scenario
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeMockStore) DeleteScenario(_ context.Context, id uuid.UUID) error {
	for i, scenario := range f.scenarios {
		if scenario.ID == id {
			f.scenarios = append(f.scenarios[:i], f.scenarios[i+1:]...)
			return nil
		}
	}
	return gorm.ErrRecordNotFound
}

func (f *fakeMockStore) HasScenario(_ context.Context, mockID, scenarioID uuid.UUID) (bool, error) {
	for _, scenario := range f.scenarios {
		if scenario.ID == scenarioID && scenario.MockID == mockID {
			return true, nil
		}
	}
	return false, nil
}

func newMockUseCase(t *testing.T, store *fakeMockStore, roles map[uuid.UUID]entity.Role) (MockUseCase, uuid.UUID, uuid.UUID) {
	t.Helper()
	editor := uuid.New()
	viewer := uuid.New()
	if roles == nil {
		roles = map[uuid.UUID]entity.Role{}
	}
	roles[editor] = entity.RoleEditor
	roles[viewer] = entity.RoleViewer
	return NewMockUseCase(&fakeMockAuth{roles: roles}, store), editor, viewer
}

func TestMockCreateNormalizesInput(t *testing.T) {
	store := &fakeMockStore{}
	uc, editor, _ := newMockUseCase(t, store, nil)

	mock, err := uc.Create(context.Background(), editor, "ws_1", CreateMockInput{
		Method: " post ",
		Path:   "orders/{id}/",
	})
	require.NoError(t, err)
	require.Equal(t, "POST", mock.Method)
	require.Equal(t, "/orders/{id}", mock.Path)
	require.Equal(t, "POST /orders/{id}", mock.Name)
	require.Equal(t, 200, mock.StatusCode)
	require.True(t, mock.Enabled)
	require.Equal(t, map[string]string{}, mock.ResponseHeaders)
	require.Equal(t, "ws_1", mock.WorkspaceID)
}

func TestMockCreateRejectsViewer(t *testing.T) {
	store := &fakeMockStore{}
	uc, _, viewer := newMockUseCase(t, store, nil)

	_, err := uc.Create(context.Background(), viewer, "ws_1", CreateMockInput{Method: "GET", Path: "/x"})
	require.ErrorIs(t, err, ErrForbidden)
	require.Empty(t, store.mocks)
}

func TestMockListAllowsViewerAndHidesForeignWorkspace(t *testing.T) {
	store := &fakeMockStore{}
	uc, _, viewer := newMockUseCase(t, store, nil)

	list, err := uc.List(context.Background(), viewer, "ws_1")
	require.NoError(t, err)
	require.Empty(t, list)

	_, err = uc.List(context.Background(), viewer, "ws_other")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestMockCreateValidation(t *testing.T) {
	cases := []struct {
		name  string
		input CreateMockInput
	}{
		{"missing method", CreateMockInput{Path: "/x"}},
		{"bad method", CreateMockInput{Method: "TRACE", Path: "/x"}},
		{"bad status", CreateMockInput{Method: "GET", Path: "/x", StatusCode: intPtr(99)}},
		{"bad delay", CreateMockInput{Method: "GET", Path: "/x", DelayMS: intPtr(60000)}},
		{"reserved header", CreateMockInput{Method: "GET", Path: "/x", ResponseHeaders: map[string]string{"Content-Length": "10"}}},
		{"header injection", CreateMockInput{Method: "GET", Path: "/x", ResponseHeaders: map[string]string{"X-Test": "a\r\nb"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeMockStore{}
			uc, editor, _ := newMockUseCase(t, store, nil)
			_, err := uc.Create(context.Background(), editor, "ws_1", tc.input)
			require.ErrorIs(t, err, ErrValidation)
			require.Empty(t, store.mocks)
		})
	}
}

func TestMockCreateDuplicatePathConflicts(t *testing.T) {
	store := &fakeMockStore{createErr: domainrepo.ErrMockPathExists}
	uc, editor, _ := newMockUseCase(t, store, nil)

	_, err := uc.Create(context.Background(), editor, "ws_1", CreateMockInput{Method: "GET", Path: "/x"})
	require.ErrorIs(t, err, ErrConflict)
}

func TestMockUpdateAppliesPartialFields(t *testing.T) {
	existing := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Name: "GET /x", Method: "GET", Path: "/x",
		StatusCode: 200, ResponseHeaders: map[string]string{"X-Old": "1"}, Enabled: true,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{existing}}
	uc, editor, _ := newMockUseCase(t, store, nil)

	updated, err := uc.Update(context.Background(), editor, existing.ID, UpdateMockInput{
		StatusCode:      intPtr(503),
		ResponseHeaders: map[string]string{"X-New": "2"},
		HeadersSet:      true,
		Enabled:         boolPtr(false),
	})
	require.NoError(t, err)
	require.Equal(t, 503, updated.StatusCode)
	require.Equal(t, map[string]string{"X-New": "2"}, updated.ResponseHeaders)
	require.False(t, updated.Enabled)
	require.Equal(t, "/x", updated.Path)
}

func TestMockRejectsNUL(t *testing.T) {
	const nul = "a\x00b"
	text, plain := nul, "ok"
	ctx := context.Background()
	store := &fakeMockStore{}
	uc, editor, _ := newMockUseCase(t, store, nil)
	mock, err := uc.Create(ctx, editor, "ws_1", CreateMockInput{Method: "GET", Path: "/ok"})
	require.NoError(t, err)
	scenario, err := uc.CreateScenario(ctx, editor, mock.ID, CreateScenarioInput{Name: "ok", ResponseBody: &plain})
	require.NoError(t, err)

	for name, input := range map[string]CreateMockInput{
		"name":   {Method: "GET", Path: "/x", Name: nul},
		"path":   {Method: "GET", Path: "/" + nul},
		"body":   {Method: "GET", Path: "/x", ResponseBody: &text},
		"header": {Method: "GET", Path: "/x", ResponseHeaders: map[string]string{"X-Test": nul}},
	} {
		_, err := uc.Create(ctx, editor, "ws_1", input)
		require.ErrorIs(t, err, ErrValidation, "create mock %s", name)
	}
	for name, input := range map[string]CreateScenarioInput{
		"name": {Name: nul},
		"body": {Name: "x", ResponseBody: &text},
		"file": {Name: "x", ResponseType: entity.MockResponseFile, FileName: nul, FileBase64: "aGk="},
		"condition": {Name: "x", Conditions: []entity.MockCondition{
			{Source: entity.MockSourceQuery, Key: "k", Operator: entity.MockOpEquals, Value: nul},
		}},
	} {
		_, err := uc.CreateScenario(ctx, editor, mock.ID, input)
		require.ErrorIs(t, err, ErrValidation, "create scenario %s", name)
	}

	_, err = uc.Update(ctx, editor, mock.ID, UpdateMockInput{ResponseBody: &text})
	require.ErrorIs(t, err, ErrValidation)
	_, err = uc.UpdateScenario(ctx, editor, scenario.ID, UpdateScenarioInput{Name: &text})
	require.ErrorIs(t, err, ErrValidation)
	_, err = uc.UpdateScenario(ctx, editor, scenario.ID, UpdateScenarioInput{ResponseBody: &text})
	require.ErrorIs(t, err, ErrValidation)
}

func TestMockUpdateChecksDelayAgainstStoredRange(t *testing.T) {
	cases := []struct {
		name      string
		storedMax int
		input     UpdateMockInput
		wantDelay int
		wantMax   int
		wantErr   bool
	}{
		{name: "above stored max", storedMax: 100, input: UpdateMockInput{DelayMS: intPtr(500)}, wantErr: true},
		{name: "equal to stored max", storedMax: 100, input: UpdateMockInput{DelayMS: intPtr(100)}, wantDelay: 100, wantMax: 100},
		{name: "no stored range", storedMax: 0, input: UpdateMockInput{DelayMS: intPtr(500)}, wantDelay: 500},
		{name: "both raised", storedMax: 100, input: UpdateMockInput{DelayMS: intPtr(500), DelayMaxMS: intPtr(900)}, wantDelay: 500, wantMax: 900},
		{name: "range turned off", storedMax: 100, input: UpdateMockInput{DelayMS: intPtr(500), DelayMaxMS: intPtr(0)}, wantDelay: 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			existing := &entity.MockEndpoint{
				ID: uuid.New(), WorkspaceID: "ws_1", Name: "GET /x", Method: "GET", Path: "/x",
				StatusCode: 200, Enabled: true, DelayMS: 10, DelayMaxMS: tc.storedMax,
			}
			uc, editor, _ := newMockUseCase(t, &fakeMockStore{mocks: []*entity.MockEndpoint{existing}}, nil)

			updated, err := uc.Update(context.Background(), editor, existing.ID, tc.input)
			if tc.wantErr {
				require.ErrorIs(t, err, ErrValidation)
				require.Contains(t, err.Error(), "delayMaxMs (100)")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantDelay, updated.DelayMS)
			require.Equal(t, tc.wantMax, updated.DelayMaxMS)
		})
	}
}

func TestMockDeleteRequiresEditor(t *testing.T) {
	existing := &entity.MockEndpoint{ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/x"}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{existing}}
	uc, editor, viewer := newMockUseCase(t, store, nil)

	require.ErrorIs(t, uc.Delete(context.Background(), viewer, existing.ID), ErrForbidden)
	require.NoError(t, uc.Delete(context.Background(), editor, existing.ID))
	require.Len(t, store.deleted, 1)
}

func TestMockResolveMatchesPathAndReturnsResponse(t *testing.T) {
	exact := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/orders/1",
		StatusCode: 201, ResponseHeaders: map[string]string{"X-Source": "exact"},
		ResponseBody: `{"id":1}`, DelayMS: 0, Enabled: true,
	}
	pattern := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/orders/{id}",
		StatusCode: 200, ResponseBody: `{"id":"any"}`, Enabled: true,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{pattern, exact}}
	uc, _, _ := newMockUseCase(t, store, nil)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/orders/1"})
	require.NoError(t, err)
	require.True(t, got.Matched)
	require.Equal(t, exact.ID, got.EndpointID)
	require.Equal(t, 201, got.StatusCode)
	require.Equal(t, "exact", got.Headers["X-Source"])

	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/orders/99"})
	require.NoError(t, err)
	require.True(t, got.Matched)
	require.Equal(t, pattern.ID, got.EndpointID)

	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "POST", Path: "/orders/99"})
	require.NoError(t, err)
	require.False(t, got.Matched)
	require.Equal(t, 404, got.StatusCode)

	got, err = uc.Resolve(context.Background(), "", entity.MockRequest{Method: "GET", Path: "/orders/99"})
	require.NoError(t, err)
	require.False(t, got.Matched)

	// HEAD is answered by the GET mock of the same path.
	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "HEAD", Path: "/orders/1"})
	require.NoError(t, err)
	require.True(t, got.Matched)
	require.Equal(t, 201, got.StatusCode)
}

func TestMockResolveSelectsScenarioByCondition(t *testing.T) {
	paid := entity.MockScenario{
		ID: uuid.New(), Name: "paid", StatusCode: 202,
		ResponseBody: `{"state":"paid"}`,
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceQuery, Key: "state", Operator: entity.MockOpEquals, Value: "paid"},
		},
	}
	fallback := entity.MockScenario{
		ID: uuid.New(), Name: "fallback", StatusCode: 409, IsDefault: true,
		ResponseBody: `{"state":"conflict"}`,
	}
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/orders",
		StatusCode: 200, ResponseBody: `{"state":"default"}`, Enabled: true,
		EvaluationMode: entity.MockModeAuto,
		Scenarios:      []entity.MockScenario{paid, fallback},
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, _, _ := newMockUseCase(t, store, nil)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/orders", Query: map[string]string{"state": "paid"},
	})
	require.NoError(t, err)
	require.Equal(t, 202, got.StatusCode)
	require.Equal(t, paid.ID, got.ScenarioID)
	require.Equal(t, "paid", got.Scenario)
	require.JSONEq(t, `{"state":"paid"}`, string(got.Body))

	// No condition matches: the default scenario answers.
	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/orders", Query: map[string]string{"state": "new"},
	})
	require.NoError(t, err)
	require.Equal(t, 409, got.StatusCode)
	require.Equal(t, fallback.ID, got.ScenarioID)

	// Manual mode pins a scenario even when its conditions do not match.
	endpoint.EvaluationMode = entity.MockModeManual
	endpoint.ActiveScenarioID = &paid.ID
	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/orders", Query: map[string]string{"state": "new"},
	})
	require.NoError(t, err)
	require.Equal(t, 202, got.StatusCode)
	require.Equal(t, paid.ID, got.ScenarioID)
}

func TestMockResolveMatchesHeaderAndBodyConditions(t *testing.T) {
	byHeader := entity.MockScenario{
		ID: uuid.New(), Name: "legacy", StatusCode: 410,
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceHeader, Key: "X-Api-Version", Operator: entity.MockOpEquals, Value: "1"},
		},
	}
	byBody := entity.MockScenario{
		ID: uuid.New(), Name: "bulk", StatusCode: 201,
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceBody, Key: "items.0.qty", Operator: entity.MockOpGT, Value: "10"},
		},
	}
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "POST", Path: "/orders",
		StatusCode: 200, Enabled: true, EvaluationMode: entity.MockModeAuto,
		Scenarios: []entity.MockScenario{byHeader, byBody},
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, _, _ := newMockUseCase(t, store, nil)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "POST", Path: "/orders",
		Headers: map[string]string{"x-api-version": "1"},
	})
	require.NoError(t, err)
	require.Equal(t, 410, got.StatusCode)

	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "POST", Path: "/orders",
		Body: []byte(`{"items":[{"qty":11}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, 201, got.StatusCode)
}

func TestMockResolveRendersTemplate(t *testing.T) {
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/orders/{id}",
		StatusCode: 200, Enabled: true, EvaluationMode: entity.MockModeAuto,
		ResponseBody: `{"tenant":"{{request.query.tenant}}","token":"{{request.header.x-token}}","id":"{{request.body.id}}","method":"{{request.method}}"}`,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, _, _ := newMockUseCase(t, store, nil)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/orders/42",
		Query:   map[string]string{"tenant": "acme"},
		Headers: map[string]string{"x-token": "t-123"},
		Body:    []byte(`{"id":42}`),
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"tenant":"acme","token":"t-123","id":"42","method":"GET"}`, string(got.Body))
}

func TestMockScenarioCreateValidation(t *testing.T) {
	endpoint := &entity.MockEndpoint{ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/x"}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, editor, viewer := newMockUseCase(t, store, nil)

	cases := []CreateScenarioInput{
		{Name: ""},
		{Name: "bad regex", Conditions: []entity.MockCondition{{Source: entity.MockSourceQuery, Key: "a", Operator: entity.MockOpRegex, Value: "("}}},
		{Name: "bad source", Conditions: []entity.MockCondition{{Source: "path", Key: "a", Operator: entity.MockOpEquals, Value: "1"}}},
		{Name: "bad operator", Conditions: []entity.MockCondition{{Source: entity.MockSourceQuery, Key: "a", Operator: "starts", Value: "1"}}},
		{Name: "empty key", Conditions: []entity.MockCondition{{Source: entity.MockSourceQuery, Key: " ", Operator: entity.MockOpEquals, Value: "1"}}},
	}
	for _, input := range cases {
		_, err := uc.CreateScenario(context.Background(), editor, endpoint.ID, input)
		require.ErrorIs(t, err, ErrValidation, "input %+v", input)
	}
	require.Empty(t, store.scenarios)

	scenario, err := uc.CreateScenario(context.Background(), editor, endpoint.ID, CreateScenarioInput{
		Name: "  paid  ",
		Conditions: []entity.MockCondition{
			{Source: "query", Key: "state", Operator: "equals", Value: "paid"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "paid", scenario.Name)
	require.Equal(t, 200, scenario.StatusCode)
	require.Equal(t, "query", scenario.Conditions[0].Source)
	require.Equal(t, 0, scenario.OrderIndex)

	_, err = uc.CreateScenario(context.Background(), viewer, endpoint.ID, CreateScenarioInput{Name: "x"})
	require.ErrorIs(t, err, ErrForbidden)
}

func TestMockModeRequiresOwnedScenario(t *testing.T) {
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/x",
		Enabled: true, EvaluationMode: entity.MockModeAuto,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, editor, _ := newMockUseCase(t, store, nil)

	foreign := uuid.New()
	_, err := uc.Update(context.Background(), editor, endpoint.ID, UpdateMockInput{
		EvaluationMode:    strPtr(entity.MockModeManual),
		ActiveScenarioID:  &foreign,
		ActiveScenarioSet: true,
	})
	require.ErrorIs(t, err, ErrValidation)

	scenario := &entity.MockScenario{ID: uuid.New(), MockID: endpoint.ID, Name: "s"}
	store.scenarios = append(store.scenarios, scenario)

	updated, err := uc.Update(context.Background(), editor, endpoint.ID, UpdateMockInput{
		EvaluationMode:    strPtr(entity.MockModeManual),
		ActiveScenarioID:  &scenario.ID,
		ActiveScenarioSet: true,
	})
	require.NoError(t, err)
	require.Equal(t, entity.MockModeManual, updated.EvaluationMode)
	require.Equal(t, scenario.ID, *updated.ActiveScenarioID)

	cleared, err := uc.Update(context.Background(), editor, endpoint.ID, UpdateMockInput{ActiveScenarioSet: true})
	require.NoError(t, err)
	require.Nil(t, cleared.ActiveScenarioID)
}

func strPtr(v string) *string { return &v }

func TestMockListLogsClampsLimit(t *testing.T) {
	store := &fakeMockStore{}
	uc, _, viewer := newMockUseCase(t, store, nil)

	_, err := uc.ListLogs(context.Background(), viewer, "ws_1", 0)
	require.NoError(t, err)
	require.Equal(t, 50, store.logLimit)

	_, err = uc.ListLogs(context.Background(), viewer, "ws_1", 5000)
	require.NoError(t, err)
	require.Equal(t, 500, store.logLimit)
}

func TestMockRecordHitDelegates(t *testing.T) {
	store := &fakeMockStore{}
	uc, _, _ := newMockUseCase(t, store, nil)

	require.NoError(t, uc.RecordHit(context.Background(), &entity.MockRequestLog{WorkspaceID: "ws_1"}))
	require.Len(t, store.recordedHits, 1)
}

func intPtr(v int) *int { return &v }

func TestMockChaosInjection(t *testing.T) {
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/flaky",
		StatusCode: 200, ResponseBody: `{"ok":true}`, Enabled: true,
		EvaluationMode:  entity.MockModeAuto,
		ErrorRate:       100,
		ErrorStatusCode: 503,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, _, _ := newMockUseCase(t, store, nil)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/flaky"})
	require.NoError(t, err)
	require.True(t, got.InjectedError)
	require.Equal(t, 503, got.StatusCode)
	require.Equal(t, "true", got.Headers["X-Relay-Mock-Error"])
	require.JSONEq(t, `{"error":"Simulated error","injected":true}`, string(got.Body))

	// errorRate 0 never injects.
	endpoint.ErrorRate = 0
	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/flaky"})
	require.NoError(t, err)
	require.False(t, got.InjectedError)
	require.JSONEq(t, `{"ok":true}`, string(got.Body))
}

func TestMockDelayRange(t *testing.T) {
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/slow",
		Enabled: true, EvaluationMode: entity.MockModeAuto, DelayMS: 20, DelayMaxMS: 40,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, _, _ := newMockUseCase(t, store, nil)

	for i := 0; i < 25; i++ {
		got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/slow"})
		require.NoError(t, err)
		require.GreaterOrEqual(t, got.DelayMS, 20)
		require.LessOrEqual(t, got.DelayMS, 40)
	}

	endpoint.DelayMaxMS = 0
	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{Method: "GET", Path: "/slow"})
	require.NoError(t, err)
	require.Equal(t, 20, got.DelayMS)
}

func TestMockResolveCapsRenderedResponse(t *testing.T) {
	// The tester's case: a 90 KB template and a 10 KB body rendered to 50 MB.
	template := strings.Repeat("{{request.body.a}}", 5000)
	request := entity.MockRequest{
		Method: "POST", Path: "/amp", Body: []byte(`{"a":"` + strings.Repeat("x", 10_000) + `"}`),
	}
	small := entity.MockScenario{
		ID: uuid.New(), Name: "small", StatusCode: 202, ResponseBody: "ok",
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceQuery, Key: "small", Operator: entity.MockOpExists},
		},
	}
	large := entity.MockScenario{
		ID: uuid.New(), Name: "large", StatusCode: 200, ResponseBody: template, IsDefault: true,
	}

	for name, scenarios := range map[string][]entity.MockScenario{
		"endpoint body": nil,
		"scenario body": {small, large},
	} {
		t.Run(name, func(t *testing.T) {
			endpoint := &entity.MockEndpoint{
				ID: uuid.New(), WorkspaceID: "ws_1", Method: "POST", Path: "/amp", StatusCode: 200,
				ResponseHeaders: map[string]string{"Content-Encoding": "identity"},
				ResponseBody:    template, Enabled: true, EvaluationMode: entity.MockModeAuto,
				Scenarios: scenarios,
			}
			uc, _, _ := newMockUseCase(t, &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}, nil)

			got, err := uc.Resolve(context.Background(), "ws_1", request)
			require.NoError(t, err)
			require.True(t, got.Matched, "the hit still belongs to the endpoint")
			require.Equal(t, endpoint.ID, got.EndpointID)
			require.Equal(t, 413, got.StatusCode)
			require.Equal(t, map[string]string{"Content-Type": "application/json"}, got.Headers)
			require.Contains(t, string(got.Body), "MOCK_RESPONSE_TOO_LARGE")
			require.True(t, json.Valid(got.Body))

			if scenarios == nil {
				return
			}
			// An oversized endpoint body is irrelevant when a scenario answers.
			withSmall := request
			withSmall.Query = map[string]string{"small": "1"}
			got, err = uc.Resolve(context.Background(), "ws_1", withSmall)
			require.NoError(t, err)
			require.Equal(t, 202, got.StatusCode)
			require.Equal(t, "ok", string(got.Body))
		})
	}
}

func TestMockChaosValidation(t *testing.T) {
	store := &fakeMockStore{}
	uc, editor, _ := newMockUseCase(t, store, nil)

	cases := []CreateMockInput{
		{Method: "GET", Path: "/x", ErrorRate: intPtr(101)},
		{Method: "GET", Path: "/x", ErrorStatusCode: intPtr(200)},
		{Method: "GET", Path: "/x", DelayMS: intPtr(50), DelayMaxMS: intPtr(10)},
		{Method: "GET", Path: "/x", DelayMaxMS: intPtr(20000)},
	}
	for _, input := range cases {
		_, err := uc.Create(context.Background(), editor, "ws_1", input)
		require.ErrorIs(t, err, ErrValidation, "input %+v", input)
	}

	valid, err := uc.Create(context.Background(), editor, "ws_1", CreateMockInput{
		Method: "GET", Path: "/ok", DelayMS: intPtr(10), DelayMaxMS: intPtr(20),
		ErrorRate: intPtr(25), ErrorStatusCode: intPtr(502),
	})
	require.NoError(t, err)
	require.Equal(t, 25, valid.ErrorRate)
	require.Equal(t, 502, valid.ErrorStatusCode)
	require.Equal(t, 20, valid.DelayMaxMS)
}

func TestMockScenarioFileResponse(t *testing.T) {
	endpoint := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/download",
		StatusCode: 200, Enabled: true, EvaluationMode: entity.MockModeAuto,
		ResponseBody: `{"fallback":true}`,
	}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, editor, _ := newMockUseCase(t, store, nil)

	payload := base64.StdEncoding.EncodeToString([]byte("hello file\n"))
	scenario, err := uc.CreateScenario(context.Background(), editor, endpoint.ID, CreateScenarioInput{
		Name:         "file",
		ResponseType: entity.MockResponseFile,
		FileName:     "report.txt",
		FileBase64:   payload,
		Conditions: []entity.MockCondition{
			{Source: entity.MockSourceQuery, Key: "format", Operator: entity.MockOpEquals, Value: "file"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, entity.MockResponseFile, scenario.ResponseType)

	got, err := uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/download", Query: map[string]string{"format": "file"},
	})
	require.NoError(t, err)
	require.Equal(t, []byte("hello file\n"), got.Body)
	require.Equal(t, "report.txt", got.FileName)
	require.Contains(t, got.Headers["Content-Type"], "text/plain")
	require.Equal(t, 0, len(got.Headers["X-Relay-Mock-Error"]))

	// Switching back to text clears the stored file.
	kind := entity.MockResponseText
	updated, err := uc.UpdateScenario(context.Background(), editor, scenario.ID, UpdateScenarioInput{ResponseType: &kind})
	require.NoError(t, err)
	require.Equal(t, entity.MockResponseText, updated.ResponseType)
	require.Empty(t, updated.FileName)
	require.Empty(t, updated.FileBase64)

	got, err = uc.Resolve(context.Background(), "ws_1", entity.MockRequest{
		Method: "GET", Path: "/download", Query: map[string]string{"format": "file"},
	})
	require.NoError(t, err)
	require.Empty(t, got.FileName)
	require.Empty(t, got.Body)
}

func TestMockScenarioFileValidation(t *testing.T) {
	endpoint := &entity.MockEndpoint{ID: uuid.New(), WorkspaceID: "ws_1", Method: "GET", Path: "/x", Enabled: true}
	store := &fakeMockStore{mocks: []*entity.MockEndpoint{endpoint}}
	uc, editor, _ := newMockUseCase(t, store, nil)

	cases := []CreateScenarioInput{
		{Name: "unknown type", ResponseType: "binary"},
		{Name: "missing file name", ResponseType: entity.MockResponseFile, FileBase64: "aGk="},
		{Name: "path traversal", ResponseType: entity.MockResponseFile, FileName: "../a.txt", FileBase64: "aGk="},
		{Name: "bad base64", ResponseType: entity.MockResponseFile, FileName: "a.txt", FileBase64: "%%%"},
	}
	for _, input := range cases {
		_, err := uc.CreateScenario(context.Background(), editor, endpoint.ID, input)
		require.ErrorIs(t, err, ErrValidation, "input %+v", input)
	}
}

func TestMockCreateFromRequest(t *testing.T) {
	store := &fakeMockStore{requestPayloads: map[string][]byte{
		"req_1": []byte(`{"method":"POST","url":"https://api.test/orders/{{id}}?x=1"}`),
	}}
	uc, editor, viewer := newMockUseCase(t, store, nil)

	mock, err := uc.CreateFromRequest(context.Background(), editor, "ws_1", "req_1", MockFromRequestInput{})
	require.NoError(t, err)
	require.Equal(t, "POST", mock.Method)
	require.Equal(t, "/orders/{id}", mock.Path)
	require.Equal(t, "POST /orders/{id}", mock.Name)

	// An explicit override wins over the parsed request.
	path := "/custom"
	method := "PUT"
	mock, err = uc.CreateFromRequest(context.Background(), editor, "ws_1", "req_1", MockFromRequestInput{
		Path: &path, Method: &method,
	})
	require.NoError(t, err)
	require.Equal(t, "PUT", mock.Method)
	require.Equal(t, "/custom", mock.Path)

	// Missing request and forbidden role are distinct errors.
	_, err = uc.CreateFromRequest(context.Background(), editor, "ws_1", "req_missing", MockFromRequestInput{})
	require.ErrorIs(t, err, ErrValidation)
	require.Contains(t, err.Error(), "does not exist")

	_, err = uc.CreateFromRequest(context.Background(), viewer, "ws_1", "req_1", MockFromRequestInput{})
	require.ErrorIs(t, err, ErrForbidden)
}

func TestMockCreateFromRequestNeedsPath(t *testing.T) {
	store := &fakeMockStore{requestPayloads: map[string][]byte{
		"req_1": []byte(`{"method":"GET","name":"no url"}`),
	}}
	uc, editor, _ := newMockUseCase(t, store, nil)

	_, err := uc.CreateFromRequest(context.Background(), editor, "ws_1", "req_1", MockFromRequestInput{})
	require.ErrorIs(t, err, ErrValidation)
	require.Contains(t, err.Error(), "no URL path")

	// ...unless the caller supplies one.
	path := "/fallback"
	mock, err := uc.CreateFromRequest(context.Background(), editor, "ws_1", "req_1", MockFromRequestInput{Path: &path})
	require.NoError(t, err)
	require.Equal(t, "/fallback", mock.Path)
}

func TestMockGenerateFromCollectionSkipsDuplicates(t *testing.T) {
	existing := &entity.MockEndpoint{
		ID: uuid.New(), WorkspaceID: "ws_1", Name: "GET /a", Method: "GET", Path: "/a",
		StatusCode: 200, Enabled: true, EvaluationMode: entity.MockModeAuto,
	}
	store := &fakeMockStore{
		mocks: []*entity.MockEndpoint{existing},
		requestsUnder: []entity.Entity{
			{ID: "req_a", Kind: entity.KindRequest, Payload: []byte(`{"method":"GET","path":"/a"}`)},
			{ID: "req_b", Kind: entity.KindRequest, Payload: []byte(`{"method":"GET","path":"/b"}`)},
			{ID: "req_c", Kind: entity.KindRequest, Payload: []byte(`{"method":"GET"}`)},
		},
	}
	uc, editor, viewer := newMockUseCase(t, store, nil)

	created, skipped, err := uc.GenerateFromCollection(context.Background(), editor, "ws_1", "col_1", MockFromRequestInput{})
	require.NoError(t, err)
	require.Len(t, created, 1)
	require.Equal(t, "/b", created[0].Path)
	require.Len(t, skipped, 2)
	require.Equal(t, "req_a", skipped[0].RequestID)
	require.Contains(t, skipped[0].Reason, "already exists")
	require.Equal(t, "req_c", skipped[1].RequestID)

	_, _, err = uc.GenerateFromCollection(context.Background(), viewer, "ws_1", "col_1", MockFromRequestInput{})
	require.ErrorIs(t, err, ErrForbidden)
}
