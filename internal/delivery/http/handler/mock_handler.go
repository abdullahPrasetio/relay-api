package handler

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	"github.com/abdullahPrasetio/relay-api/internal/usecase"
	"github.com/abdullahPrasetio/relay-api/pkg/response"
)

// MockHandler exposes workspace mock CRUD, the hit log, and the public route
// other servers call.
type MockHandler struct {
	uc   usecase.MockUseCase
	hits sync.WaitGroup // hit log writes still in flight
}

// NewMockHandler wires the mock usecase into the HTTP layer.
func NewMockHandler(uc usecase.MockUseCase) *MockHandler {
	return &MockHandler{uc: uc}
}

// mockEndpointView adds the absolute URL the caller can hit.
type mockEndpointView struct {
	entity.MockEndpoint
	URL string `json:"url"`
}

func mockError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, usecase.ErrNotFound):
		return response.NotFound(c, "mock endpoint not found")
	case errors.Is(err, usecase.ErrForbidden):
		return response.Forbidden(c)
	case errors.Is(err, usecase.ErrConflict):
		return response.Conflict(c, "a mock already exists for this method and path")
	case errors.Is(err, usecase.ErrValidation):
		return response.ValidationError(c, err.Error())
	default:
		return response.InternalError(c)
	}
}

// mockBaseURL is the public prefix a caller combines with a mock path:
// scheme://host/mock/<workspaceId>.
func mockBaseURL(c *fiber.Ctx, workspaceID string) string {
	return strings.TrimRight(c.BaseURL(), "/") + "/mock/" + workspaceID
}

func (h *MockHandler) List(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	workspaceID := c.Params("id")
	mocks, err := h.uc.List(c.UserContext(), uid, workspaceID)
	if err != nil {
		return mockError(c, err)
	}

	base := mockBaseURL(c, workspaceID)
	views := make([]mockEndpointView, 0, len(mocks))
	for _, mock := range mocks {
		views = append(views, mockEndpointView{MockEndpoint: mock, URL: base + mock.Path})
	}
	return response.Success(c, "mock endpoints retrieved", fiber.Map{
		"mockBaseUrl": base,
		"endpoints":   views,
	})
}

func (h *MockHandler) Create(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	var req struct {
		Name            string            `json:"name"`
		Method          string            `json:"method"`
		Path            string            `json:"path"`
		StatusCode      *int              `json:"statusCode"`
		ResponseHeaders map[string]string `json:"responseHeaders"`
		ResponseBody    *string           `json:"responseBody"`
		DelayMS         *int              `json:"delayMs"`
		DelayMaxMS      *int              `json:"delayMaxMs"`
		ErrorRate       *int              `json:"errorRate"`
		ErrorStatusCode *int              `json:"errorStatusCode"`
		Enabled         *bool             `json:"enabled"`
	}
	if err := c.BodyParser(&req); err != nil {
		return response.BadRequest(c, "invalid request body")
	}
	mock, err := h.uc.Create(c.UserContext(), uid, c.Params("id"), usecase.CreateMockInput{
		Name:            req.Name,
		Method:          req.Method,
		Path:            req.Path,
		StatusCode:      req.StatusCode,
		ResponseHeaders: req.ResponseHeaders,
		ResponseBody:    req.ResponseBody,
		DelayMS:         req.DelayMS,
		DelayMaxMS:      req.DelayMaxMS,
		ErrorRate:       req.ErrorRate,
		ErrorStatusCode: req.ErrorStatusCode,
		Enabled:         req.Enabled,
	})
	if err != nil {
		return mockError(c, err)
	}
	view := mockEndpointView{MockEndpoint: *mock, URL: mockBaseURL(c, mock.WorkspaceID) + mock.Path}
	return response.Created(c, "mock endpoint created", view)
}

