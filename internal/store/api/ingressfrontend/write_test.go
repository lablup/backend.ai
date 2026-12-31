package ingressfrontendstore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// writable makes the row of the deployment mine with a revision of the ports 8000 and 9000, and
// lets its domain and project use the public group.
func (e *env) writable() {
	args := pgx.NamedArgs{"id": e.mine.UUID, "project": e.project.UUID(), "owner": e.userID.UUID(), "group": e.public.UUID()}
	e.exec(`WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id),
		rg AS (INSERT INTO resource_groups (name, scheduling_profile_id) SELECT 'rg', id FROM p RETURNING id)
		INSERT INTO deployments (id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		SELECT @id, 'mine', j.domain_id, j.id, rg.id, @owner, 'ready', 'ready', now(), 1, now() FROM projects j, rg WHERE j.id = @project`, args)
	e.exec(`WITH r AS (INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES (@id, 1) RETURNING id),
		ports AS (INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
			SELECT r.id, v.n, v.port, 'http' FROM r, (VALUES (0, 8000), (1, 9000)) AS v(n, port))
		SELECT FROM r`, args)
	e.exec(`UPDATE deployments SET target_revision_id = (SELECT id FROM deployment_revisions WHERE deployment_id = @id) WHERE id = @id`, args)
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, s.type, s.id FROM deployments d
		CROSS JOIN LATERAL (VALUES ('domain', d.domain_id), ('project', d.project_id)) AS s(type, id) WHERE d.id = @id`, args)
}

// ingressNode puts the ingress of the backend in the permission graph of the project and returns
// its id.
func (e *env) ingressNode(backend ingressfrontendid.BackendID) ingress.IngressID {
	var id ingress.IngressID
	if err := e.pool.QueryRow(e.f.T.Context(), `SELECT ingress_id FROM ingress_backends WHERE id = $1`, backend.UUID()).Scan(&id); err != nil {
		e.f.T.Fatal(err)
	}
	e.f.Provision(id.Runtime(), e.project.Runtime())
	return id
}

// ingressOf is ingressNode of the backend of a frontend.
func (e *env) ingressOf(frontend ingressfrontendid.FrontendID) ingress.IngressID {
	var backend ingressfrontendid.BackendID
	if err := e.pool.QueryRow(e.f.T.Context(), `SELECT b.id FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
		WHERE f.id = $1`, frontend.UUID()).Scan(&backend); err != nil {
		e.f.T.Fatal(err)
	}
	return e.ingressNode(backend)
}

// allow gives the user the permission on the ingresses of the project.
func (e *env) allow(perm rbac.Permission) {
	e.f.Grant(e.userID, e.project.Runtime(), ingress.Kind{}.Type(), perm)
}

func TestCreateFrontend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	// The UPDATE of the deployment does not decide an address.
	e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
	in := ingressfrontend.CreateInput{IngressID: e.ingressNode(e.backend(e.mine, 9000)), GroupID: e.public}
	absent := in
	absent.IngressID = entity.NewID[ingress.Kind](uuid.Must(uuid.NewV7()))
	_, refused := e.store.CreateFrontend(e.user, in)
	_, miss := e.store.CreateFrontend(e.user, absent)
	if !errors.Is(refused, errcode.InvalidInput) || !errors.Is(miss, errcode.InvalidInput) || refused.Error() != miss.Error() {
		t.Fatalf("CreateFrontend unreadable = %v, missing = %v; want the same invalid input", refused, miss)
	}
	if _, err := e.store.CreateFrontend(e.admin, absent); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("CreateFrontend of a missing ingress as a superadmin = %v, want not found", err)
	}
	e.allow(rbac.PermissionRead)
	if _, err := e.store.CreateFrontend(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("CreateFrontend with the READ alone = %v, want forbidden", err)
	}
	e.allow(rbac.PermissionUpdate)
	got, err := e.store.CreateFrontend(e.user, in)
	if err != nil || got.State != ingressfrontend.StatePending || got.Port != 443 || got.URL != nil || got.Subdomain == "" || got.Target != e.mine || got.IngressID != in.IngressID {
		t.Fatalf("CreateFrontend = %+v, %v; want a pending frontend of the ingress on 443 with an assigned name", got, err)
	}
	vpn, outside, name := in, in, in
	vpn.GroupID = e.private
	outside.IngressID = e.ingressNode(e.backend(e.mine, 9999))
	name.GroupID, name.Subdomain = e.private, &got.Subdomain
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	for what, c := range map[string]struct {
		in   ingressfrontend.CreateInput
		want errcode.Kind
	}{
		"a port the revision does not have": {outside, errcode.InvalidInput},
		"a second frontend of the port":     {in, errcode.Conflict},
	} {
		if _, err := e.store.CreateFrontend(e.user, c.in); !errors.Is(err, c.want) {
			t.Errorf("CreateFrontend of %s = %v, want %v", what, err, c.want)
		}
	}
	if _, err := e.store.CreateFrontend(e.user, vpn); err != nil {
		t.Fatalf("CreateFrontend in another group = %v", err)
	}
	name.IngressID = e.ingressNode(e.backend(e.mine, 8001))
	name.GroupID = e.public
	e.exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
		SELECT id, 2, 8001, 'http' FROM deployment_revisions WHERE deployment_id = @id`, pgx.NamedArgs{"id": e.mine.UUID})
	if _, err := e.store.CreateFrontend(e.user, name); !errors.Is(err, errcode.Conflict) {
		t.Errorf("CreateFrontend of a name in use = %v, want conflict", err)
	}
}

