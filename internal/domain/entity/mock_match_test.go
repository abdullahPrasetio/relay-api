package entity

import "testing"

func TestNormalizeMockPath(t *testing.T) {
	cases := map[string]string{
		"":                 "/",
		"/":                "/",
		"orders":           "/orders",
		"/orders/":         "/orders",
		"//orders//1//":    "/orders/1",
		"/orders/1?x=2":    "/orders/1",
		"/orders/1#frag":   "/orders/1",
		"  /orders/{id}  ": "/orders/{id}",
	}
	for in, want := range cases {
		if got := NormalizeMockPath(in); got != want {
			t.Errorf("NormalizeMockPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMockEndpointMatchesPath(t *testing.T) {
	mock := MockEndpoint{Path: "/orders/{id}/items"}
	cases := []struct {
		path  string
		want  bool
		exact bool
	}{
		{"/orders/42/items", true, false},
		{"/orders/42/items/", true, false},
		{"/orders/42/items/7", false, false},
		{"/orders/items", false, false},
		{"/customers/42/items", false, false},
	}
	for _, tc := range cases {
		got, exact := mock.MatchesPath(tc.path)
		if got != tc.want || exact != tc.exact {
			t.Errorf("MatchesPath(%q) = (%v, %v), want (%v, %v)", tc.path, got, exact, tc.want, tc.exact)
		}
	}

	literal := MockEndpoint{Path: "/orders/42"}
	got, exact := literal.MatchesPath("/orders/42")
	if !got || !exact {
		t.Errorf("literal path should match exactly, got (%v, %v)", got, exact)
	}
}

func TestMockEndpointParamNeedsValue(t *testing.T) {
	mock := MockEndpoint{Path: "/orders/{id}"}
	if matched, _ := mock.MatchesPath("/orders/"); matched {
		t.Error("an empty segment must not match a {param}")
	}
	if matched, _ := mock.MatchesPath("/orders"); matched {
		t.Error("a shorter path must not match a {param}")
	}
	if matched, _ := mock.MatchesPath("/orders/a/b"); matched {
		t.Error("a {param} must match exactly one segment")
	}
}
