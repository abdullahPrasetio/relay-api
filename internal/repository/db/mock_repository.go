package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/abdullahPrasetio/relay-api/internal/domain/entity"
	domainrepo "github.com/abdullahPrasetio/relay-api/internal/domain/repository"
)

// mockRepository stores workspace mock endpoints, their scenarios and the
// public hit log.
type mockRepository struct {
	db *gorm.DB
}

// NewMockRepository returns the Postgres-backed mock repository.
func NewMockRepository(db *gorm.DB) domainrepo.MockRepository {
	return &mockRepository{db: db}
}

const mockColumns = `id, workspace_id, name, method, path, status_code,
	response_headers, response_body, delay_ms, delay_max_ms, error_rate,
	error_status_code, enabled, evaluation_mode, active_scenario_id,
	created_by, created_at, updated_at`

// prefixedMockColumns is mockColumns qualified with the `m` alias used by the
// MatchMock join.
const prefixedMockColumns = `m.id, m.workspace_id, m.name, m.method, m.path,
	m.status_code, m.response_headers, m.response_body, m.delay_ms,
	m.delay_max_ms, m.error_rate, m.error_status_code, m.enabled,
	m.evaluation_mode, m.active_scenario_id, m.created_by, m.created_at,
	m.updated_at`

func (r *mockRepository) ListMocks(ctx context.Context, workspaceID string) ([]entity.MockEndpoint, error) {
	var rows []mockRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT `+mockColumns+`
		   FROM mock_endpoints
		  WHERE workspace_id = ?
		  ORDER BY created_at ASC, path ASC, method ASC`,
		workspaceID,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list mock endpoints: %w", err)
	}
	out := make([]entity.MockEndpoint, 0, len(rows))
	for _, row := range rows {
		mock, err := row.toEntity()
		if err != nil {
			return nil, err
		}
		scenarios, err := r.ListScenarios(ctx, mock.ID)
		if err != nil {
			return nil, err
		}
		mock.Scenarios = scenarios
		out = append(out, *mock)
	}
	return out, nil
}

func (r *mockRepository) GetMock(ctx context.Context, id uuid.UUID) (*entity.MockEndpoint, error) {
	var row mockRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT `+mockColumns+` FROM mock_endpoints WHERE id = ?`,
		id,
	).Scan(&row).Error
	if err != nil {
		return nil, fmt.Errorf("get mock endpoint: %w", err)
	}
	if row.ID == uuid.Nil {
		return nil, gorm.ErrRecordNotFound
	}
	mock, err := row.toEntity()
	if err != nil {
		return nil, err
	}
	scenarios, err := r.ListScenarios(ctx, mock.ID)
	if err != nil {
		return nil, err
	}
	mock.Scenarios = scenarios
	return mock, nil
}

