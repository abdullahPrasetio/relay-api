package entity

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Mock evaluation modes (mock_endpoints.evaluation_mode).
const (
	MockModeAuto   = "auto"
	MockModeManual = "manual"
)

// ValidMockMode reports whether mode is a stored evaluation mode.
func ValidMockMode(mode string) bool {
	return mode == MockModeAuto || mode == MockModeManual
}

// MockCondition operators.
const (
	MockOpEquals      = "equals"
	MockOpNotEquals   = "not_equals"
	MockOpContains    = "contains"
	MockOpNotContains = "not_contains"
	MockOpExists      = "exists"
	MockOpNotExists   = "not_exists"
	MockOpRegex       = "regex"
	MockOpGT          = "gt"
	MockOpLT          = "lt"
)

// ValidMockOperator reports whether op is an evaluable condition operator.
func ValidMockOperator(op string) bool {
	switch op {
	case MockOpEquals, MockOpNotEquals, MockOpContains, MockOpNotContains,
		MockOpExists, MockOpNotExists, MockOpRegex, MockOpGT, MockOpLT:
		return true
	default:
		return false
	}
}

// MockCondition sources.
const (
	MockSourceQuery  = "query"
	MockSourceHeader = "header"
	MockSourceBody   = "body"
)

// ValidMockSource reports whether source is a settable condition source.
func ValidMockSource(source string) bool {
	switch source {
	case MockSourceQuery, MockSourceHeader, MockSourceBody:
		return true
	default:
		return false
	}
}

// MockCondition is one AND-ed rule on an incoming request. Key is a query or
// header name, or a dotted path into a JSON body ("items.0.id").
type MockCondition struct {
	Source   string `json:"source"`
	Key      string `json:"key"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

// Scenario response types (mock_scenarios.response_type).
const (
	MockResponseText = "text"
	MockResponseFile = "file"
)

// ValidMockResponseType reports whether kind is a stored response type.
func ValidMockResponseType(kind string) bool {
	return kind == MockResponseText || kind == MockResponseFile
}

// MockScenario overrides its endpoint's response when it is selected.
type MockScenario struct {
	ID              uuid.UUID         `json:"id"`
	MockID          uuid.UUID         `json:"mockId"`
	Name            string            `json:"name"`
	StatusCode      int               `json:"statusCode"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	ResponseBody    string            `json:"responseBody"`
	// ResponseType is "text" (ResponseBody) or "file" (FileBase64 + FileName).
	ResponseType string          `json:"responseType"`
	FileName     string          `json:"fileName,omitempty"`
	FileBase64   string          `json:"fileBase64,omitempty"`
	Conditions   []MockCondition `json:"conditions"`
	IsDefault    bool            `json:"isDefault"`
	OrderIndex   int             `json:"orderIndex"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

// MockRequest is the incoming public request, reduced to what conditions and
// templates can read.
type MockRequest struct {
	Method  string
	Path    string
	Query   map[string]string
	Headers map[string]string // keys are lower-cased by the caller
	Body    []byte

	body    any
	parsed  bool
	parseOK bool
}

// Value resolves a condition source/key against the request.
func (r *MockRequest) Value(source, key string) (string, bool) {
	switch source {
	case MockSourceQuery:
		value, ok := r.Query[key]
		return value, ok
	case MockSourceHeader:
		value, ok := r.Headers[strings.ToLower(key)]
		return value, ok
	case MockSourceBody:
		return r.bodyValue(key)
	default:
		return "", false
	}
}

func (r *MockRequest) bodyValue(path string) (string, bool) {
	if !r.parsed {
		r.parsed = true
		r.parseOK = len(r.Body) > 0 && json.Unmarshal(r.Body, &r.body) == nil
	}
	if !r.parseOK {
		return "", false
	}
	value, ok := lookupJSONPath(r.body, path)
	if !ok {
		return "", false
	}
	return stringifyJSONValue(value), true
}

func lookupJSONPath(root any, path string) (any, bool) {
	current := root
	for _, segment := range strings.Split(path, ".") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			return nil, false
		}
		switch node := current.(type) {
		case map[string]any:
			value, ok := node[segment]
			if !ok {
				return nil, false
			}
			current = value
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			current = node[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func stringifyJSONValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// Match reports whether one condition holds for the request.
func (c MockCondition) Match(req MockRequest) bool {
	actual, exists := req.Value(c.Source, c.Key)
	switch c.Operator {
	case MockOpExists:
		return exists
	case MockOpNotExists:
		return !exists
	case MockOpEquals:
		return exists && actual == c.Value
	case MockOpNotEquals:
		return !exists || actual != c.Value
	case MockOpContains:
		return exists && strings.Contains(actual, c.Value)
	case MockOpNotContains:
		return !exists || !strings.Contains(actual, c.Value)
	case MockOpRegex:
		re, err := regexp.Compile(c.Value)
		if err != nil {
			return false
		}
		return exists && re.MatchString(actual)
	case MockOpGT:
		return exists && compareMockValues(actual, c.Value) > 0
	case MockOpLT:
		return exists && compareMockValues(actual, c.Value) < 0
	default:
		return false
	}
}

func compareMockValues(left, right string) int {
	leftNumber, leftErr := strconv.ParseFloat(left, 64)
	rightNumber, rightErr := strconv.ParseFloat(right, 64)
	if leftErr == nil && rightErr == nil {
		switch {
		case leftNumber < rightNumber:
			return -1
		case leftNumber > rightNumber:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(left, right)
}

// SelectScenario picks the scenario that answers a request. Manual mode uses
// the pinned scenario; auto mode takes the first scenario whose conditions all
// hold, then the default scenario, then none (the endpoint answers).
func (m MockEndpoint) SelectScenario(req MockRequest) *MockScenario {
	if m.EvaluationMode == MockModeManual && m.ActiveScenarioID != nil {
		for i := range m.Scenarios {
			if m.Scenarios[i].ID == *m.ActiveScenarioID {
				return &m.Scenarios[i]
			}
		}
	}
	for i := range m.Scenarios {
		scenario := &m.Scenarios[i]
		if len(scenario.Conditions) == 0 {
			continue
		}
		matched := true
		for _, condition := range scenario.Conditions {
			if !condition.Match(req) {
				matched = false
				break
			}
		}
		if matched {
			return scenario
		}
	}
	for i := range m.Scenarios {
		if m.Scenarios[i].IsDefault {
			return &m.Scenarios[i]
		}
	}
	return nil
}
