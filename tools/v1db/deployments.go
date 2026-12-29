package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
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
// A runtime variant, a variant preset and a revision preset are here as the revisions refer to
// them; their cases are not. 0047 moves the metric presets, 0048 the variant presets, 0051 the deployments, 0052 the
// replica sessions, 0084 the model deployment tables and 0111 moves every deployment that has a
// revision with a runtime variant to a model deployment.
//
// alembic 3a8f1c2d4e5b inserted a deployment_auto_scaling_policies row for each deployment that had
// an auto scaling rule then, so a database upgraded from an earlier version has such rows. 0051
// drops them; the rules they were made of stay in endpoint_auto_scaling_rules.
//
// The data has no designated agent (it needs an agent) and no deployment history.

const (
	dpDomainID    = "33510000-0000-7000-8000-000000000001"
	dpResourceID  = "33510000-0000-7000-8000-000000000002"
	dpOwner       = "33510000-0000-7000-8000-000000000101"
	dpGoneOwner   = "33510000-0000-7000-8000-000000000102"
	dpPurgedOwner = "33510000-0000-7000-8000-0000000001ff"
	dpProject     = "33510000-0000-7000-8000-000000000201"
	dpVariant     = "33510000-0000-7000-8000-000000000301"
	dpRevPreset   = "33510000-0000-7000-8000-000000000302"
	dpPreset      = "33510000-0000-7000-8000-000000000303"
)

// The kinds of the ids dpID makes.
const (
	dpDeploymentKind = iota + 1
	dpRevisionKind
	dpGroupKind
	dpSessionGroupKind
	dpRouteKind
	dpTokenKind
	dpRuleKind
	dpSlotKind
	dpPolicyKind
	dpScalingKind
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
	state string
	owner string
	// creator is who created the deployment, the owner when empty.
	creator string
	// strategy is rolling when empty.
	strategy     string
	replicas     int
	desired      any
	historyLimit int
	// revisions is how many revisions the deployment has; the current one is the last.
	revisions int
	// group is the lifecycle of its primary replica group.
	group   string
	options values
}

func (d v1Deployment) id() string { return dpID(dpDeploymentKind, d.n) }

// The deployments other rows point at.
const (
	dpCreated              = 2
	dpReady                = 4
	dpBlueGreenDeploying   = 5
	dpRollingBack          = 6
	dpDestroyed            = 8
	dpPurged               = 12
	dpRollingDeploying     = 13
	dpBlueGreenRollingBack = 14
	dpInitialDeploying     = 15
)

const (
	dpRolling   = "rolling"
	dpBlueGreen = "blue_green"
)

