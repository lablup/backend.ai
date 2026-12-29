package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// The deployments of v1 (the table endpoints) with their revisions, replica groups, routes, access
// tokens, auto scaling rules and policies. The values and their ranges are from 26.10.3:
//   - common/data/endpoint/types.py (EndpointLifecycle, ScalingState) and manager/data/deployment/
//     types.py (DeploymentLifecycleSubStep, RouteStatus, RouteSubStatus, ReplicaGroupLifecycle,
//     DeploymentOptions)
//   - models/endpoint/row.py and creators.py (a deployment is created in its project and its
//     session owner; the token of a deployment), models/routing/row.py, replica_group/row.py,
//     session_group/creators.py, deployment_revision/row.py, deployment_policy/row.py
//   - common/types.py (ClusterMode, MountInfoEntry with the legacy key kernel_path,
//     AutoScalingMetricSource, MountPermission) and common/config.py (ModelDefinition)
//   - alembic c1a7f3e0d94b (tokens and revisions have a foreign key to their deployment) and
//     ecc9f6322be4 (the owner and the creator of a deployment have none)
//
// A runtime variant and a variant preset are here as the revisions refer to them; their cases are
// not. 0047 moves the metric presets, 0048 the variant presets, 0051 the deployments, 0052 the
// replica sessions, 0084 the model deployment tables and 0111 moves every deployment that has a
// revision with a runtime variant to a model deployment.
//
// The data has no designated agent (it needs an agent), no deployment history and no
// deployment_auto_scaling_policies row (no code of 26.10.3 writes one).

const (
	dpDomainID    = "33510000-0000-7000-8000-000000000001"
	dpResourceID  = "33510000-0000-7000-8000-000000000002"
	dpOwner       = "33510000-0000-7000-8000-000000000101"
	dpGoneOwner   = "33510000-0000-7000-8000-000000000102"
	dpPurgedOwner = "33510000-0000-7000-8000-0000000001ff"
	dpProject     = "33510000-0000-7000-8000-000000000201"
	dpVariant     = "33510000-0000-7000-8000-000000000301"
	dpVariantSet  = "33510000-0000-7000-8000-000000000302"
	dpPreset      = "33510000-0000-7000-8000-000000000303"
)

// The kinds of the ids dpID makes.
const (
	dpDeploymentKind = iota + 1
	dpRevisionKind
	dpGroupKind
	dpSessionGroupKind
	dpRouteKind
	dpSessionKind
	dpTokenKind
	dpRuleKind
	dpSlotKind
	dpPolicyKind
)

const (
	dpDestroyedAt = ago(24 * time.Hour)
	dpCreatedAt   = ago(96 * time.Hour)
)

func dpID(kind, n int) string { return fmt.Sprintf("33510000-%04d-7000-8000-%012d", kind, n) }

// v1Deployment is one endpoint of v1 and what it means in v2.
type v1Deployment struct {
	n     int
	name  string
	stage string
	// sub is the sub_step of a deploying deployment.
	sub string
	// state is the one of v2, empty when the deployment is deleted.
	state        string
	owner        string
	replicas     int
	desired      any
	historyLimit int
	// revisions is how many revisions the deployment has; the current one is the last.
	revisions int
	group     string // lifecycle of its replica group, empty for no group
	options   values
}

func (d v1Deployment) id() string { return dpID(dpDeploymentKind, d.n) }

// The deployments other rows point at.
const (
	dpReady     = 4
	dpDeploying = 5
	dpDestroyed = 8
)

