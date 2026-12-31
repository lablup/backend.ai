package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
)

// refused sends body through the middleware and returns the status and the fields named.
func refused(t *testing.T, r problem.Removed, body string) (int, []string) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	w := httptest.NewRecorder()
	problem.RejectFields(r)(next).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/things", strings.NewReader(body)))
	if w.Code == http.StatusNoContent {
		return w.Code, nil
	}
	var out problem.Body
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var fields []string
	if out.Data != nil {
		for _, e := range out.Data.Errors {
			fields = append(fields, e.Field)
		}
	}
	return w.Code, fields
}

func TestRejectFields(t *testing.T) {
	top := problem.Removed{Method: http.MethodPost, Message: "not taken", Fields: []string{"old"}}
	inner := problem.Removed{Method: http.MethodPost, Message: "not taken", Fields: []string{"old", "gone"}, In: []string{"one.spec", "many[].spec"}}
	for _, c := range []struct {
		name   string
		r      problem.Removed
		body   string
		status int
		fields []string
	}{
		{"top level", top, `{"Old":null}`, 400, nil},
		{"top level below", top, `{"one":{"old":1}}`, 204, nil},
		{"inner null and false", inner, `{"one":{"spec":{"gone":false,"old":null}}}`, 400, []string{"one.spec.old", "one.spec.gone"}},
		{"inner items", inner, `{"Many":[{"spec":{}},{"Spec":{"OLD":1}}]}`, 400, []string{"many[1].spec.old"}},
		{"inner elsewhere", inner, `{"old":1,"one":{"old":1,"spec":null},"many":{"spec":{"old":1}}}`, 204, nil},
		{"no object", inner, `[1]`, 204, nil},
	} {
		status, fields := refused(t, c.r, c.body)
		if status != c.status || !slices.Equal(fields, c.fields) {
			t.Errorf("%s: %d %v, want %d %v", c.name, status, fields, c.status, c.fields)
		}
	}
}

// A segment `{name}` of the path stands for one segment, and a path with none is matched whole.
func TestRejectFieldsOfAPathPattern(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, c := range []struct {
		pattern, path string
		status        int
	}{
		{"/things/{thing_id}", "/things/1", 400},
		{"/things/{thing_id}", "/things", 204},
		{"/things/{thing_id}", "/things/", 204},
		{"/things/{thing_id}", "/things/1/parts", 204},
		{"/things/{thing_id}", "/others/1", 204},
		{"/things", "/things", 400},
		{"/things", "/things/1", 204},
	} {
		r := problem.Removed{Method: http.MethodPatch, Path: c.pattern, Message: "not taken", Fields: []string{"old"}}
		w := httptest.NewRecorder()
		problem.RejectFields(r)(next).ServeHTTP(w, httptest.NewRequest(http.MethodPatch, c.path, strings.NewReader(`{"old":1}`)))
		if w.Code != c.status {
			t.Errorf("%s of %s: %d, want %d", c.path, c.pattern, w.Code, c.status)
		}
	}
}
