package deploymentstore_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func (e *env) image(t *testing.T) entity.ImageID {
	t.Helper()
	return e.world().Image(t)
}

func (e *env) modelFolder(t *testing.T) entity.VFolderID {
	t.Helper()
	return e.world().ModelFolder(t)
}

func (e *env) revisionInput(t *testing.T, image entity.ImageID, folder entity.VFolderID) deployment.RevisionInput {
	t.Helper()
	return e.world().RevisionInput(t, image, folder)
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestCreateWritesTheDeploymentItsFirstRevisionAndTheGroups(t *testing.T) {
	e := newEnv(t)
	in := deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: revisionOfPorts(e.image(t)),
	}
	got, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.OwnerID.UUID() != e.user || got.CreatorID == nil || got.CreatorID.UUID() != e.user {
		t.Fatalf("owner = %v, creator = %v, want the acting user", got.OwnerID, got.CreatorID)
	}
	id := got.ID.UUID()
	var target, primary uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT target_revision_id, primary_replica_group_id FROM deployments WHERE id = $1`, id).Scan(&target, &primary); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM deployment_revisions WHERE id = $1 AND deployment_id = $2 AND revision_number = 1`, target, id); n != 1 {
		t.Fatalf("the target revision is the first revision of the deployment: %d rows", n)
	}
	if n := e.count(t, `SELECT count(*) FROM replica_groups WHERE id = $1 AND deployment_id = $2`, primary, id); n != 1 {
		t.Fatalf("the primary replica group is of the deployment: %d rows", n)
	}
	if n := e.count(t, `SELECT count(*) FROM session_groups g JOIN replica_groups r ON r.session_group_id = g.id WHERE r.id = $1 AND g.project_id = $2`, primary, e.project); n != 1 {
		t.Fatalf("the primary replica group has a session group of the project: %d rows", n)
	}
	if got.TargetRevisionID == nil || *got.TargetRevisionID != target {
		t.Fatalf("target revision = %v, want %s", got.TargetRevisionID, target)
	}
	if _, err := e.store.Get(e.admin, got.ID); err != nil {
		t.Fatalf("the deployment has its node in the graph: %v", err)
	}
	if e.wake.n.Load() != 1 {
		t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
	}
}

func TestActivate(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	current := e.revision(t, id, 1)
	next := e.revision(t, id, 2)
	group := e.replicaGroup(t, id, current)
	e.exec(t, `UPDATE deployments SET primary_replica_group_id = $2, target_revision_id = $3 WHERE id = $1`, id.UUID(), group, current)
	activate := func(revision uuid.UUID) error {
		_, err := e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: id, RevisionID: entity.NewFieldID[deployment.RevisionKind](revision)})
		return err
	}
	t.Run("the current revision with nothing under way is a conflict", func(t *testing.T) {
		wantKind(t, activate(current), errcode.Conflict)
		if e.wake.n.Load() != 0 {
			t.Fatal("a refused activation does not wake the worker")
		}
	})
	t.Run("the current revision while another revision is the target is accepted", func(t *testing.T) {
		e.exec(t, `UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, id.UUID(), next)
		if err := activate(current); err != nil {
			t.Fatal(err)
		}
		e.exec(t, `UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, id.UUID(), current)
		e.wake.n.Store(0)
	})
	t.Run("another revision becomes the target and wakes the worker", func(t *testing.T) {
		if err := activate(next); err != nil {
			t.Fatal(err)
		}
		var target uuid.UUID
		if err := e.pool.QueryRow(t.Context(), `SELECT target_revision_id FROM deployments WHERE id = $1`, id.UUID()).Scan(&target); err != nil || target != next {
			t.Fatalf("target = %s, err = %v, want %s", target, err, next)
		}
		if e.wake.n.Load() != 1 {
			t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
		}
	})
	t.Run("the target revision again does not wake the worker", func(t *testing.T) {
		if err := activate(next); err != nil {
			t.Fatal(err)
		}
		if e.wake.n.Load() != 1 {
			t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
		}
	})
}