func TestUpdateAndPurgeAskTheUpdateOfTheIngress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
	e.ingressOf(e.pending)
	name := "renamed"
	change := func(id ingressfrontendid.FrontendID) ingressfrontend.UpdateInput {
		return ingressfrontend.UpdateInput{ID: id, Subdomain: &name}
	}
	absent := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	for what, id := range map[string]ingressfrontendid.FrontendID{"of an unreadable ingress": e.pending, "of another project": e.other, "missing": absent} {
		if _, err := e.store.UpdateFrontend(e.user, change(id)); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("UpdateFrontend of a frontend %s = %v, want invalid input", what, err)
		}
		if _, err := e.store.PurgeFrontend(e.user, id); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("PurgeFrontend of a frontend %s = %v, want invalid input", what, err)
		}
	}
	e.allow(rbac.PermissionRead)
	if _, err := e.store.UpdateFrontend(e.user, change(e.pending)); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("UpdateFrontend with the READ alone = %v, want forbidden", err)
	}
	if _, err := e.store.PurgeFrontend(e.user, e.pending); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PurgeFrontend with the READ alone = %v, want forbidden", err)
	}
	e.allow(rbac.PermissionUpdate)
	got, err := e.store.UpdateFrontend(e.user, change(e.failed))
	if err != nil || got.ID != e.failed || got.Subdomain != name || got.State != ingressfrontend.StatePending || got.FailureReason != nil {
		t.Fatalf("UpdateFrontend = %+v, %v; want the renamed pending frontend", got, err)
	}
	bad := "Not A Name"
	_, err = e.store.UpdateFrontend(e.user, ingressfrontend.UpdateInput{ID: e.failed, Subdomain: &bad})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "_update_") {
		t.Fatalf("UpdateFrontend of a bad name = %v, want the invalid input of an update", err)
	}
	got, err = e.store.PurgeFrontend(e.user, e.failed)
	if err != nil || got.State != ingressfrontend.StateReleasing {
		t.Fatalf("PurgeFrontend = %+v, %v; want releasing", got, err)
	}
}

