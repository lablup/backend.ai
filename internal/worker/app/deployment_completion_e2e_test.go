package app_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// sessionWorld is the database of a deployment created with the api store, with a ready image
// and what the creation of its replica sessions reads.
type sessionWorld struct {
	*storeDeploymentEnv
	image entity.ImageID
}

// member links the resource group to the project and its domain and makes the user a member of
// the project.
func (w *sessionWorld) member(t *testing.T, user uuid.UUID) {
	t.Helper()
	w.exec(t, `INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, w.project, w.Group)
	w.exec(t, `INSERT INTO domain_resource_group_relations (domain_id, resource_group_id)
		SELECT domain_id, $2 FROM projects WHERE id = $1 ON CONFLICT DO NOTHING`, w.project, w.Group)
	err := pgx.BeginFunc(t.Context(), w.Pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(t.Context(), tx, graph.Link{
			Scope: entity.NewID[entity.ProjectKind](w.project).Runtime(), Entity: entity.NewID[entity.UserKind](user).Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newSessionWorld(t *testing.T) *sessionWorld {
	t.Helper()
	w := &sessionWorld{storeDeploymentEnv: newStoreDeploymentEnv(t)}
	actor, ok := requestctx.ActingUser(w.admin)
	if !ok {
		t.Fatal("no acting user")
	}
	w.member(t, actor.ID.UUID())
	w.image = w.Image(t)
	w.exec(t, `UPDATE images SET entrypoint = '{/run}', cmd = '{serve}', labels = '{"ai.backend.service-ports":"web:http:8000"}' WHERE id = $1`, w.image.UUID())
	return w
}

func (w *sessionWorld) create(ctx context.Context, t *testing.T, mounts ...deployment.MountInput) (deployment.Deployment, error) {
	t.Helper()
	return w.store.Create(ctx, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](w.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](w.Group),
		Name: "web-" + tail(), Revision: deployment.RevisionInput{ImageID: &w.image, Mounts: mounts}, Frontends: []deployment.FrontendInput{},
	})
}

// replicas runs the machines until the deployment has a session.
func (w *sessionWorld) replicas(t *testing.T, id entity.DeploymentID) *harness {
	t.Helper()
	h := harnessOn(t, w.Pool, workerdeployment.Collaborators{Sessions: workersession.NewReplicaSessions()})
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM sessions s JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = $1`, id.UUID()) > 0
	})
	return h
}

