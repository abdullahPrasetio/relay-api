package entity

import "testing"

func TestParseRequestTarget(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		method  string
		path    string
		ok      bool
	}{
		{
			name:    "absolute url with query",
			payload: `{"method":"POST","url":"https://api.example.com/orders/42?expand=items"}`,
			method:  "POST",
			path:    "/orders/42",
			ok:      true,
		},
		{
			name:    "relative path",
			payload: `{"path":"/v1/users"}`,
			method:  "GET",
			path:    "/v1/users",
			ok:      true,
		},
		{
			name:    "templated url",
			payload: `{"method":"put","url":"https://api.example.com/orders/{{orderId}}"}`,
			method:  "PUT",
			path:    "/orders/{orderId}",
			ok:      true,
		},
		{
			name:    "host only",
			payload: `{"url":"https://api.example.com"}`,
			method:  "GET",
			path:    "/",
			ok:      true,
		},
		{
			name:    "no url",
			payload: `{"method":"GET","name":"List"}`,
			ok:      false,
		},
		{
			name:    "invalid json",
			payload: `not json`,
			ok:      false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, ok := ParseRequestTarget([]byte(tc.payload))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if target.Method != tc.method || target.Path != tc.path {
				t.Fatalf("target = %+v, want %s %s", target, tc.method, tc.path)
			}
		})
	}
}

func TestMockPathFromURLKeepsPathOnly(t *testing.T) {
	cases := map[string]string{
		"https://x.test/a/b?c=1#frag": "/a/b",
		"https://x.test":              "/",
		"/a/b/":                       "/a/b",
		"a/b":                         "/a/b",
		"":                            "/",
	}
	for in, want := range cases {
		if got := MockPathFromURL(in); got != want {
			t.Errorf("MockPathFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}
