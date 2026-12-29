package workersession_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/groupcluster"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// environmentOf inserts an execution environment and returns its id.
func environmentOf(t *testing.T, e *sessiontest.Env, name string) entity.ExecutionEnvironmentID {
	t.Helper()
	var id uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id)
}

// onAgent is the agent a kernel runs on: the environment it reported (nil: none) and the state.
type onAgent struct {
	env   *entity.ExecutionEnvironmentID
	state string
}

// placed runs the kernel of the session on an agent of the environment (nil: an agent no environment
// reported) in the state, and returns the agent.
func placed(e *sessiontest.Env, session, kernel uuid.UUID, on onAgent) {
	e.T.Helper()
	agent := uuid.Must(uuid.NewV7())
	e.AddAgent(agent, e.GroupA, 4)
	e.Tx(func(tx pgx.Tx) {
		if on.env != nil {
			e.Exec(tx, `UPDATE agents SET execution_environment_id = @env WHERE id = @id`, pgx.NamedArgs{"env": on.env.UUID(), "id": agent})
		}
		e.Exec(tx, `UPDATE sessions SET state = @state WHERE id = @s`, pgx.NamedArgs{"state": on.state, "s": session})
		e.Exec(tx, `UPDATE kernels SET state = @state, agent_id = @a WHERE id = @k`, pgx.NamedArgs{"state": on.state, "a": agent, "k": kernel})
	})
}

func TestTerminateRequestsCarryTheEnvironmentOfTheKernelsOfTheTerminatingSessions(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA := environmentOf(t, e, "env-a")
	sessionA, kernelA := e.AddSession(e.GroupA, "on-a")
	sessionN, kernelN := e.AddSession(e.GroupA, "on-none")
	placed(e, sessionA, kernelA, onAgent{&envA, "terminating"})
	placed(e, sessionN, kernelN, onAgent{nil, "terminating"})
	refs, err := newStore(t, e).TerminateRequests(t.Context(), []entity.SessionID{sid(sessionA), sid(sessionN)})
	if err != nil || len(refs) != 2 {
		t.Fatalf("TerminateRequests = %+v, %v, want the two terminating kernels", refs, err)
	}
	for _, r := range refs {
		switch r.SessionID {
		case sid(sessionA):
			if r.EnvironmentID == nil || *r.EnvironmentID != envA {
				t.Errorf("the kernel on the agent of %s has the environment %v", envA.UUID(), r.EnvironmentID)
			}
		case sid(sessionN):
			if r.EnvironmentID != nil {
				t.Errorf("the kernel on an agent no environment reported has the environment %v", r.EnvironmentID)
			}
		}
	}
}

// The kernel specs carry the node label values the resource group of the session selects in the
// cluster of the agent of each kernel, in their order; a kernel on an agent of another cluster or
// of none has no values.
func TestTheKernelSpecsCarryTheNodeLabelValuesOfTheResourceGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	selected, other := environmentOf(t, e, "selected"), environmentOf(t, e, "other")
	group := entity.NewID[entity.ResourceGroupKind](e.GroupA)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE execution_environments SET node_label_key = 'pool' WHERE id = @id`, pgx.NamedArgs{"id": selected.UUID()})
		selection := groupcluster.Selection{Group: group, Cluster: selected, Values: []string{"b", "a"}}
		if err := groupcluster.New().Set(t.Context(), tx, selection, errcode.Update); err != nil {
			t.Fatal(err)
		}
	})
	want, keys := map[string][]string{}, map[string]string{}
	var ids []entity.SessionID
	for name, c := range map[string]struct {
		env    *entity.ExecutionEnvironmentID
		values []string
	}{"selected": {&selected, []string{"b", "a"}}, "other": {&other, nil}, "none": {nil, nil}} {
		session, kernel := e.AddSession(e.GroupA, name)
		placed(e, session, kernel, onAgent{c.env, "creating"})
		want[kernel.String()] = c.values
		if name == "selected" {
			keys[kernel.String()] = "pool"
		}
		ids = append(ids, sid(session))
	}
	specs, err := newStore(t, e).KernelRequests(t.Context(), ids)
	if err != nil || len(specs) != len(want) {
		t.Fatalf("KernelRequests = %+v, %v, want %d kernels", specs, err, len(want))
	}
	for _, s := range specs {
		if !slices.Equal(s.NodeLabelValues, want[s.Name]) {
			t.Errorf("node label values of %s = %v, want %v", s.Name, s.NodeLabelValues, want[s.Name])
		}
		if key := keys[s.Name]; s.NodeLabelKey != key {
			t.Errorf("node label key of %s = %q, want %q", s.Name, s.NodeLabelKey, key)
		}
	}
}

// The kernel specs exclude the nodes of the agents of another resource group whose label value the
// group of the session selects.
func TestTheKernelSpecsExcludeTheNodesOfTheAgentsOfOtherResourceGroups(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	envA := environmentOf(t, e, "env-a")
	group := entity.NewID[entity.ResourceGroupKind](e.GroupA)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE execution_environments SET node_label_key = 'pool' WHERE id = @id`, pgx.NamedArgs{"id": envA.UUID()})
		selection := groupcluster.Selection{Group: group, Cluster: envA, Values: []string{"a"}}
		if err := groupcluster.New().Set(t.Context(), tx, selection, errcode.Update); err != nil {
			t.Fatal(err)
		}
	})
	session, kernel := e.AddSession(e.GroupA, "s")
	placed(e, session, kernel, onAgent{&envA, "creating"})
	other := uuid.Must(uuid.NewV7())
	for node, a := range map[string]struct {
		group uuid.UUID
		value string
	}{"relabeled": {other, "a"}, "other-value": {other, "z"}, "own": {e.GroupA, "a"}} {
		id := uuid.Must(uuid.NewV7())
		e.AddAgent(id, a.group, 4)
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE agents SET name = @n, execution_environment_id = @env, node_label_value = @v WHERE id = @id`,
				pgx.NamedArgs{"n": "env-a_" + node, "env": envA.UUID(), "v": a.value, "id": id})
		})
	}
	specs, err := newStore(t, e).KernelRequests(t.Context(), []entity.SessionID{sid(session)})
	if err != nil || len(specs) != 1 {
		t.Fatalf("KernelRequests = %+v, %v, want the kernel", specs, err)
	}
	if got := specs[0].ExcludedNodes; !slices.Equal(got, []string{"relabeled"}) {
		t.Errorf("excluded nodes = %v, want relabeled", got)
	}
}
