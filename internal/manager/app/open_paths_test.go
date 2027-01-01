package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/buildinfo"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	globalsettingsstore "github.com/lablup/backend.ai/internal/store/api/globalsettings"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	storagegroupstore "github.com/lablup/backend.ai/internal/store/api/storagegroup"
)

// openSlot mounts GET and POST on /api/open/x and lists only the GET as open.
type openSlot struct{ emptySlot }

func (openSlot) mount(mux *http.ServeMux, _ string, _ *validate.Validator) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	mux.HandleFunc("GET /api/open/x", ok)
	mux.HandleFunc("POST /api/open/x", ok)
	mux.HandleFunc("GET /api/closed/x", ok)
}

func (openSlot) connect(*resolver.Resolver) error { return nil }

func (openSlot) openPaths() []string { return []string{"GET /api/open/x"} }

type denyAll struct{}

func (denyAll) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized)
}

func TestNewHandlerServesAnOpenPathWithoutAuthentication(t *testing.T) {
	t.Parallel()
	st := stores{
		domain:    &domainstore.Store{},
		history:   &historystore.Store{},
		entityExt: &entityextstore.Store{},
		storage:   &storagegroupstore.Store{},
		slots:     []slot{openSlot{}},
	}
	h, err := newHandler(st, denyAll{}, serving{}, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/api/open/x", http.StatusNoContent},
		{http.MethodPost, "/api/open/x", http.StatusUnauthorized},
		{http.MethodGet, "/api/closed/x", http.StatusUnauthorized},
		{http.MethodHead, "/api/open/x", http.StatusUnauthorized},
		{http.MethodGet, "/api/open/x/", http.StatusUnauthorized},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

func TestNewHandlerServesTheManagerVersionWithoutLogin(t *testing.T) {
	t.Parallel()
	st := stores{
		domain:    &domainstore.Store{},
		history:   &historystore.Store{},
		entityExt: &entityextstore.Store{},
		storage:   &storagegroupstore.Store{},
		slots:     []slot{&managerSlot{info: buildinfo.Info{Version: "v2-1.2.3", Commit: "abc123"}}},
	}
	h, err := newHandler(st, denyAll{}, serving{}, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/manager/version", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"version":"v2-1.2.3"`) || !strings.Contains(rec.Body.String(), `"commit":"abc123"`) {
		t.Fatalf("GET version = %d %s, want 200 with the version and the commit", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, graphQLPath, strings.NewReader(`{"query":"{ managerVersion { version commit } }"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GraphQL without login = %d, want 401", rec.Code)
	}
}

func TestNewHandlerRejectsTheGlobalSettingsWithoutLogin(t *testing.T) {
	t.Parallel()
	st := stores{
		domain:    &domainstore.Store{},
		history:   &historystore.Store{},
		entityExt: &entityextstore.Store{},
		storage:   &storagegroupstore.Store{},
		slots:     []slot{&globalSettingsSlot{store: &globalsettingsstore.Store{}}},
	}
	h, err := newHandler(st, denyAll{}, serving{}, resolver.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v2/global-settings", ""},
		{http.MethodPost, "/api/admin/gql", `{"query":"{ globalSettings { maxAccessTokenLifetimeDays } }"}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", c.method, c.path, rec.Code)
		}
	}
}
