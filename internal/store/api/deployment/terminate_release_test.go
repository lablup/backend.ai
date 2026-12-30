package deploymentstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// ingressHistory is the history of the ingresses of the database as column:from>to:actor, in
// the order written.
func (e *env) ingressHistory(t *testing.T) string {
	t.Helper()
	var out string
	err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(category || ':' || coalesce(from_state, '') || '>' || to_state || ':' || actor_type, ' ' ORDER BY id), '')
		FROM transition_history WHERE target_type = 'ingress'`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// deploymentStates judges a deployment as ended once it is terminated.
type deploymentStates struct{}

func (deploymentStates) Ended(_ entity.Type, state string) bool { return state == "terminated" }

// closeAddresses removes the releasing frontends as the worker does once their routes are gone.
func (e *env) closeAddresses(t *testing.T, id entity.DeploymentID) {
	t.Helper()
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT f.id FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		WHERE b.entity_id = $1 AND f.state = 'releasing' ORDER BY f.id`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	frontends, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	for _, f := range frontends {
		err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
			_, err := claim.RemoveReleased(ctx, tx, f, deploymentStates{})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// ingressStates is the frontends of the deployment as state:desired_state of the ingress, a dash for
// an ingress with no frontend or with none requested.
func (e *env) ingressStates(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	var out string
	err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(coalesce(f.state, '-') || ':' || coalesce(i.desired_state, '-'), ',' ORDER BY i.id, f.id), '')
		FROM ingresses i LEFT JOIN ingress_frontends f ON f.ingress_id = i.id WHERE i.entity_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A termination releases the frontends in its transaction, and the purge waits for the worker.
func TestATerminationReleasesTheFrontends(t *testing.T) {
	for _, c := range []struct {
		name  string
		force bool
	}{{name: "graceful"}, {name: "forced", force: true}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{Force: c.force}); err != nil {
				t.Fatal(err)
			}
			if got := e.ingressStates(t, d.ID); got != "releasing:purged" {
				t.Fatalf("addresses = %q", got)
			}
			if got := e.ingressHistory(t); got != "desired_state:>purged:user" {
				t.Fatalf("history = %q", got)
			}
			// A request made again changes nothing and records nothing.
			if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{Force: c.force}); err != nil {
				t.Fatal(err)
			}
			e.terminateNow(t, d.ID)
			_, err = e.store.Purge(e.admin, d.ID)
			wantKind(t, err, errcode.Conflict)
			if !strings.Contains(err.Error(), "addresses of the deployment are not closed") {
				t.Fatalf("purge = %v", err)
			}
			e.closeAddresses(t, d.ID)
			if got := e.ingressStates(t, d.ID); got != "" {
				t.Fatalf("addresses after the close = %q", got)
			}
			if got := e.ingressHistory(t); got != "desired_state:>purged:user state:purging>purged:worker" {
				t.Fatalf("history after the close = %q", got)
			}
			if _, err := e.store.Purge(e.admin, d.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// An ingress with no frontend has nothing for the worker to close, so the termination deletes it.
// A request made again does so too.
func TestATerminationDeletesAnIngressWithNoAddress(t *testing.T) {
	for _, again := range []bool{false, true} {
		e := newEnv(t)
		d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
		if err != nil {
			t.Fatal(err)
		}
		if again {
			e.exec(t, `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, d.ID.UUID())
		}
		ingress := e.scan(t, `SELECT id FROM ingresses WHERE entity_id = $1`, d.ID.UUID())
		e.exec(t, `DELETE FROM ingress_frontends WHERE ingress_id = $1`, ingress)
		if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{}); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, `SELECT (SELECT count(*) FROM ingresses) + (SELECT count(*) FROM virtual_entities WHERE entity_id = $1)`, ingress); n != 0 {
			t.Fatalf("again %v: %d rows of the ingress", again, n)
		}
		if got := e.ingressHistory(t); got != "desired_state:>purged:user state:purging>purged:user" {
			t.Fatalf("again %v: history = %q", again, got)
		}
		e.terminateNow(t, d.ID)
		if _, err := e.store.Purge(e.admin, d.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A deployment that ended with an address still open, as one before a termination released them,
// says to request the termination again, which releases it.
func TestARepeatedTerminationReleasesAnAppliedFrontend(t *testing.T) {
	e := newEnv(t)
	d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE ingress_frontends SET state = 'applied', url = 'https://web'`)
	e.terminateNow(t, d.ID)
	_, err = e.store.Purge(e.admin, d.ID)
	wantKind(t, err, errcode.Conflict)
	if !strings.Contains(err.Error(), "request its termination again") {
		t.Fatalf("purge = %v", err)
	}
	if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	if got := e.ingressStates(t, d.ID); got != "releasing:purged" {
		t.Fatalf("addresses = %q", got)
	}
}

// The last address may be closed before the deployment is terminated: the ingress and its tokens
// go all the same, as the termination asked for it. So does one whose address was already being
// removed, which alone would leave the ingress and the tokens.
func TestTheIngressGoesWithItsLastAddressBeforeTheDeploymentEnded(t *testing.T) {
	for _, c := range []struct {
		name      string
		releasing bool
	}{{name: "released by the termination"}, {name: "releasing before the termination", releasing: true}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d, err := e.createOfPorts(t, portsOf{name: "web", ports: []int32{8000}})
			if err != nil {
				t.Fatal(err)
			}
			e.exec(t, `INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at)
				SELECT id, sha256('t'), now() FROM ingresses WHERE entity_id = $1`, d.ID.UUID())
			if c.releasing {
				e.exec(t, `UPDATE ingress_frontends SET state = 'releasing'`)
			}
			if _, err := e.store.Terminate(e.admin, d.ID, deployment.TerminateInput{}); err != nil {
				t.Fatal(err)
			}
			if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND state <> 'terminated'`, d.ID.UUID()); n != 1 {
				t.Fatal("the deployment has ended")
			}
			e.closeAddresses(t, d.ID)
			if n := e.count(t, `SELECT (SELECT count(*) FROM ingresses) + (SELECT count(*) FROM ingress_access_tokens)`); n != 0 {
				t.Fatalf("%d rows of the ingress and its tokens", n)
			}
			if got := e.ingressHistory(t); got != "desired_state:>purged:user state:purging>purged:worker" {
				t.Fatalf("history = %q", got)
			}
		})
	}
}