func TestAddRevisionPrunesPastTheHistoryLimit(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	first := e.revision(t, id, 1)
	e.exec(t, `UPDATE deployments SET target_revision_id = $2, revision_history_limit = 2 WHERE id = $1`, id.UUID(), first)
	image := e.image(t)
	for range 3 {
		if _, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: id, Revision: deployment.RevisionInput{ImageID: &image}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM deployment_revisions WHERE deployment_id = $1`, id.UUID()); n != 3 {
		t.Fatalf("revisions = %d, want the target and the newest 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM deployment_revisions WHERE id = $1`, first); n != 1 {
		t.Fatal("the target revision is not pruned")
	}
	if e.wake.n.Load() != 0 {
		t.Fatalf("a revision added without activation wakes nobody, notifications = %d", e.wake.n.Load())
	}
}

func TestPurgeOfTheLastRuleClearsTheDesiredCountAndWakesTheWorker(t *testing.T) {
	e := newEnv(t)
	preset := e.scan(t, `INSERT INTO metric_presets (name, metric_name, query_template, filter_labels, group_labels, target_type)
		VALUES ($1, 'm', 'avg(m{${{labels}}}) by (${{group_by}})', '{}', '{}', 'session') RETURNING id`, "mp"+suffix())
	id := e.insert(t, fixture{name: "web"})
	rule := func() deployment.AutoScalingRule {
		min := "0.5"
		r, err := e.store.CreateRule(e.admin, id, deployment.RuleInput{MetricPresetID: entity.NewID[entity.MetricPresetKind](preset), StepSize: 1, CooldownSeconds: 60, MinThreshold: &min})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first, second := rule(), rule()
	e.exec(t, `UPDATE deployments SET desired_replica_count = 4 WHERE id = $1`, id.UUID())
	if _, err := e.store.PurgeRule(e.admin, first.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND desired_replica_count = 4`, id.UUID()); n != 1 || e.wake.n.Load() != 0 {
		t.Fatalf("a rule is left: desired count kept = %d, notifications = %d", n, e.wake.n.Load())
	}
	if _, err := e.store.PurgeRule(e.admin, second.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1 AND desired_replica_count IS NULL`, id.UUID()); n != 1 || e.wake.n.Load() != 1 {
		t.Fatalf("the last rule is gone: desired count cleared = %d, notifications = %d", n, e.wake.n.Load())
	}
}

func TestReplicaSearchFillsTheSessionAndTheHealthState(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	replica := e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic) VALUES ($1, $2, $3, 'running', now(), 'active') RETURNING id`, id.UUID(), group, revision)
	other := e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic) VALUES ($1, $2, $3, 'running', now(), 'active') RETURNING id`, id.UUID(), group, revision)
	session := e.scan(t, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, replica_id)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, 'running', 'strict', '{}', 'running', now(), now(), $3) RETURNING id`, e.group, e.project, replica)
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state) VALUES ('health_check', $2, 'replica', $1, 'healthy')`, replica, "hc-"+suffix())
	search := func(f deployment.ReplicaFilter) []deployment.Replica {
		res, err := e.store.SearchReplicas(e.admin, id, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]{Filter: f, Skip: query.Skip{}})
		if err != nil {
			t.Fatal(err)
		}
		return res.Items
	}
	items := search(deployment.ReplicaFilter{})
	if len(items) != 2 {
		t.Fatalf("replicas = %d, want 2", len(items))
	}
	for _, r := range items {
		switch r.ID.UUID() {
		case replica:
			if r.SessionID == nil || r.SessionID.UUID() != session || r.HealthState == nil || *r.HealthState != "healthy" {
				t.Fatalf("replica = %+v, want its session and the health state healthy", r)
			}
		case other:
			if r.SessionID != nil || r.HealthState != nil {
				t.Fatalf("replica = %+v, want no session and no health state", r)
			}
		}
	}
	sessionID := session
	if got := search(deployment.ReplicaFilter{SessionID: &query.UUIDFilter{Equals: &sessionID}}); len(got) != 1 || got[0].ID.UUID() != replica {
		t.Fatalf("session filter = %+v, want the replica of the session", got)
	}
	healthy := "healthy"
	if got := search(deployment.ReplicaFilter{HealthState: &query.StringFilter{Equals: &healthy}}); len(got) != 1 || got[0].ID.UUID() != replica {
		t.Fatalf("health filter = %+v, want the healthy replica", got)
	}
	if got := search(deployment.ReplicaFilter{Not: []deployment.ReplicaFilter{{HealthState: &query.StringFilter{Equals: &healthy}}}}); len(got) != 1 || got[0].ID.UUID() != other {
		t.Fatalf("NOT filter = %+v, want the other replica", got)
	}
}