func v1Deployments() []v1Deployment {
	strict := values{"agent_selection_policy": "strict", "handler_options": values{"default": values{"timeout": 60}}}
	list := []v1Deployment{
		{name: "pending", stage: "pending", state: "pending", replicas: 1},
		{name: "created", stage: "created", state: "ready", revisions: 1, group: "stable"},
		{name: "scaling", stage: "scaling", state: "ready", revisions: 1, group: "stable", replicas: 2, desired: 3},
		{name: "ready", stage: "ready", state: "ready", revisions: 3, group: "stable", replicas: 1, options: strict},
		{name: "deploying", stage: "deploying", sub: "deploying_provisioning", state: "deploying", revisions: 2, group: "rolling", replicas: 1},
		{name: "rolling-back", stage: "deploying", sub: "deploying_rolling_back", state: "rolling_back", revisions: 2, group: "failed", replicas: 1},
		{name: "destroying", stage: "destroying", state: "terminating", revisions: 1, group: "draining"},
		{name: "destroyed", stage: "destroyed", state: "terminated", revisions: 1, group: "drained", replicas: -1, desired: -1},
		{name: strings.Repeat("d", 512), stage: "ready", state: "ready", revisions: 1, group: "stable", historyLimit: -1},
		{name: "배포 🚀", stage: "pending", state: "ready", revisions: 1, group: "stable"},
		{name: "of-a-deleted-owner", stage: "ready", state: "ready", owner: dpGoneOwner, revisions: 1, group: "stable"},
		{name: "destroyed-of-a-purged-owner", stage: "destroyed", owner: dpPurgedOwner, replicas: -1},
	}
	for i := range list {
		d := &list[i]
		d.n = i + 1
		if d.owner == "" {
			d.owner = dpOwner
		}
		if d.historyLimit == 0 {
			d.historyLimit = 10
		}
		if d.options == nil {
			d.options = values{}
		}
	}
	return list
}

// revisionID is the id of the i-th revision of d, from 1.
func (d v1Deployment) revisionID(i int) string { return dpID(dpRevisionKind, d.n*10+i) }

// terminated says that v2 keeps no replica group of d.
func (d v1Deployment) terminated() bool { return d.state == "terminated" }

func (d v1Deployment) rows() []row {
	id := d.id()
	var tag, sub, destroyed, public, primary, group any
	if d.sub != "" {
		sub = d.sub
	}
	if d.stage == "destroyed" {
		destroyed = dpDestroyedAt
	}
	if d.n == dpReady {
		tag, public = "made-up-tag", true
	}
	if d.group != "" {
		group = dpID(dpGroupKind, d.n)
		if !d.terminated() {
			primary = group
		}
	}
	v := values{
		"id": id, "name": d.name, "created_user": d.owner, "session_owner": d.owner, "replicas": d.replicas,
		"desired_replicas": d.desired, "domain": "dp-domain", "project": dpProject, "resource_group": "dp-group",
		"lifecycle_stage": d.stage, "sub_step": sub, "tag": tag, "open_to_public": public, "created_at": dpCreatedAt,
		"destroyed_at": destroyed, "revision_history_limit": d.historyLimit, "options": d.options,
	}
	r := row{name: fmt.Sprintf("deployment %d", d.n), table: "endpoints", values: v}
	key := values{"id": id}
	if d.state == "" {
		r.want = []want{{table: "deployments", key: key, gone: "0051 deletes a destroyed deployment whose owner is not a user"}}
		return []row{r}
	}
	history, timeout, policy := d.historyLimit, 7200, "preferred"
	if history <= 0 {
		history = math.MaxInt32
	}
	if d.n == dpReady {
		timeout, policy = 60, "strict"
	}
	var creator any = d.owner
	desiredState := "ready"
	if d.stage == "destroying" || d.stage == "destroyed" {
		desiredState = "terminated"
	}
	var target, managed, tags any = nil, nil, []any{}
	if tag != nil {
		tags = []any{tag}
	}
	if d.stage == "deploying" {
		target = d.revisionID(d.revisions)
	}
	if d.revisions > 0 {
		managed = "model_deployment"
	}
	strategy, settings := "rolling", values{}
	switch d.n {
	case dpReady:
		settings = values{"max_surge": 1, "max_unavailable": 0}
	case dpDeploying:
		strategy, settings = "blue_green", values{"auto_promote": true, "promote_delay_seconds": 0}
	}
	var terminatedAt any
	if d.terminated() {
		terminatedAt = dpDestroyedAt
	}
	var open any = false
	if public != nil {
		open = public
	}
	r.want = []want{{table: "deployments", key: key, values: values{
		"name": d.name, "project_id": dpProject, "domain_id": dpDomainID, "resource_group_id": dpResourceID,
		"owner_id": d.owner, "creator_id": creator, "replica_count": max(d.replicas, 0),
		"desired_replica_count": nonNegative(d.desired), "revision_history_limit": history, "state": d.state,
		"desired_state": desiredState, "strategy": strategy, "strategy_settings": settings,
		"deploying_timeout_seconds": timeout, "agent_selection_policy": policy, "tags": tags, "open_to_public": open,
		"created_at": dpCreatedAt, "terminated_at": terminatedAt, "primary_replica_group_id": primary,
		"target_revision_id": target, "managed_by": managed,
	}}}
	if d.revisions > 0 {
		r.want = append(r.want, want{table: "model_deployments", key: key})
	}
	rows := []row{r}
	rows = append(rows, entityRows(r.name, "deployment", id, dpProject, d.owner)...)
	if d.revisions > 0 {
		node := ref{table: "virtual_entities", column: "id", key: values{"entity_type": "model_deployment", "entity_id": id}}
		for _, owner := range []string{nodeID(dpProject), nodeID(d.owner)} {
			rows[0].want = append(rows[0].want,
				want{table: "entity_memberships", key: values{"virtual_entity_id": owner, "member_entity_id": node}, values: values{"capped": false}},
				want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": owner}},
			)
		}
	}
	for i := 1; i <= d.revisions; i++ {
		rows = append(rows, d.revisionRows(i)...)
	}
	if d.group != "" {
		rows = append(rows, d.groupRows()...)
	}
	return rows
}

