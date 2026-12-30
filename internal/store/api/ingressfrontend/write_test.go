package ingressfrontendstore

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// writable makes the row of the deployment mine with a revision of the ports 8000 and 9000, and
// lets its domain and project use the public group.
func (e *env) writable() entity.DeploymentID {
	args := pgx.NamedArgs{"id": e.mine.UUID, "project": e.project.UUID(), "owner": e.userID.UUID(), "group": e.public.UUID()}
	e.exec(`WITH p AS (INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id),
		rg AS (INSERT INTO resource_groups (name, scheduling_profile_id) SELECT 'rg', id FROM p RETURNING id)
		INSERT INTO deployments (id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, open_to_public, updated_at)
		SELECT @id, 'mine', j.domain_id, j.id, rg.id, @owner, 'ready', 'ready', now(), 1, false, now() FROM projects j, rg WHERE j.id = @project`, args)
	e.exec(`WITH r AS (INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES (@id, 1) RETURNING id),
		ports AS (INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
			SELECT r.id, v.n, v.port, 'http' FROM r, (VALUES (0, 8000), (1, 9000)) AS v(n, port))
		SELECT FROM r`, args)
	e.exec(`UPDATE deployments SET target_revision_id = (SELECT id FROM deployment_revisions WHERE deployment_id = @id) WHERE id = @id`, args)
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, s.type, s.id FROM deployments d
		CROSS JOIN LATERAL (VALUES ('domain', d.domain_id), ('project', d.project_id)) AS s(type, id) WHERE d.id = @id`, args)
	return entity.NewID[entity.DeploymentKind](e.mine.UUID)
}

func (e *env) allowUpdate() {
	e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
}

func TestCreateFrontend(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	in := ingressfrontend.CreateInput{DeploymentID: e.writable(), GroupID: e.public, TargetPort: 9000}
	if _, err := e.store.CreateFrontend(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("CreateFrontend with the READ alone = %v, want forbidden", err)
	}
	e.allowUpdate()
	got, err := e.store.CreateFrontend(e.user, in)
	if err != nil || got.State != ingressfrontend.StatePending || got.Port != 443 || got.URL != nil || got.Subdomain == "" || got.Target != e.mine {
		t.Fatalf("CreateFrontend = %+v, %v; want a pending frontend on 443 with an assigned name", got, err)
	}
	vpn, outside, name := in, in, in
	vpn.GroupID, vpn.TargetPort = e.private, 8000
	outside.TargetPort = 9999
	name.TargetPort, name.Subdomain = 8000, &got.Subdomain
	for what, c := range map[string]struct {
		in   ingressfrontend.CreateInput
		want errcode.Kind
	}{
		"a group not allowed":               {vpn, errcode.InvalidInput},
		"a port the revision does not have": {outside, errcode.InvalidInput},
		"a name in use":                     {name, errcode.Conflict},
		"a second frontend of the port":     {in, errcode.Conflict},
	} {
		if _, err := e.store.CreateFrontend(e.user, c.in); !errors.Is(err, c.want) {
			t.Errorf("CreateFrontend of %s = %v, want %v", what, err, c.want)
		}
	}
}

func TestUpdateAndPurgeAskTheUpdateOfTheDeployment(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	name := "renamed"
	change := func(id ingressfrontendid.FrontendID) ingressfrontend.UpdateInput {
		return ingressfrontend.UpdateInput{ID: id, Subdomain: &name}
	}
	if _, err := e.store.UpdateFrontend(e.user, change(e.pending)); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("UpdateFrontend with the READ alone = %v, want forbidden", err)
	}
	if _, err := e.store.PurgeFrontend(e.user, e.pending); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PurgeFrontend with the READ alone = %v, want forbidden", err)
	}
	absent := entity.NewFieldID[ingressfrontendid.Kind](uuid.Must(uuid.NewV7()))
	for what, id := range map[string]ingressfrontendid.FrontendID{"unreadable": e.other, "missing": absent} {
		if _, err := e.store.PurgeFrontend(e.user, id); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("PurgeFrontend of a %s frontend = %v, want invalid input", what, err)
		}
	}
	e.allowUpdate()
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
