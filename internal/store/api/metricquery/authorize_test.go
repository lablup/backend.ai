package metricquerystore_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	metricquerystore "github.com/lablup/backend.ai/internal/store/api/metricquery"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("err = %v, want the error code %s", err, want)
	}
}

// txRecorder keeps the transaction of every read of the permission graph and of the data source.
type txRecorder struct {
	rbacstore.PermissionReader
	sources         *fakeSources
	owned, governed []pgx.Tx
	read            []pgx.Tx
}

func (r *txRecorder) Owned(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	r.owned = append(r.owned, tx)
	return r.PermissionReader.Owned(ctx, tx, p, ids)
}

func (r *txRecorder) Governed(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	r.governed = append(r.governed, tx)
	return r.PermissionReader.Governed(ctx, tx, p, q)
}

func (r *txRecorder) ConnectionIn(ctx context.Context, tx pgx.Tx, id datasourceentity.DataSourceID) (datasource.Connection, bool, error) {
	r.read = append(r.read, tx)
	return r.sources.ConnectionIn(ctx, tx, id)
}

// The decision of the scope, that of the sessions and the read of the secret are of one
// transaction, and the sessions of a page are decided by one read of the permission graph.
func TestTheSessionsOfAScopeAreDecidedInOneTransaction(t *testing.T) {
	e := newEnv(t)
	var mine []entity.SessionID
	for range 5 {
		mine = append(mine, e.session(e.member))
	}
	e.session(e.owner)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.env.Pools.Primary())
	if err != nil {
		t.Fatal(err)
	}
	rec := &txRecorder{PermissionReader: rbacstore.NewReader(), sources: e.sources}
	pipe := e.env
	pipe.Gate = rbacstore.NewGate(rec, singletons)
	store, err := metricquerystore.New(metricquerystore.Deps{Pipeline: pipe, Sources: rec})
	if err != nil {
		t.Fatal(err)
	}
	e.store = store
	member := e.as(e.member, rbac.User, entity.NewID[entity.UserKind](e.member).Runtime())

	got, err := e.authorize(member, sessionmetric.Request{Scope: e.projectScope()})
	if err != nil || !got.Partial || len(got.Sessions) != len(mine) {
		t.Fatalf("got = %+v, %v", got, err)
	}
	for _, id := range mine {
		if !slices.Contains(got.Sessions, id) {
			t.Fatalf("%s is missing", id.UUID())
		}
	}
	// One read for the sessions of the scope, one for the page of 6 sessions and one for the
	// deployments of the scope.
	if len(rec.governed) != 2 || len(rec.owned) != 1 || len(rec.read) != 1 {
		t.Fatalf("governed = %d, owned = %d, sources = %d, want 2, 1, 1", len(rec.governed), len(rec.owned), len(rec.read))
	}
	if rec.owned[0] != rec.governed[0] || rec.governed[1] != rec.governed[0] || rec.read[0] != rec.governed[0] {
		t.Fatal("the decisions and the read are not of one transaction")
	}
}

// A user that reads no session of a project and a project that does not exist get the same answer
// and read the same data source.
func TestNoReadableSessionAndNoScopeAreTheSame(t *testing.T) {
	e := newEnv(t)
	e.session(e.owner)
	outsider := e.as(e.outsider, rbac.User)
	ask := func(scope sessionmetric.Scope) (sessionmetric.Grant, []datasourceentity.DataSourceID) {
		e.sources.reads = nil
		got, err := e.authorize(outsider, sessionmetric.Request{Scope: scope})
		if err != nil {
			t.Fatal(err)
		}
		return got, e.sources.reads
	}
	grant, reads := ask(e.projectScope())
	missing, missingReads := ask(sessionmetric.Scope{Kind: sessionmetric.ScopeProject, ID: uuid.Must(uuid.NewV7())})
	if !grant.Partial || len(grant.Sessions) != 0 || !reflect.DeepEqual(grant, missing) || !slices.Equal(reads, missingReads) {
		t.Fatalf("grant = %+v %v, missing = %+v %v", grant, reads, missing, missingReads)
	}
}

func TestTheCodesOfARefusal(t *testing.T) {
	e := newEnv(t)
	mine := e.session(e.member)
	e.session(e.member)
	outsider := e.as(e.outsider, rbac.User)
	missing := uuid.Must(uuid.NewV7())
	for scope, code := range map[sessionmetric.Scope]string{
		{Kind: sessionmetric.ScopeSession, ID: mine.UUID()}:   "session_read_forbidden",
		{Kind: sessionmetric.ScopeDeployment, ID: missing}:    "deployment_read_forbidden",
		{Kind: sessionmetric.ScopeAgent, ID: missing}:         "session-metric_read_forbidden",
		{Kind: sessionmetric.ScopeResourceGroup, ID: e.group}: "session-metric_read_forbidden",
		{Kind: sessionmetric.ScopeGlobal}:                     "session-metric_read_forbidden",
	} {
		_, err := e.authorize(outsider, sessionmetric.Request{Scope: scope})
		wantCode(t, err, code)
	}
	for scope, code := range map[agentmetric.Scope]string{
		{Kind: agentmetric.ScopeAgent, ID: missing}:         "agent_read_forbidden",
		{Kind: agentmetric.ScopeResourceGroup, ID: e.group}: "agent_read_forbidden",
		{Kind: agentmetric.ScopeGlobal}:                     "agent-metric_read_forbidden",
	} {
		_, err := e.store.AuthorizeAgents(outsider, agentmetric.Request{Scope: scope})
		wantCode(t, err, code)
	}
	_, err := e.authorize(outsider, sessionmetric.Request{Scope: e.projectScope(), MaxSessions: 200, MaxScanned: 1})
	wantCode(t, err, "session-metric_read_bad-request")
}