func nonNegative(v any) any {
	if n, ok := v.(int); ok {
		return max(n, 0)
	}
	return v
}

// late points the deployment at its replica group, which refers to it.
func (d v1Deployment) late() values {
	if d.group == "" {
		return nil
	}
	v := values{"primary_replica_group_id": dpID(dpGroupKind, d.n)}
	if d.stage == "deploying" {
		v["deploying_revision_id"] = d.revisionID(d.revisions)
	}
	return v
}

func (d v1Deployment) groupRows() []row {
	id, sessions := dpID(dpGroupKind, d.n), dpID(dpSessionGroupKind, d.n)
	current := d.revisionID(d.revisions)
	var target any
	if d.stage == "deploying" && d.revisions > 1 {
		current, target = d.revisionID(d.revisions-1), d.revisionID(d.revisions)
	}
	state := map[string]string{"stable": "ready", "rolling": "deploying", "failed": "terminating", "draining": "terminating", "drained": "terminated"}[d.group]
	rows := []row{
		{
			name: "session group " + sessions, table: "session_groups",
			values: values{"id": sessions, "domain_id": dpDomainID, "project_id": dpProject, "owner_user_id": d.owner,
				"placement_direction": "spread", "placement_enforcement": "preferred", "created_at": dpCreatedAt},
			want: []want{{table: "session_groups", key: values{"id": sessions}, values: values{"project_id": dpProject, "owner_user_id": d.owner}}},
		},
		{
			name: "replica group " + id, table: "replica_groups",
			values: values{"id": id, "deployment_id": d.id(), "current_revision_id": current, "target_revision_id": target,
				"desired_current_replica_count": max(d.replicas, 0), "session_group_id": sessions, "lifecycle": d.group, "rollout": values{}},
			want: []want{{table: "replica_groups", key: values{"id": id}, values: values{
				"deployment_id": d.id(), "current_revision_id": current, "target_revision_id": target, "state": state,
				"session_group_id": sessions,
			}}},
		},
	}
	return append(rows, entityRows("session group "+sessions, "session_group", sessions, dpProject, d.owner)...)
}

// The environment and the model definitions of the revisions, in turn: empty, Unicode, long, and
// a definition without the key models, as an earlier writer could leave it.
func dpRevisionValues(n int) (environ values, definition any) {
	switch n % 4 {
	case 0:
		return values{}, nil
	case 1:
		return values{"EMPTY": "", "이름": "값 🚀"}, values{"models": []any{}}
	case 2:
		return values{"LONG": strings.Repeat("v", 16384)}, values{"models": []any{values{
			"name": "made-up", "model_path": "/models/" + strings.Repeat("p", 512),
		}}}
	default:
		return values{"NULL_VALUE": nil}, values{}
	}
}

