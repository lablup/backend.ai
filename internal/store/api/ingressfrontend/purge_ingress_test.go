package ingressfrontendstore

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// referredToken gives the ingress a token that a dependency of a deployment group refers to.
func (e *env) referredToken(ingressID any) {
	e.exec(`WITH g AS (
			INSERT INTO deployment_groups (project_id, owner_id, name, state) VALUES (@project, @owner, 'g', 'ready') RETURNING id
		), c AS (
			INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
			SELECT g.id, n.name, 'deployment', gen_random_uuid(), '{}', 'waiting' FROM g, (VALUES ('a'), ('b')) n (name)
			RETURNING id, name
		), d AS (
			INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
			SELECT a.id, b.id, uuid_generate_v7() FROM c a, c b WHERE a.name = 'a' AND b.name = 'b'
			RETURNING access_token_id
		)
		INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at)
		SELECT d.access_token_id, @ingress, sha256('token'::bytea), now() + interval '1 day' FROM d`,
		pgx.NamedArgs{"project": e.project.UUID(), "owner": e.userID.UUID(), "ingress": ingressID})
}

func (e *env) states(frontends ...ingressfrontendid.FrontendID) []string {
	out := make([]string, len(frontends))
	for i, id := range frontends {
		if err := e.pool.QueryRow(e.f.T.Context(), `SELECT state FROM ingress_frontends WHERE id = $1`, id.UUID()).Scan(&out[i]); err != nil {
			e.f.T.Fatal(err)
		}
	}
	return out
}

// Only a delete at once takes a backend from the deployment, so it alone leaves the other
// frontends to be written again.
func TestPurgeIngressWakesTheDeploymentWorkerOfADeleteAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`UPDATE ingress_frontends SET state = 'applied'`, pgx.NamedArgs{})
	releasing := e.frontend(frontendRow{backend: e.backend(e.mine, 8001), group: e.public, subdomain: "r", port: 8444, state: "releasing"})
	released := e.frontend(frontendRow{backend: e.backend(e.mine, 8002), group: e.public, subdomain: "s", port: 8445, state: "applied"})
	referred := e.ingressNode(e.backend(e.mine, 8003))
	e.referredToken(referred.UUID())
	empty := e.ingressNode(e.backend(e.mine, 9000))
	others := []ingressfrontendid.FrontendID{e.pending, e.failed, releasing}

	if _, err := e.store.PurgeIngress(e.user, empty); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PurgeIngress without the HARD_DELETE = %v, want forbidden", err)
	}
	if _, err := e.store.PurgeIngress(e.admin, referred); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("PurgeIngress with a referred token = %v, want conflict", err)
	}
	if _, err := e.store.PurgeIngress(e.admin, e.ingressOf(released)); err != nil {
		t.Fatalf("PurgeIngress of an ingress with an address = %v", err)
	}
	want := []string{"applied", "applied", "releasing", "releasing"}
	if got := e.states(append(slices.Clone(others), released)...); !slices.Equal(got, want) || len(e.woken) != 0 {
		t.Fatalf("after the refusals and the release: states %v, woke %v; want %v and no wake-up", got, e.woken, want)
	}

	if _, err := e.store.PurgeIngress(e.admin, empty); err != nil {
		t.Fatalf("PurgeIngress of an ingress with no address = %v", err)
	}
	want = []string{"pending", "pending", "releasing"}
	if got := e.states(others...); !slices.Equal(got, want) {
		t.Errorf("states after the delete = %v, want %v", got, want)
	}
	if !slices.Equal(e.woken, wakeups{entity.DeploymentKind{}.Type()}) {
		t.Errorf("the delete woke %v, want the deployment worker once", e.woken)
	}
}

// bareIngress gives the session an ingress of an app with no address and returns its id.
func (e *env) bareIngress(session entity.SessionID, app string) ingress.IngressID {
	backend := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', @session) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id)
		SELECT @id::uuid, entity_type, entity_id, @app::varchar, id FROM i`,
		pgx.NamedArgs{"id": backend.UUID(), "session": session.UUID(), "app": app})
	return e.ingressNode(backend)
}

// A delete at once of an ingress of a session leaves its other frontends to be written again,
// and wakes nobody when there is none.
func TestPurgeIngressWakesTheSessionWorkerOfADeleteAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.sessionWritable()
	a := e.sessionAddress(group, "live", "applied")
	alone := e.sessionAddress(group, "alone", "releasing")

	if _, err := e.store.PurgeIngress(e.admin, e.bareIngress(alone.session, "terminal")); err != nil {
		t.Fatalf("PurgeIngress of a session with no other address = %v", err)
	}
	if len(e.woken) != 0 {
		t.Errorf("the delete with nothing to write woke %v, want no wake-up", e.woken)
	}
	if _, err := e.store.PurgeIngress(e.admin, e.bareIngress(a.session, "terminal")); err != nil {
		t.Fatalf("PurgeIngress of an ingress with no address = %v", err)
	}
	if got, want := e.states(a.frontend, alone.frontend), []string{"pending", "releasing"}; !slices.Equal(got, want) {
		t.Errorf("states after the deletes = %v, want %v", got, want)
	}
	if !slices.Equal(e.woken, wakeups{entity.SessionKind{}.Type()}) {
		t.Errorf("the delete woke %v, want the session worker once", e.woken)
	}
}
