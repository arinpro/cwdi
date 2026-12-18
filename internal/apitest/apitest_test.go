package apitest

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func loadFixture(t *testing.T) *Spec {
	t.Helper()
	s, err := Load("testdata/spec.yaml")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return s
}

func TestLoadRejectsInvalidSpec(t *testing.T) {
	if _, err := Load("testdata/invalid.yaml"); err == nil {
		t.Fatal("Load(invalid.yaml) error = nil, want an error")
	}
}

// Load rejects a spec whose responses the contract test couldn't check:
// no body schema, or an object that allows undocumented fields.
func TestLoadRejectsLooseSpec(t *testing.T) {
	tests := []struct{ file, want string }{
		{"lint-nocontent", "GET /x 200: no content"},
		{"lint-noschema", "GET /x 200 application/json: no schema"},
		{"lint-open", "additionalProperties: false"},
		{"lint-norequired", "no required"},
		{"lint-nested", "properties.a.items: object without additionalProperties: false"},
		{"lint-allof", "allOf[0]: object without additionalProperties: false"},
		{"lint-optional", "schema: property b is optional"},
		{"lint-default", `GET /x: response "default" is not a status code`},
		{"lint-range", `GET /x: response "4XX" is not a status code`},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			_, err := Load("testdata/" + tc.file + ".yaml")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load(%s) error = %v, want one mentioning %q", tc.file, err, tc.want)
			}
		})
	}
}

// WrongMethod picks a method the path doesn't serve, so a 405 probe never
// hits a real operation.
func TestWrongMethod(t *testing.T) {
	spec, err := Load("testdata/methods.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/a": "DELETE", "/b": "PATCH", "/c": "GET"} {
		if got := spec.WrongMethod(path); got != want {
			t.Errorf("WrongMethod(%s) = %s, want %s", path, got, want)
		}
	}
}

func TestOperations(t *testing.T) {
	got := loadFixture(t).Operations()
	want := []Operation{
		{Method: "GET", Path: "/items/{id}", Statuses: []int{200, 413}},
		{Method: "GET", Path: "/ping", Statuses: []int{200}},
	}
	if len(got) != len(want) {
		t.Fatalf("Operations() = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].Route() != want[i].Route() || !slices.Equal(got[i].Statuses, want[i].Statuses) {
			t.Errorf("Operations()[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func response(status int, contentType, requestID, body string) *http.Response {
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	if requestID != "" {
		h.Set("X-Request-ID", requestID)
	}
	return &http.Response{StatusCode: status, Header: h, Body: http.NoBody}
}

func withHeader(r *http.Response, k, v string) *http.Response {
	r.Header.Set(k, v)
	return r
}

func TestCheck(t *testing.T) {
	s := loadFixture(t)
	tests := []struct {
		name    string
		route   string
		resp    *http.Response
		body    string
		wantErr string // "" means valid
	}{
		{"documented response passes", "GET /items/{id}",
			response(200, "application/json", "abc", ""), `{"name":"x"}`, ""},
		{"text with charset passes", "GET /items/{id}",
			response(413, "text/plain; charset=utf-8", "abc", ""), "Request Entity Too Large\n", ""},
		{"undocumented field fails", "GET /items/{id}",
			response(200, "application/json", "abc", ""), `{"name":"x","extra":1}`, "extra"},
		{"missing required field fails", "GET /items/{id}",
			response(200, "application/json", "abc", ""), `{}`, "name"},
		{"wrong type fails", "GET /items/{id}",
			response(200, "application/json", "abc", ""), `{"name":1}`, "name"},
		{"undocumented header fails", "GET /ping",
			withHeader(response(200, "text/plain", "", ""), "X-Debug", "1"), "pong", "header X-Debug is not documented"},
		{"standard headers pass", "GET /ping",
			withHeader(withHeader(response(200, "text/plain", "", ""), "Date", "x"), "X-Content-Type-Options", "nosniff"), "pong", ""},
		{"missing X-Request-ID fails", "GET /items/{id}",
			response(200, "application/json", "", ""), `{"name":"x"}`, "X-Request-ID"},
		{"undocumented status fails", "GET /ping",
			response(503, "text/plain", "", ""), "down", "status 503 is not documented for GET /ping"},
		{"unknown route fails", "GET /nope",
			response(200, "text/plain", "", ""), "", "GET /nope is not in the spec"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := s.Check(t.Context(), tc.route, tc.resp, []byte(tc.body))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("Check() error = %v, want nil", err)
			case tc.wantErr != "" && err == nil:
				t.Errorf("Check() error = nil, want one mentioning %q", tc.wantErr)
			case tc.wantErr != "" && !strings.Contains(err.Error(), tc.wantErr):
				t.Errorf("Check() error = %v, want one mentioning %q", err, tc.wantErr)
			}
		})
	}
}

func TestSourceRoutes(t *testing.T) {
	got, err := SourceRoutes("testdata/src/ok")
	if err != nil {
		t.Fatalf("SourceRoutes() error = %v", err)
	}
	want := []string{"GET /items/{id}", "GET /ping", "POST /items"}
	if !slices.Equal(got, want) {
		t.Errorf("SourceRoutes() = %q, want %q", got, want)
	}
}

// ServeMux syntax with no OpenAPI form is written the way the spec writes
// the same path.
func TestSourceRoutesNormalisesPatterns(t *testing.T) {
	got, err := SourceRoutes("testdata/src/patterns")
	if err != nil {
		t.Fatalf("SourceRoutes() error = %v", err)
	}
	want := []string{"GET /", "GET /files/{path}", "GET /static/"}
	if !slices.Equal(got, want) {
		t.Errorf("SourceRoutes() = %q, want %q", got, want)
	}
}

func TestSourceRoutesRejects(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"testdata/src/nonliteral", "not a string literal"},
		{"testdata/src/nonliteralhandle", "not a string literal"},
		{"testdata/src/nomethod", `"/any-method" has no method`},
		{"testdata/src/hostpattern", `"GET example.com/x" has a host`},
	}
	for _, tc := range tests {
		t.Run(tc.dir, func(t *testing.T) {
			_, err := SourceRoutes(tc.dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("SourceRoutes(%s) error = %v, want one mentioning %q", tc.dir, err, tc.want)
			}
		})
	}
}
