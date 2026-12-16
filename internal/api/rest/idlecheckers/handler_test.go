package idlecheckersrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	idlecheckersrest "github.com/lablup/backend.ai/internal/api/rest/idlecheckers"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fake answers the operations the tests call. The rest are nil and panic when called.
type fake struct {
	idlecheckerapi.Ops
	createErr error
	created   idlechecker.CreateInput
	linked    idlechecker.Pair
}

func (f *fake) Create(_ context.Context, in idlechecker.CreateInput) (idlechecker.IdleChecker, error) {
	f.created = in
	return idlechecker.IdleChecker{}, f.createErr
}

func (f *fake) GlobalSearch(context.Context, idlechecker.SearchInput) (query.Result[idlechecker.IdleChecker], error) {
	return query.Result[idlechecker.IdleChecker]{Items: []idlechecker.IdleChecker{}}, nil
}

func (f *fake) Types(context.Context) ([]entityext.Description, error) {
	return []entityext.Description{}, nil
}

func (f *fake) Link(_ context.Context, pair idlechecker.Pair, _ bool) (idlechecker.Binding, error) {
	f.linked = pair
	return idlechecker.Binding{IdleCheckerID: pair.IdleCheckerID, ScopeType: pair.ScopeType, ScopeID: pair.ScopeID}, nil
}

func (f *fake) Unlink(_ context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return f.Link(context.Background(), pair, true)
}

func (f *fake) Enable(_ context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return f.Link(context.Background(), pair, true)
}

func (f *fake) Disable(_ context.Context, pair idlechecker.Pair) (idlechecker.Binding, error) {
	return f.Link(context.Background(), pair, false)
}

func newAPI(f *fake) *http.ServeMux {
	mux := http.NewServeMux()
	idlecheckersrest.Mount(mux, "/api", f, validate.New())
	return mux
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

const createBody = `{"name":"idle","type":"network_timeout","settings":{"threshold_seconds":600},"target_session_types":["interactive"],"initial_grace_period_seconds":0}`

func TestCreateAnswersInvalidInputWith400(t *testing.T) {
	f := &fake{createErr: idlecheckerapi.InvalidInput(errcode.Create, "the settings are not valid")}
	status, _ := do(newAPI(f), http.MethodPost, "/idle-checkers", createBody)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	if f.created.Name != "idle" || f.created.Type != "network_timeout" {
		t.Errorf("input = %+v", f.created)
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	mux := newAPI(&fake{})
	for _, b := range []string{`{}`, `{"name":"","type":"t","settings":{},"target_session_types":["batch"],"initial_grace_period_seconds":0}`} {
		if status, _ := do(mux, http.MethodPost, "/idle-checkers", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

// The routes of the tag are served: each answers 2xx, not 404 (no route) or 501 (not implemented).
func TestTheRoutesAreServed(t *testing.T) {
	f := &fake{}
	mux := newAPI(f)
	scope := newID()
	link := `{"idle_checker_id":"` + newID() + `"}`
	for name, c := range map[string]struct{ method, path, body string }{
		"create":               {http.MethodPost, "/idle-checkers", createBody},
		"search":               {http.MethodPost, "/idle-checkers/search", `{}`},
		"types":                {http.MethodGet, "/idle-checkers/types", ""},
		"link to a domain":     {http.MethodPost, "/domains/" + scope + "/idle-checkers/link", link},
		"link to a project":    {http.MethodPost, "/projects/" + scope + "/idle-checkers/link", link},
		"link to a group":      {http.MethodPost, "/resource-groups/" + scope + "/idle-checkers/link", link},
		"link to a user":       {http.MethodPost, "/users/" + scope + "/idle-checkers/link", link},
		"unlink from a domain": {http.MethodPost, "/domains/" + scope + "/idle-checkers/unlink", link},
		"enable on a project":  {http.MethodPost, "/projects/" + scope + "/idle-checkers/enable", link},
		"disable on a user":    {http.MethodPost, "/users/" + scope + "/idle-checkers/disable", link},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := do(mux, c.method, c.path, c.body)
			if status >= http.StatusMultipleChoices {
				t.Fatalf("status = %d, body = %v", status, body)
			}
		})
	}
	if f.linked.ScopeID.String() != scope {
		t.Errorf("linked = %+v, want scope %s", f.linked, scope)
	}
}
