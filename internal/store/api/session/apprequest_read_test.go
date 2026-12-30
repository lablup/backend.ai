package sessionstore_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
)

func (e *env) appRequests(t *testing.T, ctx context.Context, id entity.SessionID, in session.AppRequestSearchInput) []string {
	t.Helper()
	in.Page = firstPage()
	res, err := e.store.ListAppRequests(ctx, id, in)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range res.Items {
		out = append(out, string(r.Operation)+":"+string(r.Status))
	}
	if res.Total != len(out) {
		t.Errorf("total = %d of %d rows", res.Total, len(out))
	}
	return out
}

// A request is read by the READ of its session: a user without it has an empty search and is
// refused the get, and the search of a session answers no request of another.
func TestAppRequestsAreReadWithTheReadOfTheSession(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	other, _ := e.appsOfNew(t, "other", nil)
	e.set(t, other.UUID(), `UPDATE sessions SET state = 'running', terminated_at = NULL WHERE id = $1`)
	start, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd", Environ: []session.EnvironInput{{Key: "A", Value: "1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.StartApp(e.admin, other, session.StartAppInput{Name: "ttyd"}); err != nil {
		t.Fatal(err)
	}
	reader := e.member(t, "project", e.Project)
	if got, want := e.appRequests(t, reader, id, session.AppRequestSearchInput{}), []string{"start:pending"}; !slices.Equal(got, want) {
		t.Errorf("requests = %v, want %v", got, want)
	}
	got, err := e.store.GetAppRequest(reader, start.ID)
	if err != nil || got.ID != start.ID || got.SessionID != id || got.Status != session.AppRequestPending || !slices.Equal(got.EnvironNames(), []string{"A"}) {
		t.Errorf("get = %s %s %v, %v", got.ID, got.Status, got.EnvironNames(), err)
	}

	if _, err := e.store.StopApp(e.admin, id, "ttyd"); err != nil {
		t.Fatal(err)
	}
	if got, want := e.appRequests(t, reader, id, session.AppRequestSearchInput{}), []string{"stop:pending", "start:superseded"}; !slices.Equal(got, want) {
		t.Errorf("requests = %v, want the newest first %v", got, want)
	}

	stranger, _ := userCtx(rbac.User, e.NewUser(t))
	if got := e.appRequests(t, stranger, id, session.AppRequestSearchInput{}); len(got) != 0 {
		t.Errorf("requests of a user without the READ = %v, want none", got)
	}
	_, err = e.store.GetAppRequest(stranger, start.ID)
	wantKind(t, err, errcode.InvalidInput)
	_, err = e.store.GetAppRequest(reader, entity.NewFieldID[session.AppRequestKind](uuid.Must(uuid.NewV7())))
	wantKind(t, err, errcode.InvalidInput)
}

func TestAppRequestsAreFilteredAndOrdered(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	if _, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.StopApp(e.admin, id, "ttyd"); err != nil {
		t.Fatal(err)
	}
	superseded, stop, name := session.AppRequestSuperseded, session.AppStop, "jupyter"
	ascending := []query.Order[session.AppRequestOrderField]{{Field: session.AppRequestOrderCreatedAt, Direction: query.Asc}}
	for label, tt := range map[string]struct {
		in   session.AppRequestSearchInput
		want []string
	}{
		"ascending": {session.AppRequestSearchInput{Order: ascending}, []string{"start:superseded", "stop:pending"}},
		"status": {session.AppRequestSearchInput{Filter: session.AppRequestFilter{
			Status: &query.EnumFilter[session.AppRequestStatus]{Equals: &superseded},
		}}, []string{"start:superseded"}},
		"operation": {session.AppRequestSearchInput{Filter: session.AppRequestFilter{
			Operation: &query.EnumFilter[session.AppOperation]{Equals: &stop},
		}}, []string{"stop:pending"}},
		"app name": {session.AppRequestSearchInput{Filter: session.AppRequestFilter{AppName: &query.StringFilter{Equals: &name}}}, []string{}},
	} {
		if got := e.appRequests(t, e.admin, id, tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("%s: requests = %v, want %v", label, got, tt.want)
		}
	}
	spec, orders := sessionstore.AppRequestSearchOf(e.store)
	searchtest.CheckOrderIndexes(t, e.Pool, spec, orders)
}
