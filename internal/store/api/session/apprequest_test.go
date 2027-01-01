package sessionstore_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// keepAudit keeps the entries of the operations.
type keepAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (k *keepAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.entries = append(k.entries, e)
	return nil
}

// runningSession makes a running session with the built-in terminal.
func (e *env) runningSession(t *testing.T) entity.SessionID {
	t.Helper()
	e.provision(t)
	e.allowDefaultGroup(t)
	id, _ := e.appsOfNew(t, "apps", nil)
	e.set(t, id.UUID(), `UPDATE sessions SET state = 'running', terminated_at = NULL WHERE id = $1`)
	return id
}

func (e *env) requestStatuses(t *testing.T) []string {
	t.Helper()
	rows, err := e.Pool.Query(t.Context(), `SELECT operation || ':' || status FROM session_app_requests ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAStopSupersedesThePendingStartOfTheApp(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	start, err := e.store.StartApp(e.admin, id, session.StartAppInput{
		Name:      "ttyd",
		Arguments: []session.AppArgument{{Name: "--port", Values: []string{"1"}}, {Name: "--once"}},
		Environ:   []session.EnvironInput{{Key: "B", Value: "2"}, {Key: "A", Value: "1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var kernel entity.KernelID
	if err := e.Pool.QueryRow(t.Context(), `SELECT id FROM kernels WHERE session_id = $1`, id).Scan(&kernel); err != nil {
		t.Fatal(err)
	}
	if start.Status != session.AppRequestPending || start.Operation != session.AppStart || start.KernelID != kernel || start.SessionID != id {
		t.Errorf("start = %s %s of kernel %s, want a pending start of kernel %s", start.Status, start.Operation, start.KernelID, kernel)
	}
	if got := start.EnvironNames(); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("environ names = %v", got)
	}
	if got := start.ArgumentNames(); !slices.Equal(got, []string{"--port", "--once"}) {
		t.Errorf("argument names = %v", got)
	}
	// A request the worker is handling is not superseded.
	e.Exec(t, `UPDATE session_app_requests SET status = 'running'`)
	if _, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd"}); err != nil {
		t.Fatal(err)
	}
	stop, err := e.store.StopApp(e.admin, id, "ttyd")
	if err != nil || stop.Status != session.AppRequestPending {
		t.Fatalf("stop = %s, %v, want pending", stop.Status, err)
	}
	if got, want := e.requestStatuses(t), []string{"start:running", "start:superseded", "stop:pending"}; !slices.Equal(got, want) {
		t.Errorf("requests = %v, want %v", got, want)
	}
}

// A session that ran again has an earlier main kernel beside the current one.
func TestAnAppRequestIsForTheCurrentMainKernel(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	// The earlier kernel sorts first, so that a read of every kernel takes it.
	e.Exec(t, `UPDATE kernels SET is_current = false`)
	var current uuid.UUID
	e.Scan(t, &current, `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, main_gid, supplementary_gids, state, state_changed_at, updated_at)
		SELECT session_id, kernel_group_id, cluster_idx, local_rank + 1, cluster_hostname, uid, main_gid, supplementary_gids, 'running', now(), now() FROM kernels RETURNING id`)
	got, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd"})
	if err != nil {
		t.Fatal(err)
	}
	if got.KernelID.UUID() != current {
		t.Errorf("kernel = %s, want the current kernel %s", got.KernelID, current)
	}
}

func TestAppRequestsAreRefusedWithoutWritingOrShowingValues(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	recorded := &keepAudit{}
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.Pool, nil, nil, ""), Gate: sessionstoretest.NewFixture(t, e.Pool).Gate(), Audit: recorded, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   e.wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	const secret = "s3cr3t-value"
	start := func(ctx context.Context, name, key string) error {
		_, err := store.StartApp(ctx, id, session.StartAppInput{
			Name: name, Arguments: []session.AppArgument{{Name: "--token", Values: []string{secret}}},
			Environ: []session.EnvironInput{{Key: key, Value: secret}},
		})
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("the error holds a value: %v", err)
		}
		return err
	}
	reader := e.member(t, "project", e.Project)
	wantKind(t, start(reader, "ttyd", "A"), errcode.Forbidden)
	_, err = store.StopApp(reader, id, "ttyd")
	wantKind(t, err, errcode.Forbidden)
	wantKind(t, start(e.admin, "jupyter", "A"), errcode.InvalidInput)
	_, err = store.StopApp(e.admin, id, "jupyter")
	wantKind(t, err, errcode.InvalidInput)
	wantKind(t, start(e.admin, "ttyd", kernelentrypoint.EnvUID), errcode.InvalidInput)
	for _, state := range []string{"pending", "terminated"} {
		e.set(t, id.UUID(), `UPDATE sessions SET state = '`+state+`', terminated_at = CASE WHEN '`+state+`' = 'terminated' THEN now() END WHERE id = $1`)
		wantKind(t, start(e.admin, "ttyd", "A"), errcode.Conflict)
		_, err = store.StopApp(e.admin, id, "ttyd")
		wantKind(t, err, errcode.Conflict)
	}
	if got := e.requestStatuses(t); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	if got := e.wake.appCount(); got != 0 {
		t.Errorf("wake-ups of refused requests = %d, want none", got)
	}
	e.set(t, id.UUID(), `UPDATE sessions SET state = 'running', terminated_at = NULL WHERE id = $1`)
	if err := start(e.admin, "ttyd", "A"); err != nil {
		t.Fatal(err)
	}
	if got := e.wake.appCount(); got != 1 {
		t.Errorf("wake-ups after a start = %d, want 1", got)
	}
	if _, err := store.StopApp(e.admin, id, "ttyd"); err != nil {
		t.Fatal(err)
	}
	if got := e.wake.appCount(); got != 2 {
		t.Errorf("wake-ups after a stop = %d, want 2", got)
	}
	if len(recorded.entries) == 0 {
		t.Fatal("no audit entry")
	}
	for _, entry := range recorded.entries {
		if strings.Contains(entry.Description, secret) {
			t.Errorf("the audit entry holds a value: %s", entry.Description)
		}
	}
}

func TestAnAppRequestIsRefusedOnASessionAskedToEnd(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	for _, desired := range []session.DesiredState{session.DesiredStopped, session.DesiredTerminated} {
		e.set(t, id.UUID(), `UPDATE sessions SET desired_state = '`+string(desired)+`' WHERE id = $1`)
		_, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd"})
		wantKind(t, err, errcode.Conflict)
		_, err = e.store.StopApp(e.admin, id, "ttyd")
		wantKind(t, err, errcode.Conflict)
	}
	if got := e.requestStatuses(t); len(got) != 0 {
		t.Fatalf("requests = %v, want none", got)
	}
	if got := e.wake.appCount(); got != 0 {
		t.Errorf("wake-ups = %d, want none", got)
	}
}

func TestConcurrentRequestsOfAnAppLeaveOnePending(t *testing.T) {
	e := newEnv(t)
	id := e.runningSession(t)
	const n = 4
	errs := make(chan error, n)
	for range n {
		go func() {
			_, err := e.store.StartApp(e.admin, id, session.StartAppInput{Name: "ttyd"})
			errs <- err
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	want := []string{"start:superseded", "start:superseded", "start:superseded", "start:pending"}
	got := e.requestStatuses(t)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("requests = %v, want one pending", got)
	}
}
