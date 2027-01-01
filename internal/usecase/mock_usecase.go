package usecase

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand/v2"
	"mime"
	"path"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	domainrepo "github.com/abdullahPrasetio/relay-api/internal/domain/repository"
)

const (
	maxMockBodyBytes  = 1 << 20 // 1 MiB, under the app's 4 MiB body limit
	maxMockDelayMS    = 10000
	maxMockPathLen    = 512
	maxMockHeaders    = 32
	maxMockHeaderSize = 2048
	maxMockConditions = 20
	maxMockScenarios  = 20
	maxMockFileBytes  = 2 << 20
)

// mockMethods are the verbs the public route answers for. HEAD is served by
// the GET mock of the same path.
var mockMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true,
	"DELETE": true, "HEAD": true, "OPTIONS": true,
}

// reservedMockHeaders cannot be set per mock: the server owns framing.
var reservedMockHeaders = map[string]bool{
	"content-length":    true,
	"transfer-encoding": true,
	"connection":        true,
	"keep-alive":        true,
	"upgrade":           true,
}

// CreateMockInput is the validated create payload. Absent pointers fall back
// to defaults (200, empty body, no delay, enabled, auto mode).
type CreateMockInput struct {
	Name            string
	Method          string
	Path            string
	StatusCode      *int
	ResponseHeaders map[string]string
	ResponseBody    *string
	DelayMS         *int
	DelayMaxMS      *int
	ErrorRate       *int
	ErrorStatusCode *int
	Enabled         *bool
}

// UpdateMockInput uses pointers to distinguish "absent" from "set to empty".
// HeadersSet and ActiveScenarioSet mark fields the caller actually sent, so
// PATCH can clear them.
type UpdateMockInput struct {
	Name              *string
	Method            *string
	Path              *string
	StatusCode        *int
	ResponseHeaders   map[string]string
	HeadersSet        bool
	ResponseBody      *string
	DelayMS           *int
	DelayMaxMS        *int
	ErrorRate         *int
	ErrorStatusCode   *int
	Enabled           *bool
	EvaluationMode    *string
	ActiveScenarioID  *uuid.UUID
	ActiveScenarioSet bool
}

// CreateScenarioInput is the validated scenario create payload.
type CreateScenarioInput struct {
	Name            string
	StatusCode      *int
	ResponseHeaders map[string]string
	ResponseBody    *string
	ResponseType    string
	FileName        string
	FileBase64      string
	Conditions      []entity.MockCondition
	IsDefault       *bool
	OrderIndex      *int
}

// UpdateScenarioInput mirrors CreateScenarioInput with presence markers.
type UpdateScenarioInput struct {
	Name            *string
	StatusCode      *int
	ResponseHeaders map[string]string
	HeadersSet      bool
	ResponseBody    *string
	ResponseType    *string
	FileName        *string
	FileBase64      *string
	Conditions      []entity.MockCondition
	ConditionsSet   bool
	IsDefault       *bool
	OrderIndex      *int
}

// MockFromRequestInput overrides what a mock inherits from a saved request.
// Nil fields keep the value parsed from the request payload.
type MockFromRequestInput struct {
	Name            *string
	Method          *string
	Path            *string
	StatusCode      *int
	ResponseHeaders map[string]string
	ResponseBody    *string
	DelayMS         *int
	DelayMaxMS      *int
	ErrorRate       *int
	ErrorStatusCode *int
}

// SkippedMock explains why a saved request did not produce a mock in a bulk
// generate run (usually a duplicate method+path).
type SkippedMock struct {
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}

// MockUseCase manages workspace mock endpoints and their scenarios. Reads use
// the pull permission (viewer+), mutations use push (editor+). Resolve and
// RecordHit serve the public /mock route and take no user: the workspace id in
// the URL is the capability, exactly like an invite token.
type MockUseCase interface {
	List(ctx context.Context, userID uuid.UUID, workspaceID string) ([]entity.MockEndpoint, error)
	Create(ctx context.Context, userID uuid.UUID, workspaceID string, input CreateMockInput) (*entity.MockEndpoint, error)
	Update(ctx context.Context, userID uuid.UUID, mockID uuid.UUID, input UpdateMockInput) (*entity.MockEndpoint, error)
	Delete(ctx context.Context, userID uuid.UUID, mockID uuid.UUID) error
	ListLogs(ctx context.Context, userID uuid.UUID, workspaceID string, limit int) ([]entity.MockRequestLog, error)

	CreateFromRequest(ctx context.Context, userID uuid.UUID, workspaceID, requestID string, input MockFromRequestInput) (*entity.MockEndpoint, error)
	GenerateFromCollection(ctx context.Context, userID uuid.UUID, workspaceID, collectionID string, input MockFromRequestInput) ([]entity.MockEndpoint, []SkippedMock, error)

	ListScenarios(ctx context.Context, userID uuid.UUID, mockID uuid.UUID) ([]entity.MockScenario, error)
	CreateScenario(ctx context.Context, userID uuid.UUID, mockID uuid.UUID, input CreateScenarioInput) (*entity.MockScenario, error)
	UpdateScenario(ctx context.Context, userID uuid.UUID, scenarioID uuid.UUID, input UpdateScenarioInput) (*entity.MockScenario, error)
	DeleteScenario(ctx context.Context, userID uuid.UUID, scenarioID uuid.UUID) error

	Resolve(ctx context.Context, workspaceID string, req entity.MockRequest) (*entity.MockResponse, error)
	RecordHit(ctx context.Context, hit *entity.MockRequestLog) error
}