// slotType returns the slot type of name, which it registers.
func (w *sessionWorld) slotType(t *testing.T, name string) uuid.UUID {
	t.Helper()
	return w.scan(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`, name)
}

// profiles links a session profile to the project, the user, the domain and the resource group,
// and gives the user its personal values. A value a higher profile sets is set again below it.
func (w *sessionWorld) profiles(t *testing.T) (first, second entity.VFolderID) {
	t.Helper()
	actor, ok := requestctx.ActingUser(w.admin)
	if !ok {
		t.Fatal("no acting user")
	}
	seed.NewCudaMemSlot(t, w.Pool)
	cpu, mem, device := w.slotType(t, "cpu"), w.slotType(t, "mem"), w.slotType(t, "cuda.device")
	first, second = w.ModelFolder(t), w.ModelFolder(t)
	w.exec(t, `UPDATE vfolders SET name = 'first' WHERE id = $1`, first.UUID())
	w.exec(t, `UPDATE vfolders SET name = 'second' WHERE id = $1`, second.UUID())
	project := w.scan(t, `INSERT INTO session_profiles (name, kernel_environ, kernel_shared_memory)
		VALUES ('project', '{"FROM":"project","OTHER":"1"}', 1048576) RETURNING id`)
	w.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_destination, subpath, mount_permission)
		VALUES ($1, $2, '/data/one', 'sub', 'rw')`, project, first.UUID())
	w.exec(t, `INSERT INTO session_profile_mounts (session_profile_id, vfolder_id) VALUES ($1, $2)`, project, second.UUID())
	user := w.scan(t, `INSERT INTO session_profiles (name, container_uid, supplementary_gids, kernel_environ, kernel_bootstrap_script)
		VALUES ('user', 1600, '{1601}', '{"FROM":"user"}', 'echo user') RETURNING id`)
	domain := w.scan(t, `INSERT INTO session_profiles (name, use_sudo, interpolation_delimiters, supplementary_gids)
		VALUES ('domain', true, '[{"start":"[[","end":"]]"}]', '{1701}') RETURNING id`)
	group := w.scan(t, `INSERT INTO session_profiles (name, use_sudo, supplementary_gids, kernel_shared_memory, kernel_bootstrap_script)
		VALUES ('group', false, '{1502,1801}', 2097152, 'echo group') RETURNING id`)
	for id, slots := range map[uuid.UUID]map[uuid.UUID]string{
		domain: {cpu: "1", mem: "1073741824", device: "1"},
		group:  {cpu: "2"},
	} {
		for slot, quantity := range slots {
			w.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES ($1, $2, $3::numeric)`, id, slot, quantity)
		}
	}
	w.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, w.project, project)
	w.exec(t, `UPDATE users SET session_profile_id = $2, container_uid = 1500, container_main_gid = 1501, container_gids = '{1502}' WHERE id = $1`, actor.ID.UUID(), user)
	w.exec(t, `UPDATE domains SET session_profile_id = $2 WHERE id = (SELECT domain_id FROM projects WHERE id = $1)`, w.project, domain)
	w.exec(t, `UPDATE resource_groups SET session_profile_id = $2 WHERE id = $1`, w.Group, group)
	return first, second
}

// sessionValues are the values of the session of the replica of the deployment, one line each.
func (w *sessionWorld) sessionValues(t *testing.T, id entity.DeploymentID) string {
	t.Helper()
	var out string
	err := w.Pool.QueryRow(t.Context(), `SELECT concat_ws(E'\n',
			'sudo ' || s.use_sudo::text,
			'interpolation ' || s.interpolation::text,
			'account ' || k.uid || ' ' || k.main_gid || ' ' || k.supplementary_gids::text,
			'shmem ' || g.shmem,
			'devices ' || g.cuda_devices,
			'bootstrap ' || g.bootstrap_script,
			'startup ' || COALESCE(g.startup_command, '-'),
			'command ' || g.runs_image_command::text || ' ' || g.image_command::text,
			'preopen ' || g.preopen_ports::text,
			'apps ' || (SELECT string_agg(a.name || ':' || a.protocol || ':' || a.port, ' ' ORDER BY a.port) FROM session_apps a WHERE a.session_id = s.id),
			'slots ' || (SELECT string_agg(t.slot_name || '=' || r.quantity::text, ' ' ORDER BY t.slot_name) FROM kernel_group_resource_slots r
				JOIN resource_slot_types t ON t.id = r.resource_slot_type_id WHERE r.kernel_group_id = g.id),
			'environ ' || (SELECT string_agg(e.key || '=' || e.value, ' ' ORDER BY e.key) FROM kernel_group_environ e WHERE e.kernel_group_id = g.id),
			'mounts ' || (SELECT string_agg(f.name || ':' || m.mount_destination || ':' || m.subpath || ':' || m.mount_perm, ' ' ORDER BY m.id)
				FROM kernel_group_vfolder_mounts m JOIN vfolders f ON f.id = m.vfolder_id WHERE m.kernel_group_id = g.id))
		FROM replicas p
		JOIN sessions s ON s.replica_id = p.id
		JOIN kernel_groups g ON g.session_id = s.id
		JOIN kernels k ON k.kernel_group_id = g.id
		WHERE p.deployment_id = $1`, id.UUID()).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The replica of a revision the api completes at its creation and that of a revision the job
// completes later take the same values of the session profiles.
func TestReplicaOfARevisionCompletedLaterEqualsThatOfACompleteOne(t *testing.T) {
	t.Parallel()
	const want = `sudo true
interpolation {"delimiters": [{"end": "]]", "start": "[["}]}
account 1500 1501 {1502,1601,1701,1801}
shmem 1048576
devices 1
bootstrap echo user
startup -
command true {/run,serve}
preopen {}
apps ttyd:http:7681 web:http:8000
slots cpu=1.000000 cuda.mem=0.000000 mem=1073741824.000000
environ FROM=project OTHER=1
mounts first:/data/one:sub:rw second:/home/work/second::ro`
	for name, c := range map[string]struct {
		// stored rewrites the revision the api wrote, and later runs the completion job.
		stored []string
		later  bool
	}{
		"complete": {},
		// The revision the api wrote before it completed revisions, then the job.
		"completed later": {later: true, stored: []string{
			// The acting user of the create is a superadmin; the job reads the role of the row.
			`UPDATE users SET role = 'superadmin' WHERE id = (SELECT owner_id FROM deployments WHERE id = $1)`,
			`UPDATE deployment_revisions SET content_complete = false, container_uid = NULL, container_main_gid = NULL,
				supplementary_gids = '{}', use_sudo = false, interpolation_delimiters = NULL, image_command = NULL, image_service_ports = '',
				environ = '{}', resource_opts = '{}', bootstrap_script = NULL, cuda_devices = 0 WHERE deployment_id = $1`,
			`DELETE FROM deployment_revision_mounts WHERE deployment_revision_id IN (SELECT id FROM deployment_revisions WHERE deployment_id = $1)`,
			`DELETE FROM deployment_revision_resource_slots WHERE deployment_revision_id IN (SELECT id FROM deployment_revisions WHERE deployment_id = $1)`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSessionWorld(t)
			w.profiles(t)
			d, err := w.create(w.admin, t)
			if err != nil {
				t.Fatal(err)
			}
			for _, statement := range c.stored {
				w.exec(t, statement, d.ID.UUID())
			}
			if c.later {
				harnessOn(t, w.Pool, workerdeployment.Collaborators{Sessions: workersession.NewReplicaSessions()}).complete()
			}
			w.replicas(t, d.ID)
			if got := w.sessionValues(t, d.ID); got != want {
				t.Errorf("session:\n%s\nwant:\n%s", got, want)
			}
			image := `SELECT id FROM deployments d WHERE d.id = $1 AND EXISTS (SELECT 1 FROM sessions s JOIN replicas r ON r.id = s.replica_id
				JOIN kernel_groups g ON g.session_id = s.id WHERE r.deployment_id = d.id AND g.image_id = $2)`
			w.scan(t, image, d.ID.UUID(), w.image.UUID())
		})
	}
}

type noShareAudit struct{}

func (noShareAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// A revoked share keeps the replica made with the shared folder and refuses a new revision that
// mounts it.
func TestRevokedShareKeepsTheReplicaAndRefusesANewRevision(t *testing.T) {
	t.Parallel()
	w := newSessionWorld(t)
	var domain entity.DomainID
	if err := w.Pool.QueryRow(t.Context(), `SELECT domain_id FROM projects WHERE id = $1`, w.project).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	cpu, mem := w.slotType(t, "cpu"), w.slotType(t, "mem")
	profile := w.scan(t, `INSERT INTO session_profiles (name) VALUES ('slots') RETURNING id`)
	w.exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity) VALUES ($1, $2, 1), ($1, $3, 1073741824)`, profile, cpu, mem)
	w.exec(t, `UPDATE projects SET session_profile_id = $2 WHERE id = $1`, w.project, profile)

	user := seed.NewUser(t, w.Pool, seed.User{Domain: domain})
	w.member(t, user.UUID())
	owner := seed.NewProject(t, w.Pool, seed.Project{Domain: domain})
	folder := w.ModelFolder(t)
	w.exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('share', 0, 0, 0)`)
	personal := entity.NewID[entity.ProjectKind](w.scan(t, `INSERT INTO projects (domain_id, name, type, creator_id, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'personal-'||$2::uuid::text, 'personal', $2::uuid, 'ready', '{}', '{}', 'share') RETURNING id`, domain.UUID(), user.UUID()))
	project := entity.NewID[entity.ProjectKind](w.project).Runtime()
	err := pgx.BeginFunc(t.Context(), w.Pool, func(tx pgx.Tx) error {
		for _, n := range []struct{ id, in entity.RuntimeID }{
			{personal.Runtime(), domain.Runtime()}, {folder.Runtime(), owner.Runtime()}, {w.image.Runtime(), project},
		} {
			if err := graph.New().ProvisionIn(t.Context(), tx, n.id, []entity.RuntimeID{n.in}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for scope, grants := range map[entity.RuntimeID][]seed.Grant{
		project: {
			{On: deployment.Type(), Perm: rbac.PermissionCreate}, {On: deployment.Type(), Perm: rbac.PermissionRead},
			{On: deployment.Type(), Perm: rbac.PermissionUpdate}, {On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead},
		},
		personal.Runtime(): {{On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead}},
		user.Runtime():     {{On: entityshare.Type(), Perm: rbac.PermissionUpdate}},
	} {
		seed.NewRole(t, w.Pool, seed.Role{Scope: scope, Grants: grants, Users: []entity.UserID{user}})
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-user")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	actor := requestctx.ActorUser{ID: user, Role: rbac.User}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(actor, actor))

	singletons, err := rbacstore.LoadSingletons(t.Context(), w.Pool)
	if err != nil {
		t.Fatal(err)
	}
	shares, err := entitysharestore.New(entitysharestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(w.Pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: noShareAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	destination := "/data"
	mount := deployment.MountInput{VFolderID: folder, Destination: &destination}
	if _, err := w.create(ctx, t, mount); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create before the share = %v, want forbidden", err)
	}
	share, err := shares.Create(w.admin, entityshare.CreateInput{Target: folder.Runtime(), Recipient: entityshare.Recipient{User: &user}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shares.Accept(ctx, share.ID); err != nil {
		t.Fatal(err)
	}
	d, err := w.create(ctx, t, mount)
	if err != nil {
		t.Fatal(err)
	}
	h := w.replicas(t, d.ID)
	values := func() string {
		return h.text(`SELECT string_agg(p.id::text || ' ' || p.state || ' ' || s.id::text || ' ' || s.state || ' ' || s.desired_state::text || ' ' || m.vfolder_id::text, ',' ORDER BY p.id)
			FROM replicas p JOIN sessions s ON s.replica_id = p.id JOIN kernel_groups g ON g.session_id = s.id
			JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id WHERE p.deployment_id = $1`, d.ID.UUID())
	}
	for range 3 {
		h.round(false)
	}
	before := values()
	if !strings.Contains(before, folder.UUID().String()) {
		t.Fatalf("replica = %q, want the shared folder", before)
	}

	if _, err := shares.Revoke(w.admin, share.ID); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		h.round(false)
	}
	if after := values(); after != before {
		t.Errorf("replica after the revoke = %q, want %q", after, before)
	}
	_, err = w.store.AddRevision(ctx, deployment.AddRevisionInput{DeploymentID: d.ID, Revision: deployment.RevisionInput{ImageID: &w.image, Mounts: []deployment.MountInput{mount}}})
	if !errors.Is(err, errcode.Forbidden) {
		t.Errorf("add revision after the revoke = %v, want forbidden", err)
	}
	if n := h.count(`SELECT count(*) FROM deployment_revisions WHERE deployment_id = $1`, d.ID.UUID()); n != 1 {
		t.Errorf("revisions = %d, want the first one only", n)
	}
}