func (d v1Deployment) revisionRows(i int) []row {
	id := d.revisionID(i)
	n := d.n*10 + i
	environ, definition := dpRevisionValues(n)
	var image, vfolder, groupName any = imageID(1), vfID(vfFolderKind, vfData), "dp-group"
	var subpath any
	after := vfolder
	switch {
	case d.n == dpDestroyed:
		image, vfolder, after = nil, vfID(vfFolderKind, vfGoneFolder), nil
	case d.name == "destroying":
		vfolder, after = nil, nil
	}
	clusterMode, clusterAfter := "SINGLE_NODE", "single-node"
	if i%2 == 0 {
		clusterMode, clusterAfter, subpath = "multi-node", "multi-node", "sub/path"
	}
	var group any = dpResourceID
	// A revision keeps the name of a resource group that is gone.
	if d.n == dpDestroyed {
		groupName, group = "dp-gone-group", nil
	}
	mounts, presets := []any{}, []any{}
	var mountWants []want
	if d.n == dpReady {
		switch i {
		case 1:
			mounts = []any{values{"vfolder_id": vfID(vfFolderKind, vfTeamData), "mount_destination": "/data", "mount_perm": "rw", "subpath": "a"}}
			mountWants = []want{dpMountWant(id, values{"vfolder_id": vfID(vfFolderKind, vfTeamData), "mount_destination": "/data", "mount_permission": "rw", "subpath": "a"})}
		case 2:
			// The legacy keys, and no permission: the default of the folder.
			mounts = []any{values{"vfid": vfID(vfFolderKind, vfTeamData), "kernel_path": "/legacy", "vfsubpath": "b"}}
			mountWants = []want{dpMountWant(id, values{"vfolder_id": vfID(vfFolderKind, vfTeamData), "mount_destination": "/legacy", "mount_permission": "ro", "subpath": "b"})}
		default:
			mounts = []any{values{"vfolder_id": dpPurgedOwner, "mount_destination": nil, "mount_perm": nil, "subpath": nil}}
			mountWants = []want{dpMountWant(id, values{"vfolder_id": nil, "mount_destination": nil, "mount_permission": "ro", "subpath": nil})}
			// Two entries of one preset, and one of a preset that does not exist.
			presets = []any{
				values{"preset_id": dpPreset, "value": "first"},
				values{"preset_id": dpPreset, "value": "last"},
				values{"preset_id": dpPurgedOwner, "value": "of no preset"},
			}
			mountWants = append(mountWants, want{
				table: "deployment_revision_runtime_variant_preset_values", key: values{"deployment_revision_id": id},
				values: values{"runtime_variant_preset_id": dpPreset, "preset_target": "env", "value_type": "str", "key": "MADE_UP", "value": "last"},
			})
		}
	}
	v := values{
		"id": id, "endpoint": d.id(), "revision_number": i, "image": image, "model": vfolder, "resource_group": groupName,
		"cluster_mode": clusterMode, "cluster_size": i, "environ": environ, "model_definition": definition,
		"runtime_variant_id": dpVariant, "extra_mounts": mounts, "preset_values": presets, "vfolder_subpath": subpath,
		"created_at": dpCreatedAt,
	}
	r := row{name: "revision " + id, table: "deployment_revisions", values: v}
	r.want = []want{
		{table: "deployment_revisions", key: values{"id": id}, values: values{
			"deployment_id": d.id(), "revision_number": i, "image_id": image, "model_vfolder_id": after,
			"model_mount_subpath": subpath, "model_mount_permission": "ro", "resource_group_id": group,
			"cluster_mode": clusterAfter, "cluster_size": i, "environ": environ, "model_definition": definition,
			"runtime_variant_id": dpVariant, "termination_grace_period": 30.0,
		}},
		{table: "model_revisions", key: values{"deployment_revision_id": id}, values: values{
			"model_deployment_id": d.id(), "revision_number": i, "image_id": image, "model_vfolder_id": after,
			"cluster_mode": clusterAfter, "environ": environ, "model_definition_override": definition,
			"model_definition_resolved": definition != nil, "runtime_variant_id": dpVariant,
		}},
	}
	r.want = append(r.want, mountWants...)
	slot := dpID(dpSlotKind, n)
	cpu := ref{table: "resource_slot_types", column: "id", key: values{"slot_name": "cpu"}}
	return []row{r, {
		name: "slot of " + id, table: "deployment_revision_resource_slots",
		values: values{"id": slot, "revision_id": id, "slot_name": "cpu", "quantity": 0.5},
		want: []want{{table: "deployment_revision_resource_slots",
			key: values{"deployment_revision_id": id, "resource_slot_type_id": cpu}, values: values{"quantity": 0.5}}},
	}}
}