func TestUpdateWakesTheWorkerOnlyForAChangedValue(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web", replicaCount: 2})
	update := func(count int32) {
		if _, err := e.store.Update(e.admin, id, deployment.UpdateInput{ReplicaCount: patch.Set(count)}); err != nil {
			t.Fatal(err)
		}
	}
	update(2)
	if e.wake.n.Load() != 0 {
		t.Fatalf("the same replica count wakes nobody, notifications = %d", e.wake.n.Load())
	}
	update(3)
	if e.wake.n.Load() != 1 {
		t.Fatalf("a new replica count wakes the worker, notifications = %d", e.wake.n.Load())
	}
}

func TestUpdateWakesTheWorkerWhenTheEffectiveCountChanges(t *testing.T) {
	e := newEnv(t)
	desired := 5
	id := e.insert(t, fixture{name: "web", replicaCount: 2, desiredCount: &desired})
	// The same replica count clears the desired count of an auto scaling rule: the worker aims
	// at 2 instead of 5.
	if _, err := e.store.Update(e.admin, id, deployment.UpdateInput{ReplicaCount: patch.Set(int32(2))}); err != nil {
		t.Fatal(err)
	}
	if e.wake.n.Load() != 1 {
		t.Fatalf("notifications = %d, want 1", e.wake.n.Load())
	}
}

// A replica without a session that has what the worker observes of it and an allocation does not
// break the reads of the deployment.
func TestReadsOfADeploymentTakeAnObservedReplicaWithoutASession(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	replica := e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, reason, started_at, terminated_at)
		VALUES ($1, $2, $3, 'running', now(), 'active', 'pod', 'r', now(), now()) RETURNING id`, id.UUID(), group, revision)
	e.exec(t, `INSERT INTO resource_allocations (replica_id, resource_slot_type_id, requested)
		SELECT $1, id, 1 FROM resource_slot_types WHERE slot_name = 'cpu'`, replica)
	replicas, err := e.store.SearchReplicas(e.admin, id, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]{})
	if err != nil || len(replicas.Items) != 1 || replicas.Items[0].SessionID != nil {
		t.Fatalf("SearchReplicas = %+v, %v; want the replica with no session", replicas, err)
	}
	found, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{})
	if err != nil || found.Total != 1 {
		t.Fatalf("GlobalSearch = %+v, %v; want the deployment", found, err)
	}
	sessions, err := e.store.ListSessions(e.admin, id, session.SearchInput{})
	if err != nil || sessions.Total != 0 {
		t.Fatalf("ListSessions = %+v, %v; want none", sessions, err)
	}
}

func TestSearchOfAReplicaRelationWithASessionFilterMatchesTheSessionsOfTheReplicas(t *testing.T) {
	e := newEnv(t)
	e.insert(t, fixture{name: "web"})
	session := uuid.Must(uuid.NewV7())
	f := deployment.Filter{Replicas: &query.Relation[deployment.ReplicaFilter]{Some: &deployment.ReplicaFilter{SessionID: &query.UUIDFilter{Equals: &session}}}}
	res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 {
		t.Fatalf("total = %d, want 0: no replica has the session", res.Total)
	}
}

// A deployment filter on the replicas reads the session and the health state of a replica: only
// the deployment whose replica has the session, or the healthy health state, is found.
func TestSearchOfAReplicaRelationFindsTheReplicaOfTheSessionAndTheHealthState(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	other := e.insert(t, fixture{name: "other"})
	session := e.sessionOfUser(t, sessionSeed{dep: id, project: e.project})
	e.sessionOfUser(t, sessionSeed{dep: other, project: e.project})
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state)
		SELECT 'health_check', 'hc-'||r.id::text, 'replica', r.id, 'healthy' FROM replicas r JOIN sessions s ON s.replica_id = r.id WHERE s.id = $1`, session.UUID())
	sessionID, healthy := session.UUID(), "healthy"
	for name, f := range map[string]deployment.ReplicaFilter{
		"session":      {SessionID: &query.UUIDFilter{Equals: &sessionID}},
		"health state": {HealthState: &query.StringFilter{Equals: &healthy}},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := e.store.GlobalSearch(e.admin, deployment.SearchInput{Filter: deployment.Filter{Replicas: &query.Relation[deployment.ReplicaFilter]{Some: &f}}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != id {
				t.Fatalf("deployments = %+v, want only the deployment of the replica", res)
			}
		})
	}
}