func v1Deployments() []v1Deployment {
	strict := values{"agent_selection_policy": "strict", "handler_options": values{"default": values{"timeout": 60}}}
	list := []v1Deployment{
		{name: "pending", stage: "pending", state: "pending", group: "stable", replicas: 1},
		{name: "created", stage: "created", state: "ready", revisions: 1, group: "stable"},
		{name: "scaling", stage: "scaling", state: "ready", revisions: 1, group: "stable", replicas: 2, desired: 3},
		{name: "ready", stage: "ready", state: "ready", revisions: 3, group: "stable", replicas: 1, options: strict},
		{name: "deploying", stage: "deploying", sub: "deploying_provisioning", state: "deploying", strategy: dpBlueGreen,
			revisions: 2, group: "stable", replicas: 1},
		{name: "rolling-back", stage: "deploying", sub: "deploying_rolling_back", state: "rolling_back", revisions: 2,
			group: "rolling", replicas: 1},
		{name: "destroying", stage: "destroying", state: "terminating", revisions: 1, group: "draining"},
		{name: "destroyed", stage: "destroyed", state: "terminated", revisions: 1, group: "drained", replicas: -1, desired: -1},
		{name: strings.Repeat("d", 512), stage: "ready", state: "ready", revisions: 1, group: "stable", historyLimit: -1},
		{name: "배포 🚀", stage: "pending", state: "ready", revisions: 1, group: "stable"},
		{name: "of-a-deleted-owner", stage: "ready", state: "ready", owner: dpGoneOwner, revisions: 1, group: "stable"},
		{name: "destroyed-of-a-purged-owner", stage: "destroyed", owner: dpPurgedOwner, revisions: 1, replicas: -1},
		{name: "rolling-deploying", stage: "deploying", sub: "deploying_provisioning", state: "deploying", revisions: 2,
			group: "rolling", replicas: 1},
		{name: "rolling-back-blue-green", stage: "deploying", sub: "deploying_rolling_back", state: "rolling_back",
			strategy: dpBlueGreen, revisions: 2, group: "stable", replicas: 1},
		{name: "initial-deploying", stage: "deploying", sub: "deploying_provisioning", state: "deploying", revisions: 1,
			group: "rolling", replicas: 1},
		{name: "created-by-another", stage: "ready", state: "ready", creator: dpGoneOwner, revisions: 1, group: "stable"},
		{name: "created-by-a-purged-user", stage: "ready", state: "ready", creator: dpPurgedOwner, revisions: 1, group: "stable"},
	}
	for i := range list {
		d := &list[i]
		d.n = i + 1
		if d.owner == "" {
			d.owner = dpOwner
		}
		if d.creator == "" {
			d.creator = d.owner
		}
		if d.strategy == "" {
			d.strategy = dpRolling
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

// scopes are the nodes that own what d has: a purged user has none.
func (d v1Deployment) scopes() []string {
	if d.owner == dpPurgedOwner {
		return []string{dpProject}
	}
	return []string{dpProject, d.owner}
}

// deploying says that v1 was rolling a revision out, or rolling one back.
func (d v1Deployment) deploying() bool { return d.stage == "deploying" }

// blueGreen says that the revision rolls out into a second replica group.
func (d v1Deployment) blueGreen() bool { return d.deploying() && d.strategy == dpBlueGreen }

func (d v1Deployment) targetGroupID() string { return dpID(dpGroupKind, d.n+100) }

// serving is the revision the primary group serves, empty when it serves none.
func (d v1Deployment) serving() string {
	switch {
	case d.revisions == 0:
		return ""
	case !d.deploying():
		return d.revisionID(d.revisions)
	case d.revisions > 1:
		return d.revisionID(d.revisions - 1)
	}
	return ""
}

// rollout is the revision that rolls out, empty when none does.
func (d v1Deployment) rollout() string {
	if !d.deploying() {
		return ""
	}
	return d.revisionID(d.revisions)
}

// policy is the strategy_spec of v1 and the settings it means in v2. A rolling amount of v1 names
// both count and percent, one of them null; v2 takes one key.
func (d v1Deployment) policy() (spec, settings values) {
	amount := func(key string, v any) (values, values) {
		other := "percent"
		if key == "percent" {
			other = "count"
		}
		return values{key: v, other: nil}, values{key: v}
	}
	switch {
	case d.strategy == dpBlueGreen:
		spec = values{"auto_promote": true, "promote_delay_seconds": 0}
		return spec, spec
	case d.n == dpReady || d.n == dpInitialDeploying:
		surge, surgeAfter := amount("count", 1)
		unavailable, unavailableAfter := amount("count", 0)
		return values{"max_surge": surge, "max_unavailable": unavailable}, values{"max_surge": surgeAfter, "max_unavailable": unavailableAfter}
	case d.n == dpRollingDeploying || d.n == dpRollingBack:
		surge, surgeAfter := amount("percent", 0.5)
		unavailable, unavailableAfter := amount("count", 0)
		return values{"max_surge": surge, "max_unavailable": unavailable}, values{"max_surge": surgeAfter, "max_unavailable": unavailableAfter}
	}
	// The policy alembic 930e9f2dd502 gave to the deployments that had none.
	spec = values{"max_surge": values{"percent": 0.5}, "max_unavailable": values{"percent": 0.0}}
	return spec, spec
}

func (d v1Deployment) rows() []row {
	id := d.id()
	var tag, sub, destroyed, public any
	if d.sub != "" {
		sub = d.sub
	}
	if d.stage == "destroyed" {
		destroyed = dpDestroyedAt
	}
	if d.n == dpReady {
		tag, public = "made-up-tag", true
	}
	v := values{
		"id": id, "name": d.name, "created_user": d.creator, "session_owner": d.owner, "replicas": d.replicas,
		"desired_replicas": d.desired, "domain": "dp-domain", "project": dpProject, "resource_group": "dp-group",
		"lifecycle_stage": d.stage, "sub_step": sub, "tag": tag, "open_to_public": public, "created_at": dpCreatedAt,
		"destroyed_at": destroyed, "revision_history_limit": d.historyLimit, "options": d.options,
	}
	r := row{name: fmt.Sprintf("deployment %d", d.n), table: "endpoints", values: v}
	rows := []row{r}
	rows = append(rows, entityRows(r.name, "deployment", id, d.scopes()...)...)
	for i := 1; i <= d.revisions; i++ {
		rows = append(rows, d.revisionRows(i)...)
	}
	rows = append(rows, d.groupRows()...)
	rows = append(rows, d.policyRow())
	key := values{"id": id}
	if d.state == "" {
		rows[0].want = []want{{table: "deployments", key: key}}
		return deletedByTheUpgrade(rows)
	}
	history, timeout, policy := d.historyLimit, 7200, "preferred"
	if history <= 0 {
		history = math.MaxInt32
	}
	if d.n == dpReady {
		timeout, policy = 60, "strict"
	}
	// The users of v1 that were purged are no creators.
	var creator any = d.creator
	if d.creator == dpPurgedOwner {
		creator = nil
	}
	desiredState := "ready"
	if d.stage == "destroying" || d.stage == "destroyed" {
		desiredState = "terminated"
	}
	var primary, targetGroup, target, managed, terminatedAt any
	tags := []any{}
	if tag != nil {
		tags = []any{tag}
	}
	if !d.terminated() {
		primary = dpID(dpGroupKind, d.n)
	}
	if d.blueGreen() {
		targetGroup = d.targetGroupID()
	}
	if d.deploying() {
		target = d.rollout()
	}
	if d.revisions > 0 {
		managed = "model_deployment"
	}
	if d.terminated() {
		terminatedAt = dpDestroyedAt
	}
	_, settings := d.policy()
	var open any = false
	if public != nil {
		open = public
	}
	rows[0].want = []want{{table: "deployments", key: key, values: values{
		"name": d.name, "project_id": dpProject, "domain_id": dpDomainID, "resource_group_id": dpResourceID,
		"owner_id": d.owner, "creator_id": creator, "replica_count": max(d.replicas, 0),
		"desired_replica_count": nonNegative(d.desired), "revision_history_limit": history, "state": d.state,
		"desired_state": desiredState, "strategy": d.strategy, "strategy_settings": settings,
		"deploying_timeout_seconds": timeout, "agent_selection_policy": policy, "tags": tags, "open_to_public": open,
		"created_at": dpCreatedAt, "terminated_at": terminatedAt, "primary_replica_group_id": primary,
		"target_replica_group_id": targetGroup, "target_revision_id": target, "managed_by": managed,
	}}}
	if d.revisions > 0 {
		rows[0].want = append(rows[0].want, want{table: "model_deployments", key: key})
		rows[0].want = append(rows[0].want, want{
			table: "virtual_entities", key: values{"entity_type": "model_deployment", "entity_id": id},
			gone: "0114 leaves the deployment node as the only node of a model deployment",
		})
		node := ref{table: "virtual_entities", column: "id", key: values{"entity_type": "deployment", "entity_id": id}}
		for _, owner := range []string{nodeID(dpProject), nodeID(d.owner)} {
			rows[0].want = append(rows[0].want,
				want{table: "entity_memberships", key: values{"virtual_entity_id": owner, "member_entity_id": node}, values: values{"capped": false}},
				want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": owner}},
			)
		}
	}
	return rows
}

// deletedByTheUpgrade turns the expectations of the rows of a deployment 0051 deletes into their
// absence. The session group of a replica group is no child of the deployment and stays.
func deletedByTheUpgrade(rows []row) []row {
	for i := range rows {
		if strings.HasPrefix(rows[i].name, "session group ") {
			continue
		}
		// The rows 0111 makes of a model revision have no key without it.
		rows[i].want = slices.DeleteFunc(rows[i].want, func(w want) bool { return strings.HasPrefix(w.table, "model_revision_") })
		for j := range rows[i].want {
			rows[i].want[j].values = nil
			rows[i].want[j].gone = "0051 deletes a destroyed deployment whose owner is not a user, with what it has"
		}
	}
	return rows
}

func (d v1Deployment) policyRow() row {
	spec, settings := d.policy()
	strategy := strings.ToUpper(d.strategy)
	return row{
		name: fmt.Sprintf("policy of deployment %d", d.n), table: "deployment_policies",
		values: values{"id": dpID(dpPolicyKind, d.n), "endpoint": d.id(), "strategy": strategy, "strategy_spec": spec},
		want:   []want{{table: "deployments", key: values{"id": d.id()}, values: values{"strategy_settings": settings}}},
	}
}

func nonNegative(v any) any {
	if n, ok := v.(int); ok {
		return max(n, 0)
	}
	return v
}

// late points the deployment at its replica groups, which refer to it. v1 sets the target group
// when a rollout begins: the primary one of a rolling deployment, a new one otherwise.
func (d v1Deployment) late() values {
	if d.group == "" {
		return nil
	}
	v := values{"primary_replica_group_id": dpID(dpGroupKind, d.n)}
	if d.deploying() {
		v["deploying_revision_id"] = d.rollout()
		v["target_replica_group_id"] = dpID(dpGroupKind, d.n)
		if d.blueGreen() {
			v["target_replica_group_id"] = d.targetGroupID()
		}
	}
	return v
}

// v1Group is one replica group of v1.
type v1Group struct {
	id, sessions    string
	current, target string
	lifecycle       string
	weight          int
	desiredCurrent  int
	desiredTarget   int
}

// groups are the replica groups of d. A deployment of a purged user has none: the session group of
// a replica group refers to its owner and keeps that user from being purged, as a route does.
func (d v1Deployment) groups() []v1Group {
	if d.group == "" {
		return nil
	}
	primary := v1Group{
		id: dpID(dpGroupKind, d.n), sessions: dpID(dpSessionGroupKind, d.n), current: d.serving(),
		lifecycle: d.group, weight: 100, desiredCurrent: max(d.replicas, 0),
	}
	if d.serving() == "" {
		primary.desiredCurrent = 0
	}
	if !d.blueGreen() {
		primary.target = d.rollout()
		if d.deploying() && d.serving() == "" {
			primary.desiredTarget = d.replicas
		}
		return []v1Group{primary}
	}
	return []v1Group{primary, {
		id: d.targetGroupID(), sessions: dpID(dpSessionGroupKind, d.n+100), target: d.rollout(),
		lifecycle: "rolling", desiredTarget: d.replicas,
	}}
}

func (d v1Deployment) groupRows() []row {
	var rows []row
	for _, g := range d.groups() {
		state := map[string]string{"stable": "ready", "rolling": "deploying", "draining": "terminating", "drained": "terminated"}[g.lifecycle]
		rows = append(rows,
			row{
				name: "session group " + g.sessions, table: "session_groups",
				values: values{"id": g.sessions, "domain_id": dpDomainID, "project_id": dpProject, "owner_user_id": d.owner,
					"placement_direction": "spread", "placement_enforcement": "preferred", "created_at": dpCreatedAt},
				want: []want{{table: "session_groups", key: values{"id": g.sessions}, values: values{"project_id": dpProject, "owner_user_id": d.owner}}},
			},
			row{
				name: "replica group " + g.id, table: "replica_groups",
				values: values{"id": g.id, "deployment_id": d.id(), "current_revision_id": orNil(g.current), "target_revision_id": orNil(g.target),
					"desired_current_replica_count": g.desiredCurrent, "desired_target_replica_count": g.desiredTarget,
					"traffic_weight": g.weight, "session_group_id": g.sessions, "lifecycle": g.lifecycle, "rollout": values{}},
				want: []want{{table: "replica_groups", key: values{"id": g.id}, values: values{
					"deployment_id": d.id(), "current_revision_id": orNil(g.current), "target_revision_id": orNil(g.target), "state": state,
					"session_group_id": g.sessions, "traffic_weight": g.weight,
				}}},
			})
		rows = append(rows, entityRows("session group "+g.sessions, "session_group", g.sessions, d.scopes()...)...)
	}
	return rows
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// The environment and the model definitions of the revisions, in turn: empty, Unicode, long and
// with spaces.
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
		return values{"SPACE": " made up "}, values{"models": []any{values{"name": "made-up", "model_path": "/models"}}}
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
	// The replicas of a deployment that rolls out are made again after the upgrade, within the
	// resource policy of the owner (one kernel) and with names a session takes.
	size := i
	if d.deploying() {
		size, clusterMode, clusterAfter, subpath = 1, "SINGLE_NODE", "single-node", nil
		environ = values{"MADE_UP": "value"}
		// The worker makes a replica of a revision once it has the ports of the definition.
		definition = values{"models": []any{values{
			"name": "made-up", "model_path": "/models",
			"service": values{"start_command": []any{"serve"}, "port": 8000},
		}}}
	}
	// One revision that does not roll out has no definition, which 0111 reads as not resolved.
	if d.n == dpCreated && i == 1 {
		definition = nil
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
		"cluster_mode": clusterMode, "cluster_size": size, "environ": environ, "model_definition": definition,
		"runtime_variant_id": dpVariant, "extra_mounts": mounts, "preset_values": presets, "vfolder_subpath": subpath,
		"created_at": dpCreatedAt,
	}
	// One revision has a value in every column the others leave at its default.
	var opts any = values{}
	var path, startup, bootstrap, callback, revisionPreset any
	permission, grace := "ro", 30.0
	if d.n == dpReady && i == d.revisions {
		opts, path = values{"shmem": "64m"}, "model-definition.yaml"
		startup, bootstrap = "made-up start", "echo made-up"
		callback, revisionPreset = "http://made-up.example/callback", dpRevPreset
		permission, grace = "rw", 120.0
		v["resource_opts"], v["model_definition_path"], v["startup_command"] = opts, path, startup
		v["bootstrap_script"], v["callback_url"], v["revision_preset_id"] = bootstrap, callback, revisionPreset
		v["model_mount_perm"], v["termination_grace_period"] = permission, grace
	}
	r := row{name: "revision " + id, table: "deployment_revisions", values: v}
	r.want = []want{
		{table: "deployment_revisions", key: values{"id": id}, values: values{
			"deployment_id": d.id(), "revision_number": i, "image_id": image, "model_vfolder_id": after,
			"model_mount_subpath": subpath, "model_mount_permission": permission, "resource_group_id": group,
			"resource_opts": opts, "model_definition_path": path, "startup_command": startup, "bootstrap_script": bootstrap,
			"callback_url": callback, "revision_preset_id": revisionPreset,
			"cluster_mode": clusterAfter, "cluster_size": size, "environ": environ, "model_definition": definition,
			"runtime_variant_id": dpVariant, "termination_grace_period": grace,
		}},
		{table: "model_revisions", key: values{"deployment_revision_id": id}, values: values{
			"model_deployment_id": d.id(), "revision_number": i, "image_id": image, "model_vfolder_id": after,
			"cluster_mode": clusterAfter, "environ": environ, "model_definition_override": definition,
			"model_definition_resolved": definition != nil, "runtime_variant_id": dpVariant,
			"model_mount_permission": permission, "resource_opts": opts, "model_definition_path": path,
			"revision_preset_id": revisionPreset,
		}},
	}
	r.want = append(r.want, mountWants...)
	model := ref{table: "model_revisions", column: "id", key: values{"deployment_revision_id": id}}
	// 0111 copies the mounts and the preset values of the revision to its model revision.
	for _, w := range mountWants {
		copied := maps.Clone(w.values)
		table := "model_revision_mounts"
		if w.table == "deployment_revision_runtime_variant_preset_values" {
			table = "model_revision_preset_values"
		}
		r.want = append(r.want, want{table: table, key: values{"model_revision_id": model}, values: copied})
	}
	// 0112 adds the model folder to the mounts of the revision, with the destination main mounts it at.
	if after != nil {
		r.want = append(r.want, dpMountWant(id, values{
			"vfolder_id": after, "mount_destination": "/models", "mount_permission": permission, "subpath": subpath,
		}))
	}
	// One revision is of a preset whose image was purged: 0049 deletes the preset.
	if d.n == dpCreated {
		r.late = values{"revision_preset_id": pvRevisionID(pvPurgedImgNo)}
	}
	rows := []row{r}
	for j, v := range []struct {
		name     string
		quantity float64
	}{{"cpu", 0.5}, {"mem", 1 << 30}} {
		slotType := ref{table: "resource_slot_types", column: "id", key: values{"slot_name": v.name}}
		rows = append(rows, row{
			name: v.name + " slot of " + id, table: "deployment_revision_resource_slots",
			values: values{"id": dpID(dpSlotKind, n*10+j), "revision_id": id, "slot_name": v.name, "quantity": v.quantity},
			want: []want{
				{table: "deployment_revision_resource_slots",
					key: values{"deployment_revision_id": id, "resource_slot_type_id": slotType}, values: values{"quantity": v.quantity}},
				{table: "model_revision_resource_slots",
					key: values{"model_revision_id": model, "resource_slot_type_id": slotType}, values: values{"quantity": v.quantity}},
			},
		})
	}
	return rows
}

func dpMountWant(revision string, v values) want {
	key := values{"deployment_revision_id": revision, "mount_destination": v["mount_destination"]}
	return want{table: "deployment_revision_mounts", key: key, values: v}
}

// dpRouteRows are the routes of v1. They point at ended sessions of the sessions area: the operator
// ends the sessions of the replicas before the upgrade (0015 stops otherwise).
func dpRouteRows() []row {
	deployments := v1Deployments()
	var rows []row
	// Two routes of one deployment have two sessions.
	ended, used := []int{3, 9, 12}, map[int]int{}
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
		{deployment: dpBlueGreenDeploying, status: "terminated", traffic: "inactive", state: "terminated", trafficAfter: "inactive", session: true, lostRevision: true},
		{deployment: dpReady, status: "failed_to_start", traffic: "inactive", noGroup: true},
		{deployment: dpBlueGreenDeploying, status: "running", traffic: "active", state: "running", trafficAfter: "active", session: true},
		{deployment: dpRollingBack, status: "running", traffic: "active", state: "running", trafficAfter: "active", session: true},
		{deployment: dpRollingDeploying, status: "running", traffic: "active", state: "running", trafficAfter: "active", session: true},
		{deployment: dpBlueGreenRollingBack, status: "running", traffic: "active", state: "running", trafficAfter: "active", session: true},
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
			session = sessionTestID(ended[used[c.deployment]])
			used[c.deployment]++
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

// dpJWT is a compact JWS of claims signed with HMAC and the hash of alg.
type dpJWT struct {
	alg    string
	secret string
	claims values
}

func (j dpJWT) String() string {
	part := func(v values) string {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signed := part(values{"alg": j.alg, "typ": "JWT"}) + "." + part(j.claims)
	newHash := sha256.New
	if j.alg == "HS512" {
		newHash = sha512.New
	}
	mac := hmac.New(newHash, []byte(j.secret))
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// dpTokenRows are access tokens of main, signed with a made-up key. 0051 keeps the hash
// and expiry of the ones the App Proxy of main accepts, and none signed with an example jwt_secret.
func dpTokenRows() []row {
	// The same key every time: the rows are made once to load and once to check.
	const key = "made-up-jwt-key"
	valid := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	expired := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	token := func(alg, secret string, n int, exp any) string {
		claims := values{"id": dpID(dpTokenKind, 900), "jti": dpID(dpTokenKind, 900+n)}
		if t, ok := exp.(time.Time); ok {
			claims["exp"] = t.Unix()
		}
		return dpJWT{alg: alg, secret: secret, claims: claims}.String()
	}
	kept := token("HS256", key, 1, valid)
	var rows []row
	deployments := v1Deployments()
	for i, c := range []struct {
		deployment int
		token      string
		// expiry is the expiry 0051 stores, and gone why it stores nothing.
		expiry any
		gone   string
	}{
		{deployment: dpReady, token: kept, expiry: valid},
		{deployment: dpReady, token: kept, expiry: valid},
		{deployment: dpReady, token: token("HS256", key, 2, nil)},
		{deployment: dpReady, token: token("HS256", key, 3, expired), gone: "0051 leaves out an expired token"},
		{deployment: dpReady, token: token("HS256", "some_jwt_secret", 4, valid), gone: "0051 leaves out an example secret"},
		{deployment: dpReady, token: token("HS256", "JWT_SECRET", 5, valid), gone: "0051 leaves out an example secret"},
		{deployment: dpReady, token: token("HS512", key, 6, valid), gone: "0051 leaves out another algorithm"},
		{deployment: dpReady, token: "made-up-token", gone: "0051 leaves out a value that is not a JWT"},
		{deployment: dpReady, token: "e.e.e", gone: "0051 leaves out a value that is not a JWT"},
		{deployment: dpBlueGreenDeploying, token: token("HS256", key, 7, valid), expiry: valid},
		{deployment: dpPurged, token: token("HS256", key, 8, valid), gone: "0051 deletes the deployment"},
	} {
		d := deployments[c.deployment-1]
		hash := sha256.Sum256([]byte(c.token))
		kept := want{table: "v1_access_token_hashes", key: values{"deployment_id": d.id(), "token_hash": hash[:]}, gone: c.gone}
		if c.gone == "" {
			kept.values = values{"expires_at": c.expiry}
		}
		rows = append(rows, row{
			name: fmt.Sprintf("token %d", i+1), table: "endpoint_tokens", secrets: []string{"token"},
			values: values{"id": dpID(dpTokenKind, i+1), "token": c.token, "endpoint": d.id(),
				"session_owner": d.owner, "domain": "dp-domain", "project": dpProject},
			want: []want{kept},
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
	for _, r := range entityRows("metric preset", "prometheus_query_preset", metricPreset, globalID, publicID) {
		for i := range r.want {
			r.want[i].values, r.want[i].gone = nil, "0047 moves the node to metric_preset and 0086 deletes it"
		}
		rows = append(rows, r)
	}
	for i, c := range []struct {
		source, metric           string
		preset                   any
		min, max                 any
		cooldown                 int
		after                    string
		minReplicas, maxReplicas any
		deployment               int
	}{
		{source: "kernel", metric: "cpu_util", min: "10", max: "90.5", cooldown: 0, after: cpu, maxReplicas: 5},
		{source: "kernel", metric: "mem", max: "1e2", cooldown: 300, after: mem, maxReplicas: 5},
		{source: "kernel", metric: "cuda_util", min: "0", cooldown: 300, after: gpu, maxReplicas: 5},
		{source: "kernel", metric: "net_rx", min: "1", cooldown: 300, maxReplicas: 5},
		{source: "inference_framework", metric: "queue", max: "1", cooldown: 300, maxReplicas: 5},
		{source: "prometheus", metric: "made_up", preset: metricPreset, min: "-1", max: ".5", cooldown: 300, after: metricPreset, maxReplicas: 5},
		{source: "prometheus", metric: "made_up", min: "1", cooldown: 300, maxReplicas: 5},
		{source: "kernel", metric: "cpu_util", min: "0.5", max: "100", cooldown: 300, after: cpu, minReplicas: 2, maxReplicas: 5},
		{source: "kernel", metric: "mem", min: "0.5", cooldown: 300, after: mem, minReplicas: 1},
		{source: "kernel", metric: "cpu_util", min: "100", cooldown: 300, after: cpu, maxReplicas: 5, deployment: dpPurged},
	} {
		id := dpID(dpRuleKind, i+1)
		if c.deployment == 0 {
			c.deployment = dpReady
		}
		deployment := v1Deployments()[c.deployment-1].id()
		after := want{table: "deployment_auto_scaling_rules", key: values{"id": id}, values: values{
			"deployment_id": deployment, "metric_preset_id": c.after, "min_threshold": dpNumber(c.min), "max_threshold": dpNumber(c.max),
			"step_size": 1, "cooldown_seconds": max(c.cooldown, 1), "min_replicas": c.minReplicas, "max_replicas": c.maxReplicas,
		}}
		switch {
		case c.deployment == dpPurged:
			after = want{table: "deployment_auto_scaling_rules", key: after.key, gone: "0051 deletes the rules with their deployment"}
		case c.after == "":
			after = want{table: "deployment_auto_scaling_rules", key: after.key, gone: "0051 does not move a rule with no preset"}
		}
		rows = append(rows, row{
			name: fmt.Sprintf("rule %d %s", i+1, c.source), table: "endpoint_auto_scaling_rules",
			values: values{"id": id, "endpoint": deployment, "metric_source": c.source, "metric_name": c.metric,
				"prometheus_query_preset_id": c.preset, "min_threshold": c.min, "max_threshold": c.max, "step_size": 1,
				"cooldown_seconds": c.cooldown, "min_replicas": c.minReplicas, "max_replicas": c.maxReplicas},
			want: []want{after},
		})
	}
	return rows
}

// dpScalingRows are the rows alembic 3a8f1c2d4e5b made of the rules of the deployments that had
// some when the database was upgraded to it. 0051 drops them.
func dpScalingRows() []row {
	var rows []row
	deployments := v1Deployments()
	for i, n := range []int{dpReady, dpPurged} {
		rows = append(rows, row{
			name: fmt.Sprintf("auto scaling policy %d", i+1), table: "deployment_auto_scaling_policies",
			values: values{"id": dpID(dpScalingKind, i+1), "endpoint": deployments[n-1].id(), "min_replicas": 1, "max_replicas": 10,
				"metric_source": "kernel", "metric_name": "cpu_util"},
			want: []want{{table: "deployment_auto_scaling_rules", key: values{"id": dpID(dpScalingKind, i+1)}, gone: "0051 drops the policies"}},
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
	return map[string]float64{"10": 10, "90.5": 90.5, "1e2": 100, "0": 0, "-1": -1, ".5": 0.5, "1": 1, "0.5": 0.5, "100": 100}[s]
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
			"use_host_network": false, "scheduler_opts": values{}, "is_active": true, "default_deployment_options": values{}, "default_session_options": values{}},
		want: []want{{table: "resource_groups", key: values{"id": dpResourceID}, values: values{"name": "dp-group"}}},
	})
	rows = append(rows, entityRows("resource group", "resource_group", dpResourceID, globalID)...)
	rows = append(rows, entityRows("runtime variant", "runtime_variant", dpVariant, globalID, publicID)...)
	rows = append(rows, entityRows("variant preset", "runtime_variant_preset", dpPreset, globalID, publicID)...)
	rows = append(rows, dpUsableRows()...)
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
		{
			name: "revision preset", table: "deployment_revision_presets",
			values: values{"id": dpRevPreset, "runtime_variant": dpVariant, "name": "dp-revision-preset", "rank": 1, "image_id": imageID(1)},
			want:   []want{{table: "deployment_revision_presets", key: values{"id": dpRevPreset}, values: values{"name": "dp-revision-preset"}}},
		},
	}...)
}

// dpUsableRows let the owner make sessions in the resource group: its relations with the domain and
// the project, and the membership of the owner in the project.
func dpUsableRows() []row {
	const membership = "33510000-0000-7000-8000-000000000501"
	owner, member := nodeID(dpProject), nodeID(dpOwner)
	key := values{"virtual_entity_id": owner, "member_entity_id": member}
	return []row{
		{
			name: "resource group of the domain", table: "sgroups_for_domains",
			values: values{"resource_group_id": dpResourceID, "domain_id": dpDomainID},
			want:   []want{{table: "domain_resource_group_relations", key: values{"resource_group_id": dpResourceID, "domain_id": dpDomainID}}},
		},
		{
			name: "resource group of the project", table: "sgroups_for_groups",
			values: values{"resource_group_id": dpResourceID, "group": dpProject},
			want:   []want{{table: "project_resource_group_relations", key: values{"resource_group_id": dpResourceID, "project_id": dpProject}}},
		},
		{
			name: "dp membership", table: "association_groups_users",
			values: values{"user_id": dpOwner, "group_id": dpProject},
			want:   []want{{table: "entity_memberships", key: key, values: values{"capped": true}}},
		},
		{
			name: "dp membership edge", table: "entity_memberships",
			values: values{"id": membership, "virtual_entity_id": owner, "member_entity_id": member, "capped": true},
			want:   []want{{table: "entity_memberships", key: values{"id": membership}}},
		},
		{
			name: "dp membership cap", table: "entity_membership_caps",
			values: values{"membership_id": membership, "permission": 1, "all_fields": true},
			want:   []want{{table: "entity_membership_caps", key: values{"membership_id": membership, "permission": 1}}},
		},
	}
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
	return area{name: "deployments", rows: append(rows, dpScalingRows()...)}
}