// MockStore is the persistence surface used by the mock usecase.
type MockStore interface {
	ListMocks(ctx context.Context, workspaceID string) ([]entity.MockEndpoint, error)
	GetMock(ctx context.Context, id uuid.UUID) (*entity.MockEndpoint, error)
	CreateMock(ctx context.Context, mock *entity.MockEndpoint) error
	UpdateMock(ctx context.Context, mock *entity.MockEndpoint) error
	DeleteMock(ctx context.Context, id uuid.UUID) error
	MatchMock(ctx context.Context, workspaceID, method, path string) (*entity.MockEndpoint, error)

	ListScenarios(ctx context.Context, mockID uuid.UUID) ([]entity.MockScenario, error)
	GetScenario(ctx context.Context, id uuid.UUID) (*entity.MockScenario, error)
	CreateScenario(ctx context.Context, scenario *entity.MockScenario) error
	UpdateScenario(ctx context.Context, scenario *entity.MockScenario) error
	DeleteScenario(ctx context.Context, id uuid.UUID) error
	HasScenario(ctx context.Context, mockID, scenarioID uuid.UUID) (bool, error)

	RequestPayload(ctx context.Context, workspaceID, requestID string) ([]byte, error)
	RequestsUnder(ctx context.Context, workspaceID, rootID string) ([]entity.Entity, error)

	ListMockLogs(ctx context.Context, workspaceID string, limit int) ([]entity.MockRequestLog, error)
	RecordMockHit(ctx context.Context, log *entity.MockRequestLog) error
}

type mockUseCase struct {
	workspaces WorkspaceAuthorizer
	mocks      MockStore
}

// NewMockUseCase wires workspace authorization and the mock repository.
func NewMockUseCase(workspaces WorkspaceAuthorizer, mocks MockStore) MockUseCase {
	return &mockUseCase{workspaces: workspaces, mocks: mocks}
}

func (u *mockUseCase) List(ctx context.Context, userID uuid.UUID, workspaceID string) ([]entity.MockEndpoint, error) {
	if err := u.authorize(ctx, userID, workspaceID, entity.PermissionPull); err != nil {
		return nil, err
	}
	return u.mocks.ListMocks(ctx, workspaceID)
}

func (u *mockUseCase) Create(ctx context.Context, userID uuid.UUID, workspaceID string, input CreateMockInput) (*entity.MockEndpoint, error) {
	if err := u.authorize(ctx, userID, workspaceID, entity.PermissionPush); err != nil {
		return nil, err
	}
	return u.createValidated(ctx, userID, workspaceID, input)
}