func (r *mockRepository) CreateMock(ctx context.Context, mock *entity.MockEndpoint) error {
	headers, err := marshalMockHeaders(mock.ResponseHeaders)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	mock.CreatedAt = now
	mock.UpdatedAt = now

	err = r.db.WithContext(ctx).Exec(
		`INSERT INTO mock_endpoints
		   (id, workspace_id, name, method, path, status_code, response_headers,
		    response_body, delay_ms, delay_max_ms, error_rate, error_status_code,
		    enabled, evaluation_mode, active_scenario_id, created_by, created_at,
		    updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		mock.ID, mock.WorkspaceID, mock.Name, mock.Method, mock.Path,
		mock.StatusCode, headers, mock.ResponseBody, mock.DelayMS,
		mock.DelayMaxMS, mock.ErrorRate, mock.ErrorStatusCode, mock.Enabled,
		mock.EvaluationMode, mock.ActiveScenarioID, mock.CreatedBy, now, now,
	).Error
	if err != nil {
		if isUniqueViolation(err) {
			return domainrepo.ErrMockPathExists
		}
		return fmt.Errorf("insert mock endpoint: %w", err)
	}
	return nil
}

func (r *mockRepository) UpdateMock(ctx context.Context, mock *entity.MockEndpoint) error {
	headers, err := marshalMockHeaders(mock.ResponseHeaders)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	mock.UpdatedAt = now

	res := r.db.WithContext(ctx).Exec(
		`UPDATE mock_endpoints
		    SET name = ?, method = ?, path = ?, status_code = ?,
		        response_headers = ?::jsonb, response_body = ?, delay_ms = ?,
		        delay_max_ms = ?, error_rate = ?, error_status_code = ?,
		        enabled = ?, evaluation_mode = ?, active_scenario_id = ?,
		        updated_at = ?
		  WHERE id = ?`,
		mock.Name, mock.Method, mock.Path, mock.StatusCode, headers,
		mock.ResponseBody, mock.DelayMS, mock.DelayMaxMS, mock.ErrorRate,
		mock.ErrorStatusCode, mock.Enabled, mock.EvaluationMode,
		mock.ActiveScenarioID, now, mock.ID,
	)
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return domainrepo.ErrMockPathExists
		}
		return fmt.Errorf("update mock endpoint: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *mockRepository) DeleteMock(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM mock_endpoints WHERE id = ?`, id)
	if res.Error != nil {
		return fmt.Errorf("delete mock endpoint: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *mockRepository) MatchMock(ctx context.Context, workspaceID, method, path string) (*entity.MockEndpoint, error) {
	var rows []mockRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT `+prefixedMockColumns+`
		   FROM mock_endpoints m
		   JOIN workspaces w ON w.id = m.workspace_id AND w.deleted_at IS NULL
		  WHERE m.workspace_id = ? AND m.method = ? AND m.enabled
		  ORDER BY m.created_at ASC, m.id ASC`,
		workspaceID, method,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("match mock endpoint: %w", err)
	}

	var best *entity.MockEndpoint
	for _, row := range rows {
		mock, err := row.toEntity()
		if err != nil {
			return nil, err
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

	scenarios, err := r.ListScenarios(ctx, best.ID)
	if err != nil {
		return nil, err
	}
	best.Scenarios = scenarios
	return best, nil
}

const scenarioColumns = `id, mock_id, name, status_code, response_headers,
	response_body, response_type, file_name, file_base64, conditions, is_default,
	order_index, created_at, updated_at`

func (r *mockRepository) ListScenarios(ctx context.Context, mockID uuid.UUID) ([]entity.MockScenario, error) {
	var rows []scenarioRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT `+scenarioColumns+`
		   FROM mock_scenarios
		  WHERE mock_id = ?
		  ORDER BY order_index ASC, created_at ASC, id ASC`,
		mockID,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list mock scenarios: %w", err)
	}
	out := make([]entity.MockScenario, 0, len(rows))
	for _, row := range rows {
		scenario, err := row.toEntity()
		if err != nil {
			return nil, err
		}
		out = append(out, *scenario)
	}
	return out, nil
}

func (r *mockRepository) GetScenario(ctx context.Context, id uuid.UUID) (*entity.MockScenario, error) {
	var row scenarioRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT `+scenarioColumns+` FROM mock_scenarios WHERE id = ?`,
		id,
	).Scan(&row).Error
	if err != nil {
		return nil, fmt.Errorf("get mock scenario: %w", err)
	}
	if row.ID == uuid.Nil {
		return nil, gorm.ErrRecordNotFound
	}
	return row.toEntity()
}

func (r *mockRepository) CreateScenario(ctx context.Context, scenario *entity.MockScenario) error {
	headers, conditions, err := marshalScenarioJSON(scenario)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	scenario.CreatedAt = now
	scenario.UpdatedAt = now

	err = r.db.WithContext(ctx).Exec(
		`INSERT INTO mock_scenarios
		   (id, mock_id, name, status_code, response_headers, response_body,
		    response_type, file_name, file_base64, conditions, is_default,
		    order_index, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?)`,
		scenario.ID, scenario.MockID, scenario.Name, scenario.StatusCode,
		headers, scenario.ResponseBody, scenario.ResponseType, nullableString(scenario.FileName),
		nullableString(scenario.FileBase64), conditions, scenario.IsDefault,
		scenario.OrderIndex, now, now,
	).Error
	if err != nil {
		if isUniqueViolation(err) {
			return domainrepo.ErrScenarioNameExists
		}
		return fmt.Errorf("insert mock scenario: %w", err)
	}
	return nil
}

func (r *mockRepository) UpdateScenario(ctx context.Context, scenario *entity.MockScenario) error {
	headers, conditions, err := marshalScenarioJSON(scenario)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	scenario.UpdatedAt = now

	res := r.db.WithContext(ctx).Exec(
		`UPDATE mock_scenarios
		    SET name = ?, status_code = ?, response_headers = ?::jsonb,
		        response_body = ?, response_type = ?, file_name = ?,
		        file_base64 = ?, conditions = ?::jsonb, is_default = ?,
		        order_index = ?, updated_at = ?
		  WHERE id = ?`,
		scenario.Name, scenario.StatusCode, headers, scenario.ResponseBody,
		scenario.ResponseType, nullableString(scenario.FileName),
		nullableString(scenario.FileBase64), conditions, scenario.IsDefault,
		scenario.OrderIndex, now, scenario.ID,
	)
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return domainrepo.ErrScenarioNameExists
		}
		return fmt.Errorf("update mock scenario: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *mockRepository) DeleteScenario(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM mock_scenarios WHERE id = ?`, id)
	if res.Error != nil {
		return fmt.Errorf("delete mock scenario: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *mockRepository) HasScenario(ctx context.Context, mockID, scenarioID uuid.UUID) (bool, error) {
	var exists bool
	err := r.db.WithContext(ctx).Raw(
		`SELECT EXISTS (SELECT 1 FROM mock_scenarios WHERE id = ? AND mock_id = ?)`,
		scenarioID, mockID,
	).Scan(&exists).Error
	if err != nil {
		return false, fmt.Errorf("check mock scenario: %w", err)
	}
	return exists, nil
}

func (r *mockRepository) ListMockLogs(ctx context.Context, workspaceID string, limit int) ([]entity.MockRequestLog, error) {
	var rows []mockLogRow
	err := r.db.WithContext(ctx).Raw(
		`SELECT id, workspace_id, endpoint_id, method, path, matched,
		        status_code, latency_ms, remote_ip, created_at
		   FROM mock_request_logs
		  WHERE workspace_id = ?
		  ORDER BY created_at DESC, id DESC
		  LIMIT ?`,
		workspaceID, limit,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list mock logs: %w", err)
	}
	out := make([]entity.MockRequestLog, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toEntity())
	}
	return out, nil
}

func (r *mockRepository) RecordMockHit(ctx context.Context, log *entity.MockRequestLog) error {
	now := time.Now().UTC()
	log.CreatedAt = now

	err := r.db.WithContext(ctx).Exec(
		`INSERT INTO mock_request_logs
		   (workspace_id, endpoint_id, method, path, matched, status_code,
		    latency_ms, remote_ip, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.WorkspaceID, log.EndpointID, log.Method, log.Path, log.Matched,
		log.StatusCode, log.LatencyMS, log.RemoteIP, now,
	).Error
	if err != nil {
		return fmt.Errorf("record mock hit: %w", err)
	}
	return nil
}

type mockRow struct {
	ID               uuid.UUID
	WorkspaceID      string
	Name             string
	Method           string
	Path             string
	StatusCode       int
	ResponseHeaders  string
	ResponseBody     string
	DelayMS          int
	DelayMaxMS       int
	ErrorRate        int
	ErrorStatusCode  int
	Enabled          bool
	EvaluationMode   string
	ActiveScenarioID *uuid.UUID
	CreatedBy        uuid.UUID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (r mockRow) toEntity() (*entity.MockEndpoint, error) {
	headers := map[string]string{}
	if r.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(r.ResponseHeaders), &headers); err != nil {
			return nil, fmt.Errorf("decode mock headers: %w", err)
		}
	}
	mode := r.EvaluationMode
	if mode == "" {
		mode = entity.MockModeAuto
	}
	return &entity.MockEndpoint{
		ID:               r.ID,
		WorkspaceID:      r.WorkspaceID,
		Name:             r.Name,
		Method:           r.Method,
		Path:             r.Path,
		StatusCode:       r.StatusCode,
		ResponseHeaders:  headers,
		ResponseBody:     r.ResponseBody,
		DelayMS:          r.DelayMS,
		DelayMaxMS:       r.DelayMaxMS,
		ErrorRate:        r.ErrorRate,
		ErrorStatusCode:  r.ErrorStatusCode,
		Enabled:          r.Enabled,
		EvaluationMode:   mode,
		ActiveScenarioID: r.ActiveScenarioID,
		CreatedBy:        r.CreatedBy,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}, nil
}

type scenarioRow struct {
	ID              uuid.UUID
	MockID          uuid.UUID
	Name            string
	StatusCode      int
	ResponseHeaders string
	ResponseBody    string
	ResponseType    string
	FileName        *string
	FileBase64      *string
	Conditions      string
	IsDefault       bool
	OrderIndex      int
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (r scenarioRow) toEntity() (*entity.MockScenario, error) {
	headers := map[string]string{}
	if r.ResponseHeaders != "" {
		if err := json.Unmarshal([]byte(r.ResponseHeaders), &headers); err != nil {
			return nil, fmt.Errorf("decode scenario headers: %w", err)
		}
	}
	conditions := []entity.MockCondition{}
	if r.Conditions != "" {
		if err := json.Unmarshal([]byte(r.Conditions), &conditions); err != nil {
			return nil, fmt.Errorf("decode scenario conditions: %w", err)
		}
	}
	return &entity.MockScenario{
		ID:              r.ID,
		MockID:          r.MockID,
		Name:            r.Name,
		StatusCode:      r.StatusCode,
		ResponseHeaders: headers,
		ResponseBody:    r.ResponseBody,
		ResponseType:    r.ResponseType,
		FileName:        derefString(r.FileName),
		FileBase64:      derefString(r.FileBase64),
		Conditions:      conditions,
		IsDefault:       r.IsDefault,
		OrderIndex:      r.OrderIndex,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}, nil
}

type mockLogRow struct {
	ID          int64
	WorkspaceID string
	EndpointID  *uuid.UUID
	Method      string
	Path        string
	Matched     bool
	StatusCode  int
	LatencyMS   int
	RemoteIP    string
	CreatedAt   time.Time
}

func (r mockLogRow) toEntity() entity.MockRequestLog {
	return entity.MockRequestLog{
		ID:          r.ID,
		WorkspaceID: r.WorkspaceID,
		EndpointID:  r.EndpointID,
		Method:      r.Method,
		Path:        r.Path,
		Matched:     r.Matched,
		StatusCode:  r.StatusCode,
		LatencyMS:   r.LatencyMS,
		RemoteIP:    r.RemoteIP,
		CreatedAt:   r.CreatedAt,
	}
}

func marshalMockHeaders(headers map[string]string) (string, error) {
	if len(headers) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(headers)
	if err != nil {
		return "", fmt.Errorf("encode mock headers: %w", err)
	}
	return string(raw), nil
}

func marshalScenarioJSON(scenario *entity.MockScenario) (string, string, error) {
	headers, err := marshalMockHeaders(scenario.ResponseHeaders)
	if err != nil {
		return "", "", err
	}
	conditions := scenario.Conditions
	if conditions == nil {
		conditions = []entity.MockCondition{}
	}
	raw, err := json.Marshal(conditions)
	if err != nil {
		return "", "", fmt.Errorf("encode scenario conditions: %w", err)
	}
	return headers, string(raw), nil
}

// nullableString stores an empty string as SQL NULL where the column allows it.
func nullableString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (r *mockRepository) RequestPayload(ctx context.Context, workspaceID, requestID string) ([]byte, error) {
	var payload string
	err := r.db.WithContext(ctx).Raw(
		`SELECT payload::text FROM entities
		  WHERE workspace_id = ? AND id = ? AND kind = 'request' AND deleted_at IS NULL`,
		workspaceID, requestID,
	).Scan(&payload).Error
	if err != nil {
		return nil, fmt.Errorf("get request payload: %w", err)
	}
	if payload == "" {
		return nil, gorm.ErrRecordNotFound
	}
	return []byte(payload), nil
}

func (r *mockRepository) RequestsUnder(ctx context.Context, workspaceID, rootID string) ([]entity.Entity, error) {
	type entityRow struct {
		ID      string
		Kind    string
		Payload []byte
	}
	var rows []entityRow
	err := r.db.WithContext(ctx).Raw(
		`WITH RECURSIVE tree AS (
		    SELECT id, kind, payload, 0 AS depth
		      FROM entities
		     WHERE workspace_id = ? AND id = ? AND deleted_at IS NULL
		    UNION ALL
		    SELECT e.id, e.kind, e.payload, t.depth + 1
		      FROM entities e
		      JOIN tree t ON e.parent_id = t.id
		     WHERE e.workspace_id = ? AND e.deleted_at IS NULL AND t.depth < 50
		 )
		 SELECT id, kind, payload FROM tree WHERE kind = 'request' ORDER BY id`,
		workspaceID, rootID, workspaceID,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list requests under collection: %w", err)
	}
	out := make([]entity.Entity, 0, len(rows))
	for _, row := range rows {
		out = append(out, entity.Entity{
			WorkspaceID: workspaceID,
			ID:          row.ID,
			Kind:        row.Kind,
			Payload:     row.Payload,
		})
	}
	return out, nil
}
