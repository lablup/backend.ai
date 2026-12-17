package workersession_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// environmentOf inserts an execution environment of the group and returns its id.
func environmentOf(t *testing.T, e *sessiontest.Env, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	var id uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind, resource_group_id) VALUES ($1, 'fake', $2) RETURNING id`, name, e.GroupA).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// Two environments with an agent and a session each: the kernel specs carry the environment of the
// agent of the kernel, and the router sends each kernel only to the runtime of its environment.
func TestKernelSpecsCarryTheEnvironmentOfTheAgentAndTheRouterSendsEachKernelThere(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA, envB := environmentOf(t, e, "env-a"), environmentOf(t, e, "env-b")
	agentOfA, agentOfB := agentA(), agentB()
	e.AddAgent(agentOfA, e.GroupA, 4)
	e.AddAgent(agentOfB, e.GroupA, 4)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE agents SET execution_environment_id = @env WHERE id = @id`, pgx.NamedArgs{"env": envA.UUID(), "id": agentOfA})
		e.Exec(tx, `UPDATE agents SET execution_environment_id = @env WHERE id = @id`, pgx.NamedArgs{"env": envB.UUID(), "id": agentOfB})
	})
	sessionA, kernelA := e.AddSession(e.GroupA, "on-a")
	sessionB, kernelB := e.AddSession(e.GroupA, "on-b")
	e.Tx(func(tx pgx.Tx) {
		for _, p := range []struct{ session, kernel, agent uuid.UUID }{{sessionA, kernelA, agentOfA}, {sessionB, kernelB, agentOfB}} {
			e.Exec(tx, `UPDATE sessions SET state = 'creating' WHERE id = @s`, pgx.NamedArgs{"s": p.session})
			e.Exec(tx, `UPDATE kernels SET state = 'creating', agent_id = @a WHERE id = @k`, pgx.NamedArgs{"a": p.agent, "k": p.kernel})
		}
	})

	store := newStore(t, e)
	specs, err := store.KernelRequests(t.Context(), []entity.SessionID{sid(sessionA), sid(sessionB)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*entity.ExecutionEnvironmentID{}
	for _, s := range specs {
		got[s.Name] = s.EnvironmentID
	}
	if got[kernelA.String()] == nil || *got[kernelA.String()] != envA || got[kernelB.String()] == nil || *got[kernelB.String()] != envB {
		t.Fatalf("environments of the specs = %v, want %s for %s and %s for %s", got, envA.UUID(), kernelA, envB.UUID(), kernelB)
	}

	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, environment.NewFakeEnvironment("default"), environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{
		{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: envA, Name: "env-a", Kind: executionenvironment.KindFake}},
		{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: envB, Name: "env-b", Kind: executionenvironment.KindFake}},
	}); err != nil {
		t.Fatal(err)
	}
	router := environment.NewSessionRouter(reg)
	for _, s := range specs {
		if _, err := router.CreateKernel(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := reg.Lookup(envA)
	b, _ := reg.Lookup(envB)
	fakeA, fakeB := a.Env.(*environment.FakeEnvironment), b.Env.(*environment.FakeEnvironment)
	if fakeA.Kernel.Creates(kernelA.String()) != 1 || fakeA.Kernel.Creates(kernelB.String()) != 0 ||
		fakeB.Kernel.Creates(kernelB.String()) != 1 || fakeB.Kernel.Creates(kernelA.String()) != 0 {
		t.Fatal("a kernel was created in a runtime other than the one of its environment")
	}

	targets, err := store.KernelTargets(t.Context(), []entity.KernelID{entity.NewFieldID[entity.KernelKind](kernelA), entity.NewFieldID[entity.KernelKind](kernelB)})
	if err != nil {
		t.Fatal(err)
	}
	reports, err := router.Observe(t.Context(), targets)
	if err != nil || len(reports) != 2 {
		t.Fatalf("Observe = %+v, %v", reports, err)
	}
	for _, r := range reports {
		if r.State != session.ObservedRunning {
			t.Errorf("state of %s = %s, want running", r.Name, r.State)
		}
	}

	refs, err := store.TerminateRequests(t.Context(), []entity.SessionID{sid(sessionA)})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].EnvironmentID == nil || *refs[0].EnvironmentID != envA {
		t.Fatalf("terminate refs = %+v, want the kernel of environment %s", refs, envA.UUID())
	}
}