func (h *MockHandler) Update(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	id, err := uuid.Parse(c.Params("mockId"))
	if err != nil {
		return response.BadRequest(c, "invalid mock id")
	}
	var req struct {
		Name             *string         `json:"name"`
		Method           *string         `json:"method"`
		Path             *string         `json:"path"`
		StatusCode       *int            `json:"statusCode"`
		ResponseHeaders  json.RawMessage `json:"responseHeaders"`
		ResponseBody     *string         `json:"responseBody"`
		DelayMS          *int            `json:"delayMs"`
		DelayMaxMS       *int            `json:"delayMaxMs"`
		ErrorRate        *int            `json:"errorRate"`
		ErrorStatusCode  *int            `json:"errorStatusCode"`
		Enabled          *bool           `json:"enabled"`
		EvaluationMode   *string         `json:"evaluationMode"`
		ActiveScenarioID json.RawMessage `json:"activeScenarioId"`
	}
	if err := c.BodyParser(&req); err != nil {
		return response.BadRequest(c, "invalid request body")
	}

	input := usecase.UpdateMockInput{
		Name:            req.Name,
		Method:          req.Method,
		Path:            req.Path,
		StatusCode:      req.StatusCode,
		ResponseBody:    req.ResponseBody,
		DelayMS:         req.DelayMS,
		DelayMaxMS:      req.DelayMaxMS,
		ErrorRate:       req.ErrorRate,
		ErrorStatusCode: req.ErrorStatusCode,
		Enabled:         req.Enabled,
		EvaluationMode:  req.EvaluationMode,
	}
	if req.ActiveScenarioID != nil {
		input.ActiveScenarioSet = true
		if string(req.ActiveScenarioID) != "null" {
			var raw string
			if err := json.Unmarshal(req.ActiveScenarioID, &raw); err != nil {
				return response.BadRequest(c, "invalid activeScenarioId")
			}
			id, err := uuid.Parse(raw)
			if err != nil {
				return response.BadRequest(c, "invalid activeScenarioId")
			}
			input.ActiveScenarioID = &id
		}
	}
	if req.ResponseHeaders != nil {
		input.HeadersSet = true
		headers := map[string]string{}
		if string(req.ResponseHeaders) != "null" {
			if err := json.Unmarshal(req.ResponseHeaders, &headers); err != nil {
				return response.BadRequest(c, "invalid responseHeaders")
			}
		}
		input.ResponseHeaders = headers
	}

	mock, err := h.uc.Update(c.UserContext(), uid, id, input)
	if err != nil {
		return mockError(c, err)
	}
	view := mockEndpointView{MockEndpoint: *mock, URL: mockBaseURL(c, mock.WorkspaceID) + mock.Path}
	return response.Success(c, "mock endpoint updated", view)
}

