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
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// sessionAddress is a session of the project with the ingress of one app and a frontend of it in
// the public group.
type sessionAddress struct {
	session  entity.SessionID
	ingress  ingress.IngressID
	frontend ingressfrontendid.FrontendID
}

// sessionWritable is writable with the private group allowed too, and returns the resource group
// of the sessions.
func (e *env) sessionWritable() entity.ResourceGroupID {
	e.writable()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	return e.f.Group("sessions")
}

func (e *env) sessionAddress(group entity.ResourceGroupID, name, frontendState string) sessionAddress {
	session := e.f.Session(sessionstoretest.SessionSpec{Project: e.project, User: e.userID, Group: group})
	backend := entity.NewFieldID[ingressfrontendid.BackendKind](uuid.Must(uuid.NewV7()))
	e.exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', @session) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (id, entity_type, entity_id, app_name, ingress_id)
		SELECT @id::uuid, entity_type, entity_id, 'jupyter', id FROM i`,
		pgx.NamedArgs{"id": backend.UUID(), "session": session.UUID()})
	frontend := e.frontend(frontendRow{backend: backend, group: e.public, subdomain: name, port: 443, state: frontendState})
	return sessionAddress{session: session, ingress: e.ingressNode(backend), frontend: frontend}
}

// The state of a session decides the writes of its addresses, and a write that leaves a frontend
// pending wakes the session worker.
func TestWritesOfSessionFrontends(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.sessionWritable()
	cases := []struct {
		name, state, desired, frontend string
		replica                        bool
		// write refuses the create, update and move, release the release.
		write, release error
	}{
		{name: "running", state: "running", desired: "running", frontend: "applied"},
		{name: "stop-requested", state: "running", desired: "stopped", frontend: "applied"},
		{name: "stopping", state: "stopping", desired: "stopped", frontend: "applied"},
		{name: "stopped", state: "stopped", desired: "stopped", frontend: "applied"},
		{name: "termination-requested", state: "running", desired: "terminated", frontend: "applied", write: errcode.Conflict},
		{name: "terminating", state: "terminating", desired: "terminated", frontend: "applied", write: errcode.Conflict},
		// The end of a session releases its frontends.
		{name: "terminated", state: "terminated", desired: "terminated", frontend: "releasing", write: errcode.Conflict, release: errcode.Conflict},
		{name: "cancelled", state: "cancelled", desired: "running", frontend: "releasing", write: errcode.Conflict, release: errcode.Conflict},
		{name: "replica", state: "running", desired: "running", frontend: "applied", replica: true, write: errcode.InvalidInput},
	}
	for _, c := range cases {
		ops := []struct {
			name string
			want error
			run  func(a sessionAddress) error
		}{
			{"create", c.write, func(a sessionAddress) error {
				got, err := e.store.CreateFrontend(e.admin, ingressfrontend.CreateInput{IngressID: a.ingress, GroupID: e.private})
				if err == nil && (got.State != ingressfrontend.StatePending || got.Target != a.session.Runtime()) {
					t.Errorf("CreateFrontend = %+v; want a pending frontend of the session", got)
				}
				return err
			}},
			{"update", c.write, func(a sessionAddress) error {
				name := c.name + "-renamed"
				_, err := e.store.UpdateFrontend(e.admin, ingressfrontend.UpdateInput{ID: a.frontend, Subdomain: &name})
				return err
			}},
			{"move", c.write, func(a sessionAddress) error {
				_, err := e.store.MoveFrontend(e.admin, ingressfrontend.MoveInput{ID: a.frontend, GroupID: e.private})
				return err
			}},
			{"release", c.release, func(a sessionAddress) error {
				_, err := e.store.PurgeFrontend(e.admin, a.frontend)
				return err
			}},
		}
		for _, op := range ops {
			a := e.sessionAddress(group, c.name+"-"+op.name, c.frontend)
			args := pgx.NamedArgs{"id": a.session.UUID(), "state": c.state, "desired": c.desired}
			e.exec(`UPDATE sessions SET state = @state::varchar, desired_state = @desired,
				terminated_at = CASE WHEN @state::varchar IN ('terminated', 'cancelled') THEN now() END WHERE id = @id`, args)
			if c.replica {
				e.makeReplica(a.session)
			}
			e.woken = nil
			err := op.run(a)
			if !errors.Is(err, op.want) {
				t.Errorf("%s of a %s session = %v, want %v", op.name, c.name, err, op.want)
			}
			want := wakeups{}
			if err == nil && op.name != "release" {
				want = wakeups{entity.SessionKind{}.Type()}
			}
			if !slices.Equal(e.woken, want) {
				t.Errorf("%s of a %s session woke %v, want %v", op.name, c.name, e.woken, want)
			}
		}
	}
	same := e.sessionAddress(group, "same", "applied")
	e.woken = nil
	if _, err := e.store.UpdateFrontend(e.admin, ingressfrontend.UpdateInput{ID: same.frontend, Subdomain: new("same")}); err != nil || len(e.woken) != 0 {
		t.Errorf("UpdateFrontend of the same name = %v, woke %v; want no wake-up", err, e.woken)
	}
}

// makeReplica makes the session the one of a replica of the deployment of env.
func (e *env) makeReplica(session entity.SessionID) {
	e.exec(`WITH sg AS (INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
			VALUES (@project, @owner, 'spread', 'preferred') RETURNING id),
		rg AS (INSERT INTO replica_groups (deployment_id, current_revision_id, session_group_id, state, state_changed_at)
			SELECT r.deployment_id, r.id, sg.id, 'ready', now() FROM deployment_revisions r, sg WHERE r.deployment_id = @deployment
			RETURNING id, deployment_id, current_revision_id),
		replica AS (INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
			SELECT deployment_id, id, current_revision_id, 'running', now(), 'active' FROM rg RETURNING id)
		UPDATE sessions s SET replica_id = replica.id FROM replica WHERE s.id = @session`,
		pgx.NamedArgs{"project": e.project.UUID(), "owner": e.userID.UUID(), "deployment": e.mine.UUID, "session": session.UUID()})
}

// A user an ingress of a session is shared with writes its addresses with the UPDATE, and not
// with the READ alone.
func TestWritesOfASharedSessionIngress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a := e.sessionAddress(e.sessionWritable(), "shared", "applied")
	writes := func() map[string]error {
		out := map[string]error{}
		_, out["create"] = e.store.CreateFrontend(e.user, ingressfrontend.CreateInput{IngressID: a.ingress, GroupID: e.private})
		_, out["update"] = e.store.UpdateFrontend(e.user, ingressfrontend.UpdateInput{ID: a.frontend, Subdomain: new("renamed")})
		_, out["move"] = e.store.MoveFrontend(e.user, ingressfrontend.MoveInput{ID: a.frontend, GroupID: e.private})
		_, out["release"] = e.store.PurgeFrontend(e.user, a.frontend)
		return out
	}
	want := func(what string, kind error) {
		t.Helper()
		for op, err := range writes() {
			if !errors.Is(err, kind) {
				t.Errorf("%s %s = %v, want %v", op, what, err, kind)
			}
		}
	}
	// The role of the user over its own ingresses, which the cap of a share limits.
	e.f.Grant(e.userID, e.userID.Runtime(), ingress.Kind{}.Type(), rbac.PermissionRead)
	e.f.Grant(e.userID, e.userID.Runtime(), ingress.Kind{}.Type(), rbac.PermissionUpdate)
	want("with no permission", errcode.InvalidInput)
	e.f.Share(a.ingress.Runtime(), e.userID, rbac.PermissionRead)
	want("with the READ shared", errcode.Forbidden)
	e.f.Share(a.ingress.Runtime(), e.userID, rbac.PermissionRead|rbac.PermissionUpdate)
	if _, err := e.store.UpdateFrontend(e.user, ingressfrontend.UpdateInput{ID: a.frontend, Subdomain: new("renamed")}); err != nil {
		t.Fatalf("UpdateFrontend with the UPDATE shared = %v", err)
	}
	if _, err := e.store.MoveFrontend(e.user, ingressfrontend.MoveInput{ID: a.frontend, GroupID: e.private}); err != nil {
		t.Fatalf("MoveFrontend with the UPDATE shared = %v", err)
	}
	// The app has no frontend in the public group after the move.
	if _, err := e.store.CreateFrontend(e.user, ingressfrontend.CreateInput{IngressID: a.ingress, GroupID: e.public}); err != nil {
		t.Fatalf("CreateFrontend with the UPDATE shared = %v", err)
	}
	if _, err := e.store.PurgeFrontend(e.user, a.frontend); err != nil {
		t.Fatalf("PurgeFrontend with the UPDATE shared = %v", err)
	}
}

// endedSessions judges a session in the state terminated as ended.
type endedSessions struct{}

func (endedSessions) Ended(_ entity.Type, state string) bool { return state == "terminated" }

func TestTheIngressOfAnEndedSessionIsNotFoundAfterItsAddressIsClosed(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a := e.sessionAddress(e.sessionWritable(), "ended", "releasing")
	e.exec(`UPDATE sessions SET state = 'terminated', terminated_at = now() WHERE id = @id`, pgx.NamedArgs{"id": a.session.UUID()})
	e.f.Provision(a.ingress.Runtime(), e.project.Runtime())
	if _, err := e.store.GetIngress(e.admin, a.ingress); err != nil {
		t.Fatalf("GetIngress before the address is closed: %v", err)
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(e.admin, e.pool, func(tx pgx.Tx) error {
		_, err := claim.RemoveReleased(e.admin, tx, a.frontend.UUID(), endedSessions{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.store.GetIngress(e.admin, a.ingress); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("GetIngress after the address is closed = %v, want not found", err)
	}
}
