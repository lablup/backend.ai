package ingressfrontendstore

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// twoFirstPorts gives the deployment mine a second active revision with the first port 9000 and
// an ingress of that port, beside the one of 8000.
func (e *env) twoFirstPorts() {
	e.exec(`WITH v AS (INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES (@id, 2) RETURNING id),
		p AS (INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol) SELECT id, 0, 9000, 'http' FROM v),
		g AS (INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
			VALUES (@project, @owner, 'spread', 'preferred') RETURNING id),
		r AS (INSERT INTO replica_groups (deployment_id, current_revision_id, session_group_id, state, state_changed_at)
			SELECT @id, v.id, g.id, 'ready', now() FROM v, g RETURNING id)
		UPDATE deployments SET primary_replica_group_id = r.id FROM r WHERE deployments.id = @id`,
		pgx.NamedArgs{"id": e.mine.UUID, "project": e.project.UUID(), "owner": e.userID.UUID()})
	e.backend(e.mine, 9000)
}

// dropBackends leaves the deployment mine with no ingress of a port.
func (e *env) dropBackends() {
	e.exec(`DELETE FROM ingress_backends WHERE entity_id = @id`, pgx.NamedArgs{"id": e.mine.UUID})
}

// The write of a create refuses an ingress of the first port other than the one the read before
// it found, which the gate decided on.
func TestCreateIngressRefusesAFirstPortThatChangedAfterTheRead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		arrange, change func(*env)
	}{
		"two, then none": {
			arrange: (*env).twoFirstPorts,
			change:  (*env).dropBackends,
		},
		"none, then one": {
			arrange: func(e *env) {
				e.dropBackends()
				e.allow(rbac.PermissionCreate)
			},
			change: func(e *env) { e.backend(e.mine, 8000) },
		},
		"one, then none": {
			arrange: func(e *env) {
				e.ingressOf(e.pending)
				e.allow(rbac.PermissionUpdate)
			},
			change: (*env).dropBackends,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.writable()
			e.f.Grant(e.userID, e.project.Runtime(), entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
			c.arrange(e)
			deploymentID := entity.NewID[entity.DeploymentKind](e.mine.UUID)
			in := ingressfrontend.CreateIngressInput{DeploymentID: deploymentID, Frontends: []ingressfrontend.CreateInput{{GroupID: e.public}}}
			before, err := pipeline.ReadPublic(e.user, e.store.env, ingressTargetRead{s: e.store, in: in})
			if err != nil {
				t.Fatal(err)
			}
			c.change(e)
			count := func() (n int) {
				if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingresses`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			ingresses := count()

			_, err = pipeline.Write(e.user, e.store.env, ingressWrite{s: e.store, in: in, before: before})

			if !errors.Is(err, errcode.Conflict) {
				t.Errorf("write = %v, want a conflict", err)
			}
			if n := count(); n != ingresses {
				t.Errorf("%d ingresses, want %d", n, ingresses)
			}
		})
	}
}
