package workernetwork_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	workernetwork "github.com/lablup/backend.ai/internal/store/worker/network"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

func id() uuid.UUID { return uuid.Must(uuid.NewV7()) }

type fixture struct {
	e       *sessiontest.Env
	store   *workernetwork.Store
	network uuid.UUID
}

// newFixture returns a network in `creating` that a session names, with the agents given: each
// agent is of the environment of the same index (a nil one reported no environment) and runs one
// kernel of the session. A nil agent leaves the kernel with no agent.
func newFixture(t *testing.T, e *sessiontest.Env, stored *uuid.UUID, agents ...*uuid.UUID) fixture {
	t.Helper()
	store, err := workernetwork.New(e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{e: e, store: store, network: id()}
	session, first := e.AddSession(e.GroupA, "with-network")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO networks (id, name, driver, project_id, state, state_changed_at, execution_environment_id)
			VALUES (@n, @name, 'bridge', @project, 'creating', now(), @env)`,
			pgx.NamedArgs{"n": f.network, "name": "net-" + f.network.String(), "project": e.Project, "env": stored})
		e.Exec(tx, `UPDATE sessions SET network_id = @n WHERE id = @s`, pgx.NamedArgs{"n": f.network, "s": session})
	})
	kernels := []uuid.UUID{first}
	for i := 1; i < len(agents); i++ {
		kernels = append(kernels, e.AddKernel(session, i+1))
	}
	for i, env := range agents {
		if env == nil {
			continue
		}
		agent := id()
		e.AddAgent(agent, e.GroupA, 4)
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE agents SET execution_environment_id = @env WHERE id = @a`, pgx.NamedArgs{"env": *env, "a": agent})
			e.Exec(tx, `UPDATE kernels SET agent_id = @a WHERE id = @k`, pgx.NamedArgs{"a": agent, "k": kernels[i]})
		})
	}
	return f
}

func (f fixture) stored(t *testing.T) *uuid.UUID {
	t.Helper()
	var env *uuid.UUID
	if err := f.e.Pool.QueryRow(t.Context(), `SELECT execution_environment_id FROM networks WHERE id = $1`, f.network).Scan(&env); err != nil {
		t.Fatal(err)
	}
	return env
}

// asked is what Requests returns for the network, with the environment as a UUID.
type asked struct {
	env     *uuid.UUID
	mixed   bool
	pending bool
}

func (f fixture) request(t *testing.T, create bool) asked {
	t.Helper()
	reqs, err := f.store.Requests(t.Context(), []entity.NetworkID{entity.NewID[entity.NetworkKind](f.network)}, create)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("Requests = %+v, %v", reqs, err)
	}
	out := asked{mixed: reqs[0].Mixed, pending: reqs[0].Pending}
	if reqs[0].EnvironmentID != nil {
		v := reqs[0].EnvironmentID.UUID()
		out.env = &v
	}
	return out
}

func environment(t *testing.T, e *sessiontest.Env, name string) uuid.UUID {
	t.Helper()
	var env uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ($1, 'fake', $2) RETURNING id`, name, e.GroupA).Scan(&env); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestACreateStoresTheEnvironmentOfTheKernelsAndAPurgeReadsTheStoredOne(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA := environment(t, e, "env-a")
	f := newFixture(t, e, nil, &envA, &envA)
	if got := f.request(t, false); got != (asked{}) {
		t.Fatalf("a purge request = %+v, want no environment: the kernels are not read", got)
	}
	if f.stored(t) != nil {
		t.Fatal("a purge request stored an environment")
	}
	if got := f.request(t, true); got.env == nil || *got.env != envA || got.mixed || got.pending {
		t.Fatalf("a create request = %+v, want the environment %s", got, envA)
	}
	if got := f.stored(t); got == nil || *got != envA {
		t.Fatalf("stored = %v, want %s", got, envA)
	}
	if got := f.request(t, false); got.env == nil || *got.env != envA {
		t.Fatalf("a purge request after the create = %+v, want the stored environment", got)
	}
}

func TestACreateWithKernelsInTwoEnvironmentsIsMixedAndStoresNothing(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA, envB := environment(t, e, "env-a"), environment(t, e, "env-b")
	f := newFixture(t, e, nil, &envA, &envB)
	if got := f.request(t, true); !got.mixed || got.pending {
		t.Fatalf("request = %+v, want mixed", got)
	}
	if f.stored(t) != nil {
		t.Fatal("a mixed network stored an environment")
	}
}

func TestACreateWaitsWhileAKernelHasNoAgent(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA := environment(t, e, "env-a")
	f := newFixture(t, e, nil, &envA, nil)
	if got := f.request(t, true); got.mixed || !got.pending {
		t.Fatalf("request = %+v, want pending", got)
	}
	if f.stored(t) != nil {
		t.Fatal("a pending network stored an environment")
	}
}

func TestAStoredEnvironmentWinsOverTheKernels(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA, envB := environment(t, e, "env-a"), environment(t, e, "env-b")
	f := newFixture(t, e, &envA, &envB)
	if got := f.request(t, true); got.env == nil || *got.env != envA || got.mixed || got.pending {
		t.Fatalf("request = %+v, want the stored environment %s", got, envA)
	}
}