func (h *MockHandler) Delete(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	id, err := uuid.Parse(c.Params("mockId"))
	if err != nil {
		return response.BadRequest(c, "invalid mock id")
	}
	if err := h.uc.Delete(c.UserContext(), uid, id); err != nil {
		return mockError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MockHandler) ListLogs(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	workspaceID := c.Params("id")
	logs, err := h.uc.ListLogs(c.UserContext(), uid, workspaceID, c.QueryInt("limit", 50))
	if err != nil {
		return mockError(c, err)
	}
	return response.Success(c, "mock request logs retrieved", fiber.Map{
		"mockBaseUrl": mockBaseURL(c, workspaceID),
		"logs":        logs,
	})
}

// Serve answers the public route: GET /mock/<workspaceId>/<path>. No bearer
// token is involved; the workspace id in the URL is what identifies the mocks.
func (h *MockHandler) Serve(c *fiber.Ctx) error {
	workspaceID := c.Params("workspaceId")
	path := c.Params("*")
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	method := c.Method()
	// HEAD is answered by the GET mock of the same path.
	if method == fiber.MethodHead {
		method = fiber.MethodGet
	}

	start := time.Now()
	resolved, err := h.uc.Resolve(c.UserContext(), workspaceID, entity.MockRequest{
		Method:  method,
		Path:    path,
		Query:   c.Queries(),
		Headers: mockRequestHeaders(c),
		Body:    c.Body(),
	})
	if err != nil {
		return response.InternalError(c)
	}

	if resolved.DelayMS > 0 {
		timer := time.NewTimer(time.Duration(resolved.DelayMS) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-c.Context().Done():
			return nil
		}
	}

	status := resolved.StatusCode
	if !resolved.Matched {
		status = fiber.StatusNotFound
		h.recordHit(c, workspaceID, path, status, nil, time.Since(start))
		return c.Status(status).JSON(fiber.Map{
			"status":      false,
			"code":        "MOCK_NOT_FOUND",
			"message":     "no active mock matches this method and path",
			"workspaceId": workspaceID,
			"method":      method,
			"path":        path,
			"mockBaseUrl": mockBaseURL(c, workspaceID),
		})
	}

	c.Set("X-Relay-Mock", "true")
	c.Set("X-Relay-Mock-Endpoint", resolved.EndpointID.String())
	if resolved.ScenarioID != uuid.Nil {
		c.Set("X-Relay-Mock-Scenario", resolved.Scenario)
	}
	for key, value := range resolved.Headers {
		c.Set(key, value)
	}
	if !hasHeader(resolved.Headers, fiber.HeaderContentType) {
		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	}
	if resolved.FileName != "" {
		c.Set(fiber.HeaderContentDisposition, `inline; filename="`+resolved.FileName+`"`)
	}

	h.recordHit(c, workspaceID, path, status, &resolved.EndpointID, time.Since(start))
	return c.Status(status).Send(resolved.Body)
}

// recordHit appends the hit asynchronously so a slow log insert never delays a
// mocked response. Only matched hits are stored: the workspace foreign key
// cannot hold a call to a workspace that does not exist.
//
// Strings read from c point into a buffer Fiber reuses for the next request,
// so everything the goroutine keeps must be copied before the handler returns.
func (h *MockHandler) recordHit(c *fiber.Ctx, workspaceID, path string, status int, endpointID *uuid.UUID, elapsed time.Duration) {
	if endpointID == nil {
		return
	}
	hit := &entity.MockRequestLog{
		WorkspaceID: utils.CopyString(workspaceID),
		EndpointID:  endpointID,
		Method:      utils.CopyString(c.Method()),
		Path:        utils.CopyString(path),
		Matched:     true,
		StatusCode:  status,
		LatencyMS:   int(elapsed.Milliseconds()),
		RemoteIP:    utils.CopyString(c.IP()),
	}
	h.hits.Add(1)
	go func() {
		defer h.hits.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.uc.RecordHit(ctx, hit); err != nil {
			log.Warn().Err(err).
				Str("workspace_id", hit.WorkspaceID).
				Str("endpoint_id", hit.EndpointID.String()).
				Msg("mock hit log write failed")
		}
	}()
}

func hasHeader(headers map[string]string, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// mockRequestHeaders lower-cases the request header names so conditions and
// templates can address them case-insensitively.
func mockRequestHeaders(c *fiber.Ctx) map[string]string {
	out := make(map[string]string)
	for key, values := range c.GetReqHeaders() {
		if len(values) == 0 {
			continue
		}
		out[strings.ToLower(key)] = values[0]
	}
	return out
}

func (h *MockHandler) ListScenarios(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	mockID, err := uuid.Parse(c.Params("mockId"))
	if err != nil {
		return response.BadRequest(c, "invalid mock id")
	}
	scenarios, err := h.uc.ListScenarios(c.UserContext(), uid, mockID)
	if err != nil {
		return mockError(c, err)
	}
	return response.Success(c, "mock scenarios retrieved", scenarios)
}

func (h *MockHandler) CreateScenario(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	mockID, err := uuid.Parse(c.Params("mockId"))
	if err != nil {
		return response.BadRequest(c, "invalid mock id")
	}
	var req struct {
		Name            string                 `json:"name"`
		StatusCode      *int                   `json:"statusCode"`
		ResponseHeaders map[string]string      `json:"responseHeaders"`
		ResponseBody    *string                `json:"responseBody"`
		ResponseType    string                 `json:"responseType"`
		FileName        string                 `json:"fileName"`
		FileBase64      string                 `json:"fileBase64"`
		Conditions      []entity.MockCondition `json:"conditions"`
		IsDefault       *bool                  `json:"isDefault"`
		OrderIndex      *int                   `json:"orderIndex"`
	}
	if err := c.BodyParser(&req); err != nil {
		return response.BadRequest(c, "invalid request body")
	}
	scenario, err := h.uc.CreateScenario(c.UserContext(), uid, mockID, usecase.CreateScenarioInput{
		Name:            req.Name,
		StatusCode:      req.StatusCode,
		ResponseHeaders: req.ResponseHeaders,
		ResponseBody:    req.ResponseBody,
		ResponseType:    req.ResponseType,
		FileName:        req.FileName,
		FileBase64:      req.FileBase64,
		Conditions:      req.Conditions,
		IsDefault:       req.IsDefault,
		OrderIndex:      req.OrderIndex,
	})
	if err != nil {
		return mockError(c, err)
	}
	return response.Created(c, "mock scenario created", scenario)
}

func (h *MockHandler) UpdateScenario(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	scenarioID, err := uuid.Parse(c.Params("scenarioId"))
	if err != nil {
		return response.BadRequest(c, "invalid scenario id")
	}
	var req struct {
		Name            *string         `json:"name"`
		StatusCode      *int            `json:"statusCode"`
		ResponseHeaders json.RawMessage `json:"responseHeaders"`
		ResponseBody    *string         `json:"responseBody"`
		ResponseType    *string         `json:"responseType"`
		FileName        *string         `json:"fileName"`
		FileBase64      *string         `json:"fileBase64"`
		Conditions      json.RawMessage `json:"conditions"`
		IsDefault       *bool           `json:"isDefault"`
		OrderIndex      *int            `json:"orderIndex"`
	}
	if err := c.BodyParser(&req); err != nil {
		return response.BadRequest(c, "invalid request body")
	}

	input := usecase.UpdateScenarioInput{
		Name:         req.Name,
		StatusCode:   req.StatusCode,
		ResponseBody: req.ResponseBody,
		ResponseType: req.ResponseType,
		FileName:     req.FileName,
		FileBase64:   req.FileBase64,
		IsDefault:    req.IsDefault,
		OrderIndex:   req.OrderIndex,
	}
	if req.ResponseHeaders != nil {
		input.HeadersSet = true
		headers := map[string]string{}
		if string(req.ResponseHeaders) != "null" {
			if err := json.Unmarshal(req.ResponseHeaders, &headers); err != nil {
				return response.BadRequest(c, "invalid responseHeaders")
			}
		}
		input.ResponseHeaders = headers
	}
	if req.Conditions != nil {
		input.ConditionsSet = true
		conditions := []entity.MockCondition{}
		if string(req.Conditions) != "null" {
			if err := json.Unmarshal(req.Conditions, &conditions); err != nil {
				return response.BadRequest(c, "invalid conditions")
			}
		}
		input.Conditions = conditions
	}

	scenario, err := h.uc.UpdateScenario(c.UserContext(), uid, scenarioID, input)
	if err != nil {
		return mockError(c, err)
	}
	return response.Success(c, "mock scenario updated", scenario)
}

func (h *MockHandler) DeleteScenario(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	scenarioID, err := uuid.Parse(c.Params("scenarioId"))
	if err != nil {
		return response.BadRequest(c, "invalid scenario id")
	}
	if err := h.uc.DeleteScenario(c.UserContext(), uid, scenarioID); err != nil {
		return mockError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// mockOverridePayload is the optional body of the "generate from request"
// routes: every field overrides what the saved request contributes.
type mockOverridePayload struct {
	Name            *string           `json:"name"`
	Method          *string           `json:"method"`
	Path            *string           `json:"path"`
	StatusCode      *int              `json:"statusCode"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	ResponseBody    *string           `json:"responseBody"`
	DelayMS         *int              `json:"delayMs"`
	DelayMaxMS      *int              `json:"delayMaxMs"`
	ErrorRate       *int              `json:"errorRate"`
	ErrorStatusCode *int              `json:"errorStatusCode"`
}

func (p mockOverridePayload) input() usecase.MockFromRequestInput {
	return usecase.MockFromRequestInput{
		Name:            p.Name,
		Method:          p.Method,
		Path:            p.Path,
		StatusCode:      p.StatusCode,
		ResponseHeaders: p.ResponseHeaders,
		ResponseBody:    p.ResponseBody,
		DelayMS:         p.DelayMS,
		DelayMaxMS:      p.DelayMaxMS,
		ErrorRate:       p.ErrorRate,
		ErrorStatusCode: p.ErrorStatusCode,
	}
}

// CreateFromRequest builds one mock from a synced `request` entity.
func (h *MockHandler) CreateFromRequest(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	var req mockOverridePayload
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&req); err != nil {
			return response.BadRequest(c, "invalid request body")
		}
	}
	mock, err := h.uc.CreateFromRequest(c.UserContext(), uid, c.Params("id"), c.Params("requestId"), req.input())
	if err != nil {
		return mockError(c, err)
	}
	view := mockEndpointView{MockEndpoint: *mock, URL: mockBaseURL(c, mock.WorkspaceID) + mock.Path}
	return response.Created(c, "mock endpoint created from request", view)
}

// GenerateFromCollection creates one mock per request under a collection.
func (h *MockHandler) GenerateFromCollection(c *fiber.Ctx) error {
	uid, ok := callerID(c)
	if !ok {
		return response.Unauthorized(c)
	}
	var req mockOverridePayload
	if len(c.Body()) > 0 {
		if err := c.BodyParser(&req); err != nil {
			return response.BadRequest(c, "invalid request body")
		}
	}
	workspaceID := c.Params("id")
	created, skipped, err := h.uc.GenerateFromCollection(c.UserContext(), uid, workspaceID, c.Params("collectionId"), req.input())
	if err != nil {
		return mockError(c, err)
	}
	base := mockBaseURL(c, workspaceID)
	views := make([]mockEndpointView, 0, len(created))
	for _, mock := range created {
		views = append(views, mockEndpointView{MockEndpoint: mock, URL: base + mock.Path})
	}
	return response.Success(c, "mock endpoints generated", fiber.Map{
		"mockBaseUrl": base,
		"created":     views,
		"skipped":     skipped,
	})
}