func dpMountWant(revision string, v values) want {
	return want{table: "deployment_revision_mounts", key: values{"deployment_revision_id": revision}, values: v}
}

// dpRouteRows are the routes of v1 and the sessions that served them, which the operator ended
// before the upgrade (0015 stops otherwise).
func dpRouteRows() []row {
	deployments := v1Deployments()
	var rows []row
	for i, c := range []struct {
		deployment                     int
		status, sub, traffic           string
		state, trafficAfter            string
		session, noGroup, lostRevision bool
	}{
		{deployment: dpReady, status: "running", traffic: "active", state: "running", trafficAfter: "active", session: true},
		{deployment: dpReady, status: "provisioning", sub: "pending", traffic: "inactive", state: "creating", trafficAfter: "inactive", noGroup: true},
		{deployment: dpReady, status: "provisioning", sub: "warming_up", traffic: "active", state: "running", trafficAfter: "inactive", session: true},
		{deployment: dpReady, status: "terminating", sub: "draining", traffic: "active", state: "terminating", trafficAfter: "inactive", session: true},
		{deployment: dpDeploying, status: "terminated", traffic: "inactive", state: "terminated", trafficAfter: "inactive", session: true, lostRevision: true},
		{deployment: dpReady, status: "failed_to_start", traffic: "inactive", noGroup: true},
	} {
		d := deployments[c.deployment-1]
		id := dpID(dpRouteKind, i+1)
		var session, sub, group, revision, revisionAfter any
		if c.sub != "" {
			sub = c.sub
		}
		if !c.noGroup {
			group = dpID(dpGroupKind, d.n)
		}
		revision, revisionAfter = d.revisionID(1), d.revisionID(1)
		if c.lostRevision {
			revision, revisionAfter = dpPurgedOwner, nil
		}
		if c.session {
			session = dpID(dpSessionKind, i+1)
			rows = append(rows, dpSessionRows(dpID(dpSessionKind, i+1), d.owner)...)
		}
		after := want{table: "replicas", key: values{"id": id}, values: values{
			"deployment_id": d.id(), "replica_group_id": dpID(dpGroupKind, d.n), "revision_id": revisionAfter,
			"state": c.state, "traffic": c.trafficAfter,
		}}
		if c.state == "" {
			after = want{table: "replicas", key: after.key, gone: "0051 deletes a finished replica without a replica group"}
		}
		rows = append(rows, row{
			name: fmt.Sprintf("route %d %s", i+1, c.status), table: "routings",
			values: values{"id": id, "endpoint": d.id(), "session": session, "session_owner": d.owner, "domain": "dp-domain",
				"project": dpProject, "status": c.status, "sub_status": sub, "traffic_status": c.traffic, "traffic_ratio": 1.0,
				"revision": revision, "replica_group_id": group},
			want: []want{after},
		})
	}
	return rows
}

func dpSessionRows(id, owner string) []row {
	return []row{{
		name: "session " + id, table: "sessions",
		values: values{"id": id, "name": "dp-" + id, "session_type": "inference", "priority": 10, "cluster_size": 1,
			"options": values{}, "resource_group_id": dpResourceID, "scaling_group_name": "dp-group", "domain_name": "dp-domain",
			"domain_id": dpDomainID, "group_id": dpProject, "user_uuid": owner, "use_host_network": false,
			"status": "TERMINATED", "terminated_at": dpDestroyedAt, "created_at": dpCreatedAt},
		want: []want{{table: "sessions", key: values{"id": id}, values: values{"state": "terminated"}}},
	}}
}