// createValidated runs the create validation for an already-authorized caller,
// so bulk generation does not re-check membership per request.
func (u *mockUseCase) createValidated(ctx context.Context, userID uuid.UUID, workspaceID string, input CreateMockInput) (*entity.MockEndpoint, error) {

	method, err := normalizeMockMethod(input.Method)
	if err != nil {
		return nil, err
	}
	path, err := normalizeMockPathInput(input.Path)
	if err != nil {
		return nil, err
	}
	headers, err := normalizeMockHeaders(input.ResponseHeaders)
	if err != nil {
		return nil, err
	}
	body := ""
	if input.ResponseBody != nil {
		body = *input.ResponseBody
	}
	if err := validateMockBody(body); err != nil {
		return nil, err
	}
	status, err := normalizeMockStatus(input.StatusCode)
	if err != nil {
		return nil, err
	}
	delay, err := normalizeMockDelay(input.DelayMS)
	if err != nil {
		return nil, err
	}
	delayMax, err := normalizeMockDelayMax(input.DelayMaxMS, delay)
	if err != nil {
		return nil, err
	}
	errorRate, err := normalizeMockErrorRate(input.ErrorRate)
	if err != nil {
		return nil, err
	}
	errorStatus, err := normalizeMockErrorStatus(input.ErrorStatusCode)
	if err != nil {
		return nil, err
	}
	name, err := normalizeMockName(input.Name, method, path)
	if err != nil {
		return nil, err
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	mock := &entity.MockEndpoint{
		ID:              uuid.New(),
		WorkspaceID:     workspaceID,
		Name:            name,
		Method:          method,
		Path:            path,
		StatusCode:      status,
		ResponseHeaders: headers,
		ResponseBody:    body,
		DelayMS:         delay,
		DelayMaxMS:      delayMax,
		ErrorRate:       errorRate,
		ErrorStatusCode: errorStatus,
		Enabled:         enabled,
		EvaluationMode:  entity.MockModeAuto,
		CreatedBy:       userID,
	}
	if err := u.mocks.CreateMock(ctx, mock); err != nil {
		return nil, mapMockError(err)
	}
	return mock, nil
}

func (u *mockUseCase) Update(ctx context.Context, userID uuid.UUID, mockID uuid.UUID, input UpdateMockInput) (*entity.MockEndpoint, error) {
	mock, err := u.mocks.GetMock(ctx, mockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPush); err != nil {
		return nil, err
	}

	if input.Method != nil {
		method, err := normalizeMockMethod(*input.Method)
		if err != nil {
			return nil, err
		}
		mock.Method = method
	}
	if input.Path != nil {
		path, err := normalizeMockPathInput(*input.Path)
		if err != nil {
			return nil, err
		}
		mock.Path = path
	}
	if input.HeadersSet {
		headers, err := normalizeMockHeaders(input.ResponseHeaders)
		if err != nil {
			return nil, err
		}
		mock.ResponseHeaders = headers
	}
	if input.ResponseBody != nil {
		if err := validateMockBody(*input.ResponseBody); err != nil {
			return nil, err
		}
		mock.ResponseBody = *input.ResponseBody
	}
	if input.StatusCode != nil {
		status, err := normalizeMockStatus(input.StatusCode)
		if err != nil {
			return nil, err
		}
		mock.StatusCode = status
	}
	if input.DelayMS != nil {
		delay, err := normalizeMockDelay(input.DelayMS)
		if err != nil {
			return nil, err
		}
		mock.DelayMS = delay
	}
	if input.DelayMaxMS != nil {
		delayMax, err := normalizeMockDelayMax(input.DelayMaxMS, mock.DelayMS)
		if err != nil {
			return nil, err
		}
		mock.DelayMaxMS = delayMax
	} else if input.DelayMS != nil && mock.DelayMaxMS != 0 && mock.DelayMS > mock.DelayMaxMS {
		return nil, fmt.Errorf("%w: delayMs exceeds the mock's delayMaxMs (%d); send delayMaxMs too, or 0 to turn the range off", ErrValidation, mock.DelayMaxMS)
	}
	if input.ErrorRate != nil {
		errorRate, err := normalizeMockErrorRate(input.ErrorRate)
		if err != nil {
			return nil, err
		}
		mock.ErrorRate = errorRate
	}
	if input.ErrorStatusCode != nil {
		errorStatus, err := normalizeMockErrorStatus(input.ErrorStatusCode)
		if err != nil {
			return nil, err
		}
		mock.ErrorStatusCode = errorStatus
	}
	if input.Enabled != nil {
		mock.Enabled = *input.Enabled
	}
	if input.Name != nil {
		name, err := normalizeMockName(*input.Name, mock.Method, mock.Path)
		if err != nil {
			return nil, err
		}
		mock.Name = name
	}
	if input.EvaluationMode != nil {
		mode := strings.TrimSpace(*input.EvaluationMode)
		if !entity.ValidMockMode(mode) {
			return nil, fmt.Errorf("%w: evaluationMode must be %q or %q", ErrValidation, entity.MockModeAuto, entity.MockModeManual)
		}
		mock.EvaluationMode = mode
	}
	if input.ActiveScenarioSet {
		if input.ActiveScenarioID == nil {
			mock.ActiveScenarioID = nil
		} else {
			owned, err := u.mocks.HasScenario(ctx, mock.ID, *input.ActiveScenarioID)
			if err != nil {
				return nil, err
			}
			if !owned {
				return nil, fmt.Errorf("%w: scenario does not belong to this mock", ErrValidation)
			}
			mock.ActiveScenarioID = input.ActiveScenarioID
		}
	}

	if err := u.mocks.UpdateMock(ctx, mock); err != nil {
		return nil, mapMockError(err)
	}
	return mock, nil
}

func (u *mockUseCase) Delete(ctx context.Context, userID uuid.UUID, mockID uuid.UUID) error {
	mock, err := u.mocks.GetMock(ctx, mockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPush); err != nil {
		return err
	}
	if err := u.mocks.DeleteMock(ctx, mockID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// CreateFromRequest creates one mock from a saved request entity: the request's
// method and URL path become the mock's, and any override wins.
func (u *mockUseCase) CreateFromRequest(ctx context.Context, userID uuid.UUID, workspaceID, requestID string, input MockFromRequestInput) (*entity.MockEndpoint, error) {
	if err := u.authorize(ctx, userID, workspaceID, entity.PermissionPush); err != nil {
		return nil, err
	}
	payload, err := u.mocks.RequestPayload(ctx, workspaceID, requestID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: request %q does not exist in this workspace", ErrValidation, requestID)
		}
		return nil, err
	}
	mockInput, err := buildMockInputFromRequest(payload, input)
	if err != nil {
		return nil, err
	}
	return u.createValidated(ctx, userID, workspaceID, mockInput)
}

// GenerateFromCollection creates one mock per saved request under a collection
// (walking folders). A request whose method+path already has a mock is skipped,
// never fatal, so the call is safe to repeat.
func (u *mockUseCase) GenerateFromCollection(ctx context.Context, userID uuid.UUID, workspaceID, collectionID string, input MockFromRequestInput) ([]entity.MockEndpoint, []SkippedMock, error) {
	if err := u.authorize(ctx, userID, workspaceID, entity.PermissionPush); err != nil {
		return nil, nil, err
	}
	requests, err := u.mocks.RequestsUnder(ctx, workspaceID, collectionID)
	if err != nil {
		return nil, nil, err
	}

	created := make([]entity.MockEndpoint, 0, len(requests))
	skipped := make([]SkippedMock, 0)
	for _, request := range requests {
		mockInput, err := buildMockInputFromRequest(request.Payload, input)
		if err != nil {
			skipped = append(skipped, SkippedMock{RequestID: request.ID, Reason: err.Error()})
			continue
		}
		mock, err := u.createValidated(ctx, userID, workspaceID, mockInput)
		if err != nil {
			if errors.Is(err, ErrConflict) || errors.Is(err, ErrValidation) {
				skipped = append(skipped, SkippedMock{RequestID: request.ID, Reason: err.Error()})
				continue
			}
			return nil, nil, err
		}
		created = append(created, *mock)
	}
	return created, skipped, nil
}

func (u *mockUseCase) ListLogs(ctx context.Context, userID uuid.UUID, workspaceID string, limit int) ([]entity.MockRequestLog, error) {
	if err := u.authorize(ctx, userID, workspaceID, entity.PermissionPull); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	return u.mocks.ListMockLogs(ctx, workspaceID, limit)
}

func (u *mockUseCase) ListScenarios(ctx context.Context, userID uuid.UUID, mockID uuid.UUID) ([]entity.MockScenario, error) {
	mock, err := u.mocks.GetMock(ctx, mockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPull); err != nil {
		return nil, err
	}
	return u.mocks.ListScenarios(ctx, mockID)
}

func (u *mockUseCase) CreateScenario(ctx context.Context, userID uuid.UUID, mockID uuid.UUID, input CreateScenarioInput) (*entity.MockScenario, error) {
	mock, err := u.mocks.GetMock(ctx, mockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPush); err != nil {
		return nil, err
	}

	existing, err := u.mocks.ListScenarios(ctx, mockID)
	if err != nil {
		return nil, err
	}
	if len(existing) >= maxMockScenarios {
		return nil, fmt.Errorf("%w: at most %d scenarios per mock", ErrValidation, maxMockScenarios)
	}

	scenario, err := buildScenario(input, mockID, existing)
	if err != nil {
		return nil, err
	}
	if err := u.mocks.CreateScenario(ctx, scenario); err != nil {
		return nil, mapMockError(err)
	}
	return scenario, nil
}

func (u *mockUseCase) UpdateScenario(ctx context.Context, userID uuid.UUID, scenarioID uuid.UUID, input UpdateScenarioInput) (*entity.MockScenario, error) {
	scenario, err := u.mocks.GetScenario(ctx, scenarioID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	mock, err := u.mocks.GetMock(ctx, scenario.MockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPush); err != nil {
		return nil, err
	}

	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || len(name) > 120 || hasNUL(name) {
			return nil, fmt.Errorf("%w: scenario name must be 1-120 characters without NUL", ErrValidation)
		}
		scenario.Name = name
	}
	if input.StatusCode != nil {
		status, err := normalizeMockStatus(input.StatusCode)
		if err != nil {
			return nil, err
		}
		scenario.StatusCode = status
	}
	if input.HeadersSet {
		headers, err := normalizeMockHeaders(input.ResponseHeaders)
		if err != nil {
			return nil, err
		}
		scenario.ResponseHeaders = headers
	}
	if input.ResponseBody != nil {
		if err := validateMockBody(*input.ResponseBody); err != nil {
			return nil, err
		}
		scenario.ResponseBody = *input.ResponseBody
	}
	if input.ConditionsSet {
		conditions, err := normalizeMockConditions(input.Conditions)
		if err != nil {
			return nil, err
		}
		scenario.Conditions = conditions
	}
	if input.ResponseType != nil || input.FileName != nil || input.FileBase64 != nil {
		kind, fileName, fileBase64 := scenario.ResponseType, scenario.FileName, scenario.FileBase64
		if input.ResponseType != nil {
			kind = *input.ResponseType
		}
		if input.FileName != nil {
			fileName = *input.FileName
		}
		if input.FileBase64 != nil {
			fileBase64 = *input.FileBase64
		}
		if kind == entity.MockResponseText {
			fileName, fileBase64 = "", ""
		}
		responseType, nextFileName, nextBase64, err := normalizeScenarioResponse(kind, fileName, fileBase64)
		if err != nil {
			return nil, err
		}
		scenario.ResponseType = responseType
		scenario.FileName = nextFileName
		scenario.FileBase64 = nextBase64
	}
	if input.IsDefault != nil {
		scenario.IsDefault = *input.IsDefault
	}
	if input.OrderIndex != nil {
		if *input.OrderIndex < 0 || *input.OrderIndex > 10000 {
			return nil, fmt.Errorf("%w: orderIndex must be between 0 and 10000", ErrValidation)
		}
		scenario.OrderIndex = *input.OrderIndex
	}

	if err := u.mocks.UpdateScenario(ctx, scenario); err != nil {
		return nil, mapMockError(err)
	}
	return scenario, nil
}

func (u *mockUseCase) DeleteScenario(ctx context.Context, userID uuid.UUID, scenarioID uuid.UUID) error {
	scenario, err := u.mocks.GetScenario(ctx, scenarioID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	mock, err := u.mocks.GetMock(ctx, scenario.MockID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := u.authorize(ctx, userID, mock.WorkspaceID, entity.PermissionPush); err != nil {
		return err
	}
	if err := u.mocks.DeleteScenario(ctx, scenarioID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// Resolve finds the mock that answers a public request and picks its scenario,
// then applies delay randomness, fault injection and file decoding.
// A missing workspace or path is a normal miss, not an error.
func (u *mockUseCase) Resolve(ctx context.Context, workspaceID string, req entity.MockRequest) (*entity.MockResponse, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return &entity.MockResponse{Matched: false, StatusCode: 404}, nil
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "HEAD" {
		method = "GET"
	}
	if !mockMethods[method] {
		return &entity.MockResponse{Matched: false, StatusCode: 404}, nil
	}
	req.Method = method

	mock, err := u.mocks.MatchMock(ctx, workspaceID, method, entity.NormalizeMockPath(req.Path))
	if err != nil {
		return nil, err
	}
	if mock == nil {
		return &entity.MockResponse{Matched: false, StatusCode: 404}, nil
	}

	status := mock.StatusCode
	headers := cloneMockHeaders(mock.ResponseHeaders)
	template := mock.ResponseBody
	var file []byte
	response := &entity.MockResponse{
		Matched:    true,
		EndpointID: mock.ID,
		DelayMS:    mockDelay(mock.DelayMS, mock.DelayMaxMS),
	}

	if scenario := mock.SelectScenario(req); scenario != nil {
		status = scenario.StatusCode
		headers = cloneMockHeaders(scenario.ResponseHeaders)
		response.ScenarioID = scenario.ID
		response.Scenario = scenario.Name
		if scenario.ResponseType == entity.MockResponseFile {
			decoded, err := base64.StdEncoding.DecodeString(scenario.FileBase64)
			if err != nil {
				return nil, fmt.Errorf("decode mock file: %w", err)
			}
			file = decoded
			response.FileName = scenario.FileName
			if !hasHeaderKey(headers, "Content-Type") {
				contentType := mime.TypeByExtension(strings.ToLower(path.Ext(scenario.FileName)))
				if contentType == "" {
					contentType = "application/octet-stream"
				}
				headers["Content-Type"] = contentType
			}
		} else {
			template = scenario.ResponseBody
		}
	}

	body := file
	if response.FileName == "" {
		rendered, err := entity.RenderMockTemplate(template, req)
		if errors.Is(err, entity.ErrMockResponseTooLarge) {
			return oversizedMockResponse(response), nil
		}
		if err != nil {
			return nil, err
		}
		body = []byte(rendered)
	}

	// #nosec G404 -- fault-injection dice roll, not security-sensitive.
	if mock.ErrorRate > 0 && rand.IntN(100) < mock.ErrorRate {
		errorStatus := mock.ErrorStatusCode
		if errorStatus < 400 || errorStatus > 599 {
			errorStatus = 500
		}
		status = errorStatus
		body = []byte(`{"error":"Simulated error","injected":true}`)
		headers["Content-Type"] = "application/json"
		headers["X-Relay-Mock-Error"] = "true"
		response.FileName = ""
		response.InjectedError = true
	}

	if status < 100 || status > 599 {
		status = 200
	}
	response.StatusCode = status
	response.Headers = headers
	response.Body = body
	return response, nil
}

// oversizedMockResponse replaces a response whose placeholders expanded past the
// cap. Templates are stored under that cap, so only the request's own values
// can push one over it: hence 413, with a code that tells it from a mocked 413.
func oversizedMockResponse(response *entity.MockResponse) *entity.MockResponse {
	response.StatusCode = 413
	response.Headers = map[string]string{"Content-Type": "application/json"}
	response.Body = fmt.Appendf(nil,
		`{"status":false,"code":"MOCK_RESPONSE_TOO_LARGE","message":"rendered mock response exceeds %d bytes"}`,
		entity.MaxMockResponseBytes)
	return response
}

// mockDelay returns the fixed delay, or a uniform random value when the
// endpoint defines a range.
func mockDelay(minMS, maxMS int) int {
	if maxMS <= minMS {
		return minMS
	}
	// #nosec G404 -- latency jitter, not security-sensitive.
	return minMS + rand.IntN(maxMS-minMS+1)
}

func cloneMockHeaders(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[key] = value
	}
	return out
}

func hasHeaderKey(headers map[string]string, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// RecordHit appends one public-route hit. The handler calls it after writing
// the response, so latency is the caller-observed one.
func (u *mockUseCase) RecordHit(ctx context.Context, hit *entity.MockRequestLog) error {
	return u.mocks.RecordMockHit(ctx, hit)
}

func (u *mockUseCase) authorize(ctx context.Context, userID uuid.UUID, workspaceID string, permission entity.Permission) error {
	if strings.TrimSpace(workspaceID) == "" {
		return fmt.Errorf("%w: workspace id is required", ErrValidation)
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%w: user id is required", ErrValidation)
	}
	member, err := u.workspaces.GetMember(ctx, workspaceID, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if !member.Role.Allows(permission) {
		return fmt.Errorf("%w: role %q cannot %s", ErrForbidden, member.Role, permission)
	}
	return nil
}

func buildScenario(input CreateScenarioInput, mockID uuid.UUID, existing []entity.MockScenario) (*entity.MockScenario, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 || hasNUL(name) {
		return nil, fmt.Errorf("%w: scenario name must be 1-120 characters without NUL", ErrValidation)
	}
	status, err := normalizeMockStatus(input.StatusCode)
	if err != nil {
		return nil, err
	}
	headers, err := normalizeMockHeaders(input.ResponseHeaders)
	if err != nil {
		return nil, err
	}
	body := ""
	if input.ResponseBody != nil {
		body = *input.ResponseBody
	}
	if err := validateMockBody(body); err != nil {
		return nil, err
	}
	conditions, err := normalizeMockConditions(input.Conditions)
	if err != nil {
		return nil, err
	}
	responseType, fileName, fileBase64, err := normalizeScenarioResponse(
		input.ResponseType, input.FileName, input.FileBase64,
	)
	if err != nil {
		return nil, err
	}
	order := len(existing)
	if input.OrderIndex != nil {
		if *input.OrderIndex < 0 || *input.OrderIndex > 10000 {
			return nil, fmt.Errorf("%w: orderIndex must be between 0 and 10000", ErrValidation)
		}
		order = *input.OrderIndex
	}
	isDefault := false
	if input.IsDefault != nil {
		isDefault = *input.IsDefault
	}
	return &entity.MockScenario{
		ID:              uuid.New(),
		MockID:          mockID,
		Name:            name,
		StatusCode:      status,
		ResponseHeaders: headers,
		ResponseBody:    body,
		ResponseType:    responseType,
		FileName:        fileName,
		FileBase64:      fileBase64,
		Conditions:      conditions,
		IsDefault:       isDefault,
		OrderIndex:      order,
	}, nil
}

func normalizeMockConditions(raw []entity.MockCondition) ([]entity.MockCondition, error) {
	if len(raw) > maxMockConditions {
		return nil, fmt.Errorf("%w: at most %d conditions per scenario", ErrValidation, maxMockConditions)
	}
	out := make([]entity.MockCondition, 0, len(raw))
	for _, condition := range raw {
		source := strings.ToLower(strings.TrimSpace(condition.Source))
		if !entity.ValidMockSource(source) {
			return nil, fmt.Errorf("%w: condition source must be query, header or body", ErrValidation)
		}
		operator := strings.ToLower(strings.TrimSpace(condition.Operator))
		if !entity.ValidMockOperator(operator) {
			return nil, fmt.Errorf("%w: condition operator %q is not supported", ErrValidation, condition.Operator)
		}
		key := strings.TrimSpace(condition.Key)
		if key == "" {
			return nil, fmt.Errorf("%w: condition key is required", ErrValidation)
		}
		if len(key) > 200 {
			return nil, fmt.Errorf("%w: condition key is too long", ErrValidation)
		}
		value := condition.Value
		if len(value) > maxMockHeaderSize {
			return nil, fmt.Errorf("%w: condition value is too long", ErrValidation)
		}
		if hasNUL(key) || hasNUL(value) {
			return nil, fmt.Errorf("%w: condition contains a NUL character", ErrValidation)
		}
		if operator == entity.MockOpRegex {
			if _, err := regexp.Compile(value); err != nil {
				return nil, fmt.Errorf("%w: condition regex %q does not compile", ErrValidation, value)
			}
		}
		out = append(out, entity.MockCondition{
			Source:   source,
			Key:      key,
			Operator: operator,
			Value:    value,
		})
	}
	return out, nil
}

// hasNUL reports a character Postgres cannot store in TEXT or JSONB; letting it
// through turns the caller's mistake into a 500.
func hasNUL(value string) bool {
	return strings.ContainsRune(value, 0)
}

func validateMockBody(body string) error {
	if len(body) > maxMockBodyBytes {
		return fmt.Errorf("%w: responseBody exceeds %d bytes", ErrValidation, maxMockBodyBytes)
	}
	if hasNUL(body) {
		return fmt.Errorf("%w: responseBody contains a NUL character; use a file response for binary data", ErrValidation)
	}
	return nil
}

func normalizeMockMethod(raw string) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if method == "" {
		return "", fmt.Errorf("%w: method is required", ErrValidation)
	}
	if !mockMethods[method] {
		return "", fmt.Errorf("%w: method %q is not supported", ErrValidation, raw)
	}
	return method, nil
}

func normalizeMockPathInput(raw string) (string, error) {
	path := entity.NormalizeMockPath(raw)
	if len(path) > maxMockPathLen {
		return "", fmt.Errorf("%w: path exceeds %d characters", ErrValidation, maxMockPathLen)
	}
	for _, segment := range strings.Split(strings.Trim(path, "/"), "/") {
		if segment == "" {
			continue
		}
		if len(segment) > 128 {
			return "", fmt.Errorf("%w: path segment exceeds 128 characters", ErrValidation)
		}
		if strings.ContainsAny(segment, " \t\r\n?#\x00") {
			return "", fmt.Errorf("%w: path segments cannot contain spaces, NUL, ? or #", ErrValidation)
		}
	}
	return path, nil
}

func normalizeMockName(raw, method, path string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = method + " " + path
	}
	if len(name) > 120 {
		return "", fmt.Errorf("%w: name exceeds 120 characters", ErrValidation)
	}
	if hasNUL(name) {
		return "", fmt.Errorf("%w: name contains a NUL character", ErrValidation)
	}
	return name, nil
}

func normalizeMockStatus(raw *int) (int, error) {
	if raw == nil {
		return 200, nil
	}
	status := *raw
	if status < 100 || status > 599 {
		return 0, fmt.Errorf("%w: statusCode must be between 100 and 599", ErrValidation)
	}
	return status, nil
}

func normalizeMockDelay(raw *int) (int, error) {
	if raw == nil {
		return 0, nil
	}
	delay := *raw
	if delay < 0 || delay > maxMockDelayMS {
		return 0, fmt.Errorf("%w: delayMs must be between 0 and %d", ErrValidation, maxMockDelayMS)
	}
	return delay, nil
}

func normalizeMockHeaders(raw map[string]string) (map[string]string, error) {
	if len(raw) > maxMockHeaders {
		return nil, fmt.Errorf("%w: at most %d response headers", ErrValidation, maxMockHeaders)
	}
	headers := make(map[string]string, len(raw))
	for key, value := range raw {
		name := strings.TrimSpace(key)
		if name == "" {
			return nil, fmt.Errorf("%w: header name cannot be empty", ErrValidation)
		}
		if !validHeaderName(name) {
			return nil, fmt.Errorf("%w: header name %q is not valid", ErrValidation, key)
		}
		if reservedMockHeaders[strings.ToLower(name)] {
			return nil, fmt.Errorf("%w: header %q is set by the server", ErrValidation, key)
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return nil, fmt.Errorf("%w: header %q contains a line break or NUL", ErrValidation, key)
		}
		if len(value) > maxMockHeaderSize {
			return nil, fmt.Errorf("%w: header %q value is too long", ErrValidation, key)
		}
		headers[name] = value
	}
	return headers, nil
}

func validHeaderName(name string) bool {
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func mapMockError(err error) error {
	switch {
	case errors.Is(err, domainrepo.ErrMockPathExists):
		return fmt.Errorf("%w: a mock already exists for this method and path", ErrConflict)
	case errors.Is(err, domainrepo.ErrScenarioNameExists):
		return fmt.Errorf("%w: a scenario with this name already exists", ErrConflict)
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	default:
		return err
	}
}

func normalizeMockDelayMax(raw *int, delayMS int) (int, error) {
	if raw == nil {
		return 0, nil
	}
	delayMax := *raw
	if delayMax < 0 || delayMax > maxMockDelayMS {
		return 0, fmt.Errorf("%w: delayMaxMs must be between 0 and %d", ErrValidation, maxMockDelayMS)
	}
	if delayMax != 0 && delayMax < delayMS {
		return 0, fmt.Errorf("%w: delayMaxMs must be 0 or at least delayMs", ErrValidation)
	}
	return delayMax, nil
}

func normalizeMockErrorRate(raw *int) (int, error) {
	if raw == nil {
		return 0, nil
	}
	rate := *raw
	if rate < 0 || rate > 100 {
		return 0, fmt.Errorf("%w: errorRate must be between 0 and 100", ErrValidation)
	}
	return rate, nil
}

func normalizeMockErrorStatus(raw *int) (int, error) {
	if raw == nil {
		return 500, nil
	}
	status := *raw
	if status < 400 || status > 599 {
		return 0, fmt.Errorf("%w: errorStatusCode must be between 400 and 599", ErrValidation)
	}
	return status, nil
}

// normalizeScenarioResponse validates the response shape and returns the
// canonical triplet. Text responses never keep file data; file responses need a
// safe file name and a decodable base64 payload under the size cap.
func normalizeScenarioResponse(kind, fileName, fileBase64 string) (string, string, string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = entity.MockResponseText
	}
	if !entity.ValidMockResponseType(kind) {
		return "", "", "", fmt.Errorf("%w: responseType must be %q or %q", ErrValidation, entity.MockResponseText, entity.MockResponseFile)
	}
	if kind == entity.MockResponseText {
		return entity.MockResponseText, "", "", nil
	}

	name := strings.TrimSpace(fileName)
	if name == "" {
		return "", "", "", fmt.Errorf("%w: fileName is required for a file response", ErrValidation)
	}
	if len(name) > 200 || strings.ContainsAny(name, "/\\\r\n\x00") || name == "." || name == ".." {
		return "", "", "", fmt.Errorf("%w: fileName must be a plain file name", ErrValidation)
	}
	encoded := strings.TrimSpace(fileBase64)
	if encoded == "" {
		return "", "", "", fmt.Errorf("%w: fileBase64 is required for a file response", ErrValidation)
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: fileBase64 is not valid base64", ErrValidation)
	}
	if len(decoded) > maxMockFileBytes {
		return "", "", "", fmt.Errorf("%w: file exceeds %d bytes", ErrValidation, maxMockFileBytes)
	}
	return entity.MockResponseFile, name, encoded, nil
}

// buildMockInputFromRequest merges a saved request payload with caller
// overrides. An explicit path always wins, so a client can create mocks for
// requests whose URL this server cannot parse.
func buildMockInputFromRequest(payload []byte, input MockFromRequestInput) (CreateMockInput, error) {
	target, ok := entity.ParseRequestTarget(payload)

	method := ""
	if ok {
		method = target.Method
	}
	path := ""
	if ok {
		path = target.Path
	}
	if input.Method != nil {
		method = *input.Method
	}
	if input.Path != nil {
		path = *input.Path
	}
	if strings.TrimSpace(path) == "" {
		return CreateMockInput{}, fmt.Errorf("%w: the request has no URL path; pass \"path\" explicitly", ErrValidation)
	}
	if strings.TrimSpace(method) == "" {
		method = "GET"
	}

	return CreateMockInput{
		Name:            derefStringPtr(input.Name),
		Method:          method,
		Path:            path,
		StatusCode:      input.StatusCode,
		ResponseHeaders: input.ResponseHeaders,
		ResponseBody:    input.ResponseBody,
		DelayMS:         input.DelayMS,
		DelayMaxMS:      input.DelayMaxMS,
		ErrorRate:       input.ErrorRate,
		ErrorStatusCode: input.ErrorStatusCode,
	}, nil
}

func derefStringPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
