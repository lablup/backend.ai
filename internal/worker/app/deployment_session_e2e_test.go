package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// realSessions sets what the creation of a replica session reads for the deployment: the
// relations of the resource group, the enrolment of the owner in the project (a share capped to
// the READ, as the member list makes it), a ready image and the cpu and mem of the revision.
func (h *harness) realSessions(revision uuid.UUID) {
	h.t.Helper()
	h.exec(`INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, h.proj, h.rg)
	h.exec(`INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) VALUES ($1, $2)`, h.domain, h.rg)
	err := pgx.BeginFunc(h.ctx, h.pool, func(tx pgx.Tx) error {
		return graph.New().ResetShare(h.ctx, tx, graph.Link{Scope: entity.NewID[entity.ProjectKind](h.proj).Runtime(), Entity: entity.NewID[entity.UserKind](h.owner).Runtime()}, rbac.PermissionRead)
	})
	if err != nil {
		h.t.Fatal(err)
	}
	image := h.scan(`WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('r'||gen_random_uuid()::text, 'https://r.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'img-'||gen_random_uuid()::text, 'registry.example.com', 'lib', 'img', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n
		RETURNING id`)
	h.exec(`UPDATE deployment_revisions SET image_id = $2, cluster_mode = 'single-node', cluster_size = 1 WHERE id = $1`, revision, image)
	for slot, quantity := range map[string]string{"cpu": "1", "mem": "1073741824"} {
		id := h.scan(`INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT (slot_name) DO UPDATE SET slot_name = excluded.slot_name RETURNING id`, slot)
		h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, $3::numeric)`, revision, id, quantity)
	}
}

// A refusal of the session rules ends the replica as terminated with a failure row and writes no
// session; a session that was made is a candidate of the schedule transition of the session
// Machine.
func TestRealReplicaSessionsAreRefusedOrScheduled(t *testing.T) {
	t.Parallel()
	refused := newHarnessWith(t, workersession.NewReplicaSessions())
	refused.retry = true
	d := refused.newDeployed(deployment.StrategyRolling, `{}`, 0)
	refused.realSessions(d.current)
	refused.exec(`UPDATE resource_groups SET allowed_session_types = '{interactive}' WHERE id = $1`, refused.rg)
	refused.settle(false, func() bool {
		return refused.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminated'`, d.id) > 0
	})
	if n := refused.count(`SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, d.id); n != 0 {
		t.Errorf("%d sessions exist for a refused creation", n)
	}
	rejected := `SELECT count(*) FROM transition_history h JOIN replicas r ON r.id = h.target_id
		WHERE r.deployment_id = $1 AND h.from_state = 'creating' AND h.to_state = 'terminated' AND h.result = 'failure' AND h.error_code = $2`
	if n := refused.count(rejected, d.id, deployment.CodeReplicaRejected); n == 0 {
		t.Error("the history has no failed move of the replica from creating to terminated")
	}

	h := newHarnessWith(t, workersession.NewReplicaSessions())
	ok := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.realSessions(ok.current)
	agent := h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, $1, '1', 'x86_64') RETURNING id`, h.rg)
	h.exec(`INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity) SELECT $1, id, 1099511627776 FROM resource_slot_types WHERE slot_name IN ('cpu', 'mem')`, agent)
	h.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('node', $1::text, 'agent', $2, 'alive', now(), '{}')`, "agent-"+agent.String(), agent)
	h.settle(false, func() bool {
		return h.count(`SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, ok.id) > 0
	})
	wake, err := wakeup.New(h.pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := workersession.New(h.pool, wake, secrets, workersession.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var schedule session.Transition
	for _, tr := range session.Transitions() {
		if tr.Phase == session.PhaseSchedule && tr.From == session.StatePending {
			schedule = tr
		}
	}
	candidates, err := sessions.Candidates(h.ctx, schedule, session.Scan{Base: time.Second, Maximum: time.Minute, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	made := h.scan(`SELECT id FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1) LIMIT 1`, ok.id)
	if !slices.Contains(candidates, entity.NewID[entity.SessionKind](made)) {
		t.Errorf("candidates = %v, want the session %s of the replica", candidates, made)
	}
}

// The replica session of a revision of devices asks for them.
func TestReplicaSessionsAskForTheDevicesOfTheRevision(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, workersession.NewReplicaSessions())
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.realSessions(d.current)
	h.exec(`UPDATE deployment_revisions SET cuda_devices = 2 WHERE id = $1`, d.current)
	h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, id, 0 FROM resource_slot_types WHERE slot_name = 'cuda.mem'`, d.current)
	sessions := `SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`
	h.settle(false, func() bool { return h.count(sessions, d.id) > 0 })
	devices := `SELECT max(g.cuda_devices) FROM kernel_groups g JOIN sessions s ON s.id = g.session_id
		JOIN replicas r ON r.id = s.replica_id WHERE r.deployment_id = $1`
	if n := h.count(devices, d.id); n != 2 {
		t.Errorf("cuda_devices = %d, want 2", n)
	}
}

// The worker reads the content of a complete revision and makes the session of the replica from
// it, not from the session profile of the project.
func TestReplicaSessionsOfACompleteRevisionTakeItsContent(t *testing.T) {
	t.Parallel()
	h := newHarnessWith(t, workersession.NewReplicaSessions())
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.realSessions(d.current)
	profile := h.scan(`INSERT INTO session_profiles (name, container_uid, use_sudo, kernel_environ)
		VALUES ('sp-'||gen_random_uuid()::text, 3000, false, '{"FROM":"profile"}') RETURNING id`)
	h.exec(`UPDATE projects SET session_profile_id = $2 WHERE id = $1`, h.proj, profile)
	h.exec(`UPDATE deployment_revisions SET content_complete = true, container_uid = 5000, container_main_gid = 5001,
		supplementary_gids = '{5002}', use_sudo = true, interpolation_delimiters = '[{"start":"<<","end":">>"}]',
		image_command = '{/stored,run}', image_service_ports = 'stored:http:9000' WHERE id = $1`, d.current)
	sessions := `SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`
	h.settle(false, func() bool { return h.count(sessions, d.id) > 0 })
	matched := `SELECT count(*) FROM sessions s JOIN replicas r ON r.id = s.replica_id
		JOIN kernel_groups g ON g.session_id = s.id JOIN kernels k ON k.kernel_group_id = g.id
		WHERE r.deployment_id = $1 AND k.uid = 5000 AND k.main_gid = 5001 AND k.supplementary_gids = '{5002}' AND s.use_sudo
			AND s.interpolation = '{"delimiters":[{"start":"<<","end":">>"}]}'::jsonb AND g.image_command = '{/stored,run}'
			AND EXISTS (SELECT 1 FROM session_apps a WHERE a.session_id = s.id AND a.name = 'stored' AND a.port = 9000)
			AND NOT EXISTS (SELECT 1 FROM kernel_group_environ e WHERE e.kernel_group_id = g.id)`
	if n := h.count(matched, d.id); n == 0 {
		t.Error("no session of the replicas holds the content of the revision")
	}
}