// dpTokenRows are access tokens: one that does not expire, one valid, one expired and one of another
// deployment. 0051 drops all of them.
func dpTokenRows() []row {
	var rows []row
	deployments := v1Deployments()
	for i, c := range []struct {
		deployment int
		expires    any
	}{{dpReady, nil}, {dpReady, ago(-24 * time.Hour)}, {dpReady, ago(time.Hour)}, {dpDeploying, nil}} {
		d := deployments[c.deployment-1]
		rows = append(rows, row{
			name: fmt.Sprintf("token %d", i+1), table: "endpoint_tokens", secrets: []string{"token"},
			values: values{"id": dpID(dpTokenKind, i+1), "token": fmt.Sprintf("made-up-token-%d", i+1), "endpoint": d.id(),
				"session_owner": d.owner, "domain": "dp-domain", "project": dpProject, "expires_at": c.expires},
			want: []want{{table: "deployment_access_tokens", key: values{"deployment_id": d.id()}, gone: "0051 drops the access tokens"}},
		})
	}
	return rows
}

// dpRuleRows are auto scaling rules of every metric source, with a minimum, a maximum or both.
func dpRuleRows() []row {
	const metricPreset = "33510000-0000-7000-8000-000000000401"
	const (
		cpu = "b50aa296-5077-475d-bedc-9a2933bd8678"
		mem = "4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be"
		gpu = "a970bd04-2d53-4ba0-8e9f-87ab163a4c94"
	)
	rows := []row{{
		name: "metric preset", table: "prometheus_query_presets",
		values: values{"id": metricPreset, "name": "dp-preset", "metric_name": "made_up", "query_template": "made_up{${{labels}}}"},
		want:   []want{{table: "metric_presets", key: values{"id": metricPreset}, values: values{"name": "dp-preset"}}},
	}}
	for _, r := range entityRows("metric preset", "prometheus_query_preset", metricPreset, publicID) {
		for i := range r.want {
			r.want[i].values, r.want[i].gone = nil, "0047 moves the node to metric_preset and 0086 deletes it"
		}
		rows = append(rows, r)
	}
	for i, c := range []struct {
		source, metric string
		preset         any
		min, max       any
		cooldown       int
		after          string
	}{
		{source: "kernel", metric: "cpu_util", min: "10", max: "90.5", cooldown: 0, after: cpu},
		{source: "kernel", metric: "mem", max: "1e2", cooldown: 300, after: mem},
		{source: "kernel", metric: "cuda_util", min: "0", cooldown: 300, after: gpu},
		{source: "kernel", metric: "net_rx", min: "1", cooldown: 300},
		{source: "inference_framework", metric: "queue", max: "1", cooldown: 300},
		{source: "prometheus", metric: "made_up", preset: metricPreset, min: "-1", max: ".5", cooldown: 300, after: metricPreset},
		{source: "prometheus", metric: "made_up", min: "1", cooldown: 300},
	} {
		id := dpID(dpRuleKind, i+1)
		deployment := v1Deployments()[dpReady-1].id()
		after := want{table: "deployment_auto_scaling_rules", key: values{"id": id}, values: values{
			"deployment_id": deployment, "metric_preset_id": c.after, "min_threshold": dpNumber(c.min), "max_threshold": dpNumber(c.max),
			"step_size": 1, "cooldown_seconds": max(c.cooldown, 1), "min_replicas": nil, "max_replicas": 5,
		}}
		if c.after == "" {
			after = want{table: "deployment_auto_scaling_rules", key: after.key, gone: "0051 does not move a rule with no preset"}
		}
		rows = append(rows, row{
			name: fmt.Sprintf("rule %d %s", i+1, c.source), table: "endpoint_auto_scaling_rules",
			values: values{"id": id, "endpoint": deployment, "metric_source": c.source, "metric_name": c.metric,
				"prometheus_query_preset_id": c.preset, "min_threshold": c.min, "max_threshold": c.max, "step_size": 1,
				"cooldown_seconds": c.cooldown, "max_replicas": 5},
			want: []want{after},
		})
	}
	return rows
}

// dpNumber is the number a threshold of v1 is.
func dpNumber(v any) any {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	return map[string]float64{"10": 10, "90.5": 90.5, "1e2": 100, "0": 0, "-1": -1, ".5": 0.5, "1": 1}[s]
}