func TestListSessionsOfADeploymentHasTheSessionsOfItsReplicas(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	other := e.insert(t, fixture{name: "other"})
	want := e.sessionOfUser(t, sessionSeed{dep: id, project: e.project})
	e.sessionOfUser(t, sessionSeed{dep: other, project: e.project})
	res, err := e.store.ListSessions(e.admin, id, session.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != want {
		t.Fatalf("sessions = %+v, want only the session of the replica of the deployment", res)
	}
}

// A preset whose resource options hold a key other than shmem cannot be used to create a
// revision until an administrator fixes the preset: the revision is rejected with the key in the
// message.
func TestAddModelRevisionChecksTheResourceOptionsMergedWithThePreset(t *testing.T) {
	e := newEnv(t)
	m := e.servedModel(t)
	add := m.revisionInput(false)
	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts)
		VALUES ($1, 'old', 1, $2, '{"swap": "1g"}') RETURNING id`, e.variant, add.Revision.ImageID.UUID())
	presetID := entity.NewID[entity.DeploymentPresetKind](preset)
	add.Revision.PresetID = &presetID
	_, err := e.store.AddModelRevision(e.admin, add, noFile())
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "swap") {
		t.Fatalf("AddModelRevision = %v, want InvalidInput that names swap", err)
	}
}

func TestCreateOfAGeneralDeploymentKeepsThePortsTheHealthCheckAndTheMetricsEndpoint(t *testing.T) {
	e := newEnv(t)
	image := e.image(t)
	got, err := e.store.Create(e.admin, deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "web",
		Revision: deployment.RevisionInput{
			ImageID:         &image,
			Ports:           []deployment.Port{{Port: 8000, Protocol: deployment.PortHTTP}, {Port: 9100, Protocol: deployment.PortTCP}},
			HealthCheck:     &deployment.HealthCheckInput{Port: 8000},
			MetricsEndpoint: &deployment.MetricsEndpoint{Port: 9100, Path: "/metrics"},
		},
	})

	if err != nil {
		t.Fatal(err)
	}
	if got.ManagedBy != nil || got.TargetRevisionID == nil {
		t.Fatalf("managedBy = %v, target = %v", got.ManagedBy, got.TargetRevisionID)
	}
	rev, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](*got.TargetRevisionID))
	if err != nil {
		t.Fatal(err)
	}
	page, err := e.store.SearchRevisions(e.admin, got.ID, deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("revisions = %d", len(page.Items))
	}
	if n := e.count(t, `SELECT count(*) FROM model_revisions WHERE model_deployment_id = $1`, got.ID.UUID()); n != 0 {
		t.Fatal("a general revision names a model")
	}
	wantPorts := []deployment.Port{{Port: 8000, Protocol: deployment.PortHTTP}, {Port: 9100, Protocol: deployment.PortTCP}}
	wantCheck := deployment.HealthCheck{Port: 8000, Path: "/health", Interval: 10, MaxRetries: 10, InitialDelay: 60, MaxWaitTime: 15, ExpectedStatusCode: 200}
	for _, v := range []deployment.Revision{rev, page.Items[0]} {
		if !slices.Equal(v.Ports, wantPorts) {
			t.Fatalf("ports = %v", v.Ports)
		}
		if v.HealthCheck == nil || *v.HealthCheck != wantCheck {
			t.Fatalf("healthCheck = %v", v.HealthCheck)
		}
		if v.MetricsEndpoint == nil || *v.MetricsEndpoint != (deployment.MetricsEndpoint{Port: 9100, Path: "/metrics"}) {
			t.Fatalf("metricsEndpoint = %v", v.MetricsEndpoint)
		}
	}
}

func TestCreateOfAModelDeploymentNeedsTheRuntimeVariantAndTheModelFolder(t *testing.T) {
	e := newEnv(t)
	image, folder := e.image(t), e.modelFolder(t)
	variant := entity.NewID[entity.RuntimeVariantKind](e.variant)
	mount := &deployment.ModelMountInput{VFolderID: folder}
	const needsVariant = "runtimeVariantId is needed for a model"
	for name, c := range map[string]struct {
		revision deployment.RevisionInput
		reason   string
	}{
		"a model definition without a runtime variant": {deployment.RevisionInput{ImageID: &image, ModelMount: mount, ModelDefinition: []byte(`{"models": []}`)}, needsVariant},
		"a preset value without a runtime variant":     {deployment.RevisionInput{ImageID: &image, ModelMount: mount, PresetValues: []deployment.PresetValueInput{{RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7())), Value: "1"}}}, needsVariant},
		"a model folder without a runtime variant":     {deployment.RevisionInput{ImageID: &image, ModelMount: mount}, needsVariant},
		"a runtime variant without a model folder":     {deployment.RevisionInput{ImageID: &image, RuntimeVariantID: &variant}, "modelMountConfig is needed for a model deployment"},
	} {
		_, err := e.store.CreateModel(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: "web", Revision: c.revision,
		}, noFile())

		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s = %v, want InvalidInput that says %q", name, err, c.reason)
		}
	}
}

// A replica that runs without a session reads with what the worker observed of it, in a replica
// group that has no session group.
func TestReadsOfAReplicaWithoutASessionGiveItsObservedValues(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	revision := e.revision(t, id, 1)
	group := e.replicaGroup(t, id, revision)
	e.exec(t, `UPDATE replica_groups SET session_group_id = NULL WHERE id = $1`, group)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ('node', $1, '1', 'x86_64') RETURNING id`, e.group)
	replica := e.scan(t, `INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, agent_id, reason, started_at, terminated_at)
		VALUES ($1, $2, $3, 'terminated', now(), 'inactive', 'pod', $4, 'Evicted', now() - interval '1 hour', now()) RETURNING id`, id.UUID(), group, revision, agent)
	check := func(name string, r deployment.Replica) {
		t.Helper()
		if r.SessionID != nil || r.State != deployment.ReplicaTerminated || r.AgentID == nil || r.AgentID.UUID() != agent ||
			r.Reason == nil || *r.Reason != "Evicted" || r.StartedAt == nil || r.TerminatedAt == nil {
			t.Fatalf("%s = %+v; want the observed values and no session", name, r)
		}
	}
	replicas, err := e.store.SearchReplicas(e.admin, id, deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]{})
	if err != nil || len(replicas.Items) != 1 {
		t.Fatalf("SearchReplicas = %+v, %v; want one replica", replicas, err)
	}
	check("SearchReplicas", replicas.Items[0])
	got, err := e.store.GetReplica(e.admin, entity.NewID[deployment.ReplicaKind](replica))
	if err != nil {
		t.Fatalf("GetReplica: %v", err)
	}
	check("GetReplica", got)
	g, err := e.store.GetGroup(e.admin, entity.NewID[deployment.ReplicaGroupKind](group))
	if err != nil || g.SessionGroupID != nil {
		t.Fatalf("GetGroup = %+v, %v; want no session group", g, err)
	}
	groups, err := e.store.SearchGroups(e.admin, id, deployment.Search[deployment.GroupFilter, deployment.GroupOrder]{})
	if err != nil {
		t.Fatalf("SearchGroups: %v", err)
	}
	found := false
	for _, item := range groups.Items {
		if item.ID.UUID() != group {
			continue
		}
		found = true
		if item.SessionGroupID != nil {
			t.Fatalf("SearchGroups = %+v; want no session group", item)
		}
	}
	if !found {
		t.Fatalf("SearchGroups = %+v; want the group", groups.Items)
	}
}