// A write of a request that runs as another user is decided for that user.
func TestWritesAsAnotherUserAreDecidedForThatUser(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	admin := requestctx.ActorUser{ID: e.userID, Role: rbac.Superadmin}
	acted := func(role rbac.SystemRole) context.Context {
		return requestctx.WithActor(e.user, requestctx.UserActor(admin, requestctx.ActorUser{ID: e.userID, Role: role}))
	}
	add := ingressfrontend.CreateInput{IngressID: e.ingressNode(e.backend(e.mine, 9000)), GroupID: e.public}
	// A port with no ingress; the fixture has the ones of 8000 and 9000.
	e.exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
		SELECT id, 2, 8002, 'http' FROM deployment_revisions WHERE deployment_id = @id`, pgx.NamedArgs{"id": e.mine.UUID})
	create := ingressfrontend.CreateIngressInput{
		DeploymentID: entity.NewID[entity.DeploymentKind](e.mine.UUID), TargetPort: new(8002),
		Frontends: []ingressfrontend.CreateInput{{GroupID: e.public}},
	}
	for _, role := range []rbac.SystemRole{rbac.User, rbac.Monitor} {
		if _, err := e.store.CreateFrontend(acted(role), add); !errors.Is(err, errcode.InvalidInput) && !errors.Is(err, errcode.Forbidden) {
			t.Errorf("CreateFrontend acting as %v = %v, want a refusal", role, err)
		}
		if _, err := e.store.CreateIngress(acted(role), create); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("CreateIngress acting as %v = %v, want forbidden", role, err)
		}
	}
	e.allow(rbac.PermissionUpdate)
	e.allow(rbac.PermissionCreate)
	e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
	if _, err := e.store.CreateFrontend(acted(rbac.User), add); err != nil {
		t.Fatalf("CreateFrontend acting as a user with the UPDATE = %v", err)
	}
	got, err := e.store.CreateIngress(acted(rbac.User), create)
	if err != nil || got.Target != e.mine || got.TargetPort == nil || *got.TargetPort != 8002 || len(got.Frontends) != 1 {
		t.Fatalf("CreateIngress acting as a user with the permissions = %+v, %v", got, err)
	}
}

// The writes that leave a frontend pending wake the deployment worker, a refused one and a
// release do not.
func TestWritesWakeTheDeploymentWorker(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
		SELECT id, 2, 8002, 'http' FROM deployment_revisions WHERE deployment_id = @id`, pgx.NamedArgs{"id": e.mine.UUID})
	woke := func(what string, write func() error, ok bool) {
		t.Helper()
		e.woken = nil
		err := write()
		if (err == nil) != ok {
			t.Fatalf("%s = %v", what, err)
		}
		want := wakeups{}
		if ok {
			want = wakeups{entity.DeploymentKind{}.Type()}
		}
		if !slices.Equal(e.woken, want) {
			t.Errorf("%s woke %v, want %v", what, e.woken, want)
		}
	}
	create := func(port int) func() error {
		return func() error {
			_, err := e.store.CreateIngress(e.admin, ingressfrontend.CreateIngressInput{
				DeploymentID: entity.NewID[entity.DeploymentKind](e.mine.UUID), TargetPort: &port,
				Frontends: []ingressfrontend.CreateInput{{GroupID: e.public}},
			})
			return err
		}
	}
	woke("CreateIngress", create(8002), true)
	woke("CreateIngress of a port with an ingress", create(8002), false)
	add := ingressfrontend.CreateInput{IngressID: e.ingressNode(e.backend(e.mine, 9000)), GroupID: e.public}
	var added ingressfrontendid.FrontendID
	write := func() error {
		got, err := e.store.CreateFrontend(e.admin, add)
		if err == nil {
			added = got.ID
		}
		return err
	}
	woke("CreateFrontend", write, true)
	woke("CreateFrontend of a second address", write, false)
	rename := func(name string) func() error {
		return func() error {
			_, err := e.store.UpdateFrontend(e.admin, ingressfrontend.UpdateInput{ID: added, Subdomain: &name})
			return err
		}
	}
	woke("UpdateFrontend", rename("renamed"), true)
	woke("UpdateFrontend of a bad name", rename("Not A Name"), false)
	// Another frontend of the public group holds the port 8444.
	e.exec(`UPDATE ingress_gateway_groups SET https_ports = '{8443,8444}' WHERE id = @public`, pgx.NamedArgs{"public": e.public.UUID()})
	if _, err := e.store.UpdateFrontend(e.admin, ingressfrontend.UpdateInput{ID: e.pending, Port: new(8444)}); err != nil {
		t.Fatalf("UpdateFrontend of the port = %v", err)
	}
	// A write that succeeds and changes nothing wakes no one.
	for what, in := range map[string]ingressfrontend.UpdateInput{
		"of a preferred port in use": {ID: added, Subdomain: new("renamed"), Port: new(8444), Enforcement: ingressfrontend.PortPreferred},
		"of the same name":           {ID: added, Subdomain: new("renamed")},
		"of no value":                {ID: added},
	} {
		e.woken = nil
		if _, err := e.store.UpdateFrontend(e.admin, in); err != nil || len(e.woken) != 0 {
			t.Errorf("UpdateFrontend %s = %v, woke %v; want no wake-up", what, err, e.woken)
		}
	}
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	move := func(group ingressgatewaygroup.IngressGatewayGroupID) func() error {
		return func() error {
			_, err := e.store.MoveFrontend(e.admin, ingressfrontend.MoveInput{ID: added, GroupID: group})
			return err
		}
	}
	woke("MoveFrontend", move(e.private), true)
	woke("MoveFrontend to the group of the frontend", move(e.private), false)
	e.exec(`DELETE FROM deployment_revision_ports WHERE port = @port`, pgx.NamedArgs{"port": 9000})
	if err := move(e.public)(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("MoveFrontend of a port the revision does not have = %v, want invalid input", err)
	}
	e.woken = nil
	if _, err := e.store.PurgeFrontend(e.admin, added); err != nil || len(e.woken) != 0 {
		t.Errorf("PurgeFrontend = %v, woke %v; want no wake-up", err, e.woken)
	}
}

// A revision whose ports are not filled yet refuses a new address of a numbered port and not the
// move of one.
func TestMoveFrontendOfARevisionWithPortsPending(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	add := ingressfrontend.CreateInput{IngressID: e.ingressNode(e.backend(e.mine, 9000)), GroupID: e.public}
	added, err := e.store.CreateFrontend(e.admin, add)
	if err != nil {
		t.Fatalf("CreateFrontend = %v", err)
	}
	mine := pgx.NamedArgs{"id": e.mine.UUID}
	e.exec(`WITH v AS (INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', '{}') RETURNING id),
		d AS (INSERT INTO model_deployments (id) VALUES (@id) RETURNING id)
		INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id)
		SELECT d.id, 1, r.id, v.id FROM d, v, deployment_revisions r WHERE r.deployment_id = @id`, mine)
	e.exec(`DELETE FROM deployment_revision_ports WHERE deployment_revision_id IN
		(SELECT id FROM deployment_revisions WHERE deployment_id = @id)`, mine)
	got, err := e.store.MoveFrontend(e.admin, ingressfrontend.MoveInput{ID: added.ID, GroupID: e.private})
	if err != nil || got.Group.ID != e.private || got.State != ingressfrontend.StatePending {
		t.Fatalf("MoveFrontend = %+v, %v; want the pending frontend in the new group", got, err)
	}
	if _, err := e.store.CreateFrontend(e.admin, add); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("CreateFrontend = %v, want invalid input", err)
	}
}