func dpPolicyRows() []row {
	var rows []row
	for i, c := range []struct {
		deployment int
		strategy   string
		spec       values
	}{
		{dpReady, "ROLLING", values{"max_surge": 1, "max_unavailable": 0}},
		{dpDeploying, "BLUE_GREEN", values{"auto_promote": true, "promote_delay_seconds": 0}},
	} {
		d := v1Deployments()[c.deployment-1]
		rows = append(rows, row{
			name: fmt.Sprintf("policy %d", i+1), table: "deployment_policies",
			values: values{"id": dpID(dpPolicyKind, i+1), "endpoint": d.id(), "strategy": c.strategy, "strategy_spec": c.spec},
			want:   []want{{table: "deployments", key: values{"id": d.id()}, values: values{"strategy_settings": c.spec}}},
		})
	}
	return rows
}

// dpOwnerRows are the domain, the users, the project and the resource group of the deployments.
func dpOwnerRows() []row {
	domain := domainRow("dp-domain", values{"id": dpDomainID}, values{"id": dpDomainID, "state": "ready"})
	rows := append([]row{domain}, entityRows("dp-domain", "domain", dpDomainID, globalID)...)
	for _, u := range []struct{ id, name, status string }{{dpOwner, "dp-owner", "active"}, {dpGoneOwner, "dp-deleted", "deleted"}} {
		rows = append(rows, row{
			name: u.name, table: "users",
			values: values{"uuid": u.id, "username": u.name, "email": u.name + "@example.com", "status": u.status, "role": "user",
				"domain_name": "dp-domain", "domain_id": dpDomainID, "resource_policy": "default", "sudo_session_enabled": false},
			want: []want{{table: "users", key: values{"id": u.id}, values: values{"username": u.name}}},
		})
		rows = append(rows, entityRows(u.name, "user", u.id, dpDomainID, globalID)...)
	}
	rows = append(rows, row{
		name: "project dp", table: "groups",
		values: values{"id": dpProject, "name": "dp-project", "domain_name": "dp-domain", "type": "general", "is_active": true,
			"total_resource_slots": values{}, "allowed_vfolder_hosts": values{}, "dotfiles": []byte{0x90}, "resource_policy": "default"},
		want: []want{{table: "projects", key: values{"id": dpProject}, values: values{"name": "dp-project"}}},
	})
	rows = append(rows, entityRows("dp-project", "project", dpProject, dpDomainID, globalID)...)
	rows = append(rows, row{
		name: "resource group", table: "scaling_groups",
		values: values{"id": dpResourceID, "name": "dp-group", "driver": "static", "driver_opts": values{}, "scheduler": "fifo",
			"use_host_network": false, "scheduler_opts": values{}, "default_deployment_options": values{}, "default_session_options": values{}},
		want: []want{{table: "resource_groups", key: values{"id": dpResourceID}, values: values{"name": "dp-group"}}},
	})
	return append(rows, []row{
		{
			name: "runtime variant", table: "runtime_variants",
			values: values{"id": dpVariant, "name": "dp-variant", "default_model_definition": values{}},
			want:   []want{{table: "runtime_variants", key: values{"id": dpVariant}, values: values{"name": "dp-variant"}}},
		},
		{
			name: "variant preset", table: "runtime_variant_presets",
			values: values{"id": dpPreset, "runtime_variant": dpVariant, "name": "dp-variant-preset", "rank": 1,
				"preset_target": "env", "value_type": "str", "key": "MADE_UP"},
			want: []want{{table: "runtime_variant_presets", key: values{"id": dpPreset}, values: values{"runtime_variant_id": dpVariant}}},
		},
	}...)
}

func deploymentArea() area {
	rows := dpOwnerRows()
	for _, d := range v1Deployments() {
		r := d.rows()
		r[0].late = d.late()
		rows = append(rows, r...)
	}
	rows = append(rows, dpRouteRows()...)
	rows = append(rows, dpTokenRows()...)
	rows = append(rows, dpRuleRows()...)
	return area{name: "deployments", rows: append(rows, dpPolicyRows()...)}
}
