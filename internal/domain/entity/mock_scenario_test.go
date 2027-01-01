package entity

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMockConditionOperators(t *testing.T) {
	req := MockRequest{
		Method:  "POST",
		Path:    "/orders/42",
		Query:   map[string]string{"state": "paid", "count": "12"},
		Headers: map[string]string{"x-api-version": "1"},
		Body:    []byte(`{"order":{"id":42,"paid":true,"items":[{"qty":3}]}}`),
	}

	cases := []struct {
		name      string
		condition MockCondition
		want      bool
	}{
		{"query equals", MockCondition{MockSourceQuery, "state", MockOpEquals, "paid"}, true},
		{"query differs", MockCondition{MockSourceQuery, "state", MockOpEquals, "new"}, false},
		{"query not equals", MockCondition{MockSourceQuery, "state", MockOpNotEquals, "new"}, true},
		{"not equals on missing key", MockCondition{MockSourceQuery, "missing", MockOpNotEquals, "x"}, true},
		{"header case-insensitive", MockCondition{MockSourceHeader, "X-API-Version", MockOpEquals, "1"}, true},
		{"body nested", MockCondition{MockSourceBody, "order.id", MockOpEquals, "42"}, true},
		{"body bool", MockCondition{MockSourceBody, "order.paid", MockOpEquals, "true"}, true},
		{"body array index", MockCondition{MockSourceBody, "order.items.0.qty", MockOpEquals, "3"}, true},
		{"body missing path", MockCondition{MockSourceBody, "order.items.9.qty", MockOpExists, ""}, false},
		{"exists", MockCondition{MockSourceQuery, "state", MockOpExists, ""}, true},
		{"not exists", MockCondition{MockSourceQuery, "nope", MockOpNotExists, ""}, true},
		{"contains", MockCondition{MockSourceQuery, "state", MockOpContains, "ai"}, true},
		{"not contains", MockCondition{MockSourceQuery, "state", MockOpNotContains, "zz"}, true},
		{"regex", MockCondition{MockSourceQuery, "state", MockOpRegex, "^pa.d$"}, true},
		{"regex misses", MockCondition{MockSourceQuery, "state", MockOpRegex, "^x"}, false},
		{"gt numeric", MockCondition{MockSourceQuery, "count", MockOpGT, "9"}, true},
		{"lt numeric", MockCondition{MockSourceQuery, "count", MockOpLT, "9"}, false},
		{"gt string fallback", MockCondition{MockSourceQuery, "state", MockOpGT, "paid"}, false},
		{"unknown operator", MockCondition{MockSourceQuery, "state", "starts_with", "p"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.condition.Match(req); got != tc.want {
				t.Fatalf("%+v matched=%v, want %v", tc.condition, got, tc.want)
			}
		})
	}
}

func TestMockRequestInvalidBodyNeverMatches(t *testing.T) {
	req := MockRequest{Body: []byte("not json")}
	if value, ok := req.Value(MockSourceBody, "any"); ok {
		t.Fatalf("invalid JSON body resolved %q", value)
	}
}

func TestSelectScenarioPrecedence(t *testing.T) {
	conditional := MockScenario{
		ID:         uuid.UUID{1},
		Name:       "conditional",
		Conditions: []MockCondition{{MockSourceQuery, "a", MockOpEquals, "1"}},
	}
	def := MockScenario{ID: uuid.UUID{2}, Name: "default", IsDefault: true}
	other := MockScenario{ID: uuid.UUID{3}, Name: "unconditional"}

	endpoint := MockEndpoint{Scenarios: []MockScenario{conditional, other, def}}
	if got := endpoint.SelectScenario(MockRequest{Query: map[string]string{"a": "1"}}); got == nil || got.Name != "conditional" {
		t.Fatalf("condition match selected %+v", got)
	}
	if got := endpoint.SelectScenario(MockRequest{Query: map[string]string{"a": "2"}}); got == nil || got.Name != "default" {
		t.Fatalf("fallback selected %+v", got)
	}

	none := MockEndpoint{Scenarios: []MockScenario{other}}
	if got := none.SelectScenario(MockRequest{}); got != nil {
		t.Fatalf("unconditional scenario must not auto-match, got %+v", got)
	}

	pinned := MockEndpoint{
		EvaluationMode:   MockModeManual,
		ActiveScenarioID: &conditional.ID,
		Scenarios:        []MockScenario{conditional, def},
	}
	if got := pinned.SelectScenario(MockRequest{Query: map[string]string{"a": "9"}}); got == nil || got.Name != "conditional" {
		t.Fatalf("manual mode ignored the pinned scenario: %+v", got)
	}
}

func TestRenderMockTemplate(t *testing.T) {
	req := MockRequest{
		Method:  "POST",
		Path:    "/orders/7",
		Query:   map[string]string{"tenant": "acme"},
		Headers: map[string]string{"x-token": "t-1"},
		Body:    []byte(`{"id":7,"tags":["a","b"]}`),
	}
	got, err := RenderMockTemplate(
		"{{request.query.tenant}}|{{request.header.x-token}}|{{request.body.id}}|{{request.body.tags.1}}|{{request.method}}|{{request.path}}|{{request.query.missing}}|{{request.unknown.x}}",
		req,
	)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := "acme|t-1|7|b|POST|/orders/7||"
	if got != want {
		t.Fatalf("rendered %q, want %q", got, want)
	}

	if plain, err := RenderMockTemplate("no placeholders", req); err != nil || plain != "no placeholders" {
		t.Fatalf("plain body changed: %q, %v", plain, err)
	}
}

func TestRenderMockTemplateCapsOutput(t *testing.T) {
	const placeholder = "{{request.query.v}}"
	req := MockRequest{Query: map[string]string{"v": strings.Repeat("x", 1024)}}
	fits := strings.Repeat(placeholder, MaxMockResponseBytes/1024)

	got, err := RenderMockTemplate(fits, req)
	if err != nil || len(got) != MaxMockResponseBytes {
		t.Fatalf("output at the cap: %d bytes, %v", len(got), err)
	}
	for name, template := range map[string]string{
		"literal after":      fits + "y",
		"literal before":     "y" + fits,
		"placeholder after":  fits + placeholder,
		"far past the limit": strings.Repeat(placeholder, 50_000),
	} {
		if got, err := RenderMockTemplate(template, req); !errors.Is(err, ErrMockResponseTooLarge) || got != "" {
			t.Errorf("%s: %d bytes, %v, want ErrMockResponseTooLarge", name, len(got), err)
		}
	}
}
