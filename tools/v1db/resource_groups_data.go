package main

import (
	"fmt"
	"strings"
	"time"
)

// The resource groups, agents and resource presets of v1 and the users, project and folder the
// sessions use. The values are from 26.10.3: src/ai/backend/manager/models/resource_group/row.py
// (scaling_groups), data/resource_group/types.py (SchedulerType), common/types.py
// (AgentSelectionStrategy), models/agent/row.py and models/resource_preset/row.py. v1 creates a
// resource group in the global scope (resource_group/creators.py), an agent in its group
// (alembic e8b1d4a7c2f9) and a preset in the global scope and its group or the public one
// (resource_preset/creators.py). 0016, 0036, 0037 and 0038 change them.

const (
	seedDomainID  = "33500000-0000-7000-8001-000000000001"
	seedProjectID = "33500000-0000-7000-8002-000000000001"
	seedAdminID   = "33500000-0000-7000-8003-000000000001"
	seedUserID    = "33500000-0000-7000-8003-000000000002"
	seedGoneID    = "33500000-0000-7000-8003-000000000003"
	seedFolderID  = "33500000-0000-7000-8004-000000000001"
	seedKey       = "AKIA3350000000000001"

	seedDomain  = "s-domain"
	seedProject = "s-project"
)

func groupTestID(n int) string  { return fmt.Sprintf("33500000-0000-7000-8010-%012x", n) }
func agentTestID(n int) string  { return fmt.Sprintf("33500000-0000-7000-8011-%012x", n) }
func presetTestID(n int) string { return fmt.Sprintf("33500000-0000-7000-8012-%012x", n) }

// plainRow is a row of one want.
func plainRow(name, table string, v values, w want) row {
	return row{name: name, table: table, values: v, want: []want{w}}
}

func sessionOwnerArea() area {
	rows := []row{domainRow(seedDomain, values{"id": seedDomainID}, values{"state": "ready"})}
	rows = append(rows, entityRows(seedDomain, "domain", seedDomainID, globalID)...)
	rows = append(rows, plainRow(seedProject, "groups", values{
		"id": seedProjectID, "name": seedProject, "type": "general", "status": "active", "is_active": true,
		"domain_name": seedDomain, "resource_policy": "default", "total_resource_slots": values{},
		"allowed_vfolder_hosts": values{}, "dotfiles": []byte{0x90},
	}, want{table: "projects", key: values{"id": seedProjectID}, values: values{"domain_id": seedDomainID, "state": "ready"}}))
	rows = append(rows, entityRows(seedProject, "project", seedProjectID, seedDomainID, globalID)...)
	for _, u := range []struct{ id, name, role, status, password string }{
		{seedAdminID, "s-superadmin", "superadmin", "active", pbkdf2Hash},
		{seedUserID, "s-user", "user", "active", ""},
		{seedGoneID, "s-gone", "user", "deleted", ""},
	} {
		v := values{
			"uuid": u.id, "username": u.name, "email": u.name + "@example.com", "role": u.role, "status": u.status,
			"domain_id": seedDomainID, "domain_name": seedDomain, "resource_policy": "default", "sudo_session_enabled": false,
		}
		if u.password != "" {
			v["password"] = u.password
		}
		r := plainRow(u.name, "users", v, want{table: "users", key: values{"id": u.id}, values: values{"username": u.name, "role": u.role}})
		r.secrets = []string{"password"}
		rows = append(rows, r)
		rows = append(rows, entityRows(u.name, "user", u.id, seedDomainID, globalID)...)
	}
	keypair := plainRow(seedKey, "keypairs", values{
		"access_key": seedKey, "secret_key": "made-up-secret-3350", "user": seedUserID, "is_active": true,
		"is_admin": false, "is_default": true, "resource_policy": "default",
	}, want{table: "keypairs", key: values{"access_key": seedKey}, values: values{"user": seedUserID}})
	keypair.secrets = []string{"secret_key"}
	rows = append(rows, keypair)
	rows = append(rows, plainRow("s-folder", "vfolders", values{
		"id": seedFolderID, "host": "local:volume1", "domain_name": seedDomain, "name": "s-folder",
		"quota_scope_id": "project:" + seedProjectID, "usage_mode": "general", "default_mount_permission": "rw",
		"ownership_type": "group", "group": seedProjectID, "cloneable": false, "status": "ready",
	}, want{table: "vfolders", key: values{"id": seedFolderID}, values: values{"name": "s-folder"}}))
	rows = append(rows, entityRows("s-folder", "vfolder", seedFolderID, seedProjectID)...)
	return area{name: "sessions_owners", rows: rows}
}

// testGroup is a resource group of the data. after is what its row and its scheduling profile
// become.
type testGroup struct {
	n               int
	name, scheduler string
	active          any
	opts            values
	types           []string
	selector        string
}

func testGroups() []testGroup {
	return []testGroup{
		{n: 1, name: "s-fifo", scheduler: "fifo", active: true, types: []string{"interactive", "batch", "inference", "system"}, selector: "dispersed",
			opts: values{"allowed_session_types": []any{"interactive", "batch", "inference", "system"}}},
		{n: 2, name: "s-lifo", scheduler: "lifo", active: true, types: []string{"batch"}, selector: "concentrated",
			opts: values{"allowed_session_types": []any{"batch"}, "agent_selection_strategy": "concentrated"}},
		{n: 3, name: "s-drf", scheduler: "drf", active: false, types: []string{}, selector: "roundrobin",
			opts: values{"allowed_session_types": []any{}, "agent_selection_strategy": "roundrobin"}},
		// A group with no agent, whose options hold nothing, as an earlier version wrote them.
		{n: 4, name: "s-fair", scheduler: "fair-share", active: nil, types: []string{"interactive", "batch", "inference"}, selector: "dispersed", opts: values{}},
		{n: 5, name: strings.Repeat("g", 64), scheduler: "fifo", active: true, types: []string{"interactive", "batch", "inference"}, selector: "legacy",
			opts: values{"agent_selection_strategy": "legacy"}},
	}
}

func resourceGroupArea() area {
	rows := defaultImageRows()
	for _, g := range testGroups() {
		r := plainRow(g.name, "scaling_groups", values{
			"id": groupTestID(g.n), "name": g.name, "description": "그룹", "is_active": g.active, "driver": "static",
			"driver_opts": values{}, "scheduler": g.scheduler, "use_host_network": false, "scheduler_opts": g.opts,
			"default_deployment_options": values{}, "default_session_options": values{},
		}, want{table: "resource_groups", key: values{"id": groupTestID(g.n)}, values: values{
			"name": g.name, "description": "그룹", "is_active": g.active == true, "allowed_session_types": g.types,
		}})
		r.want = append(r.want, want{table: "scheduling_profiles", key: values{"name": g.name}, values: values{
			"scheduler": g.scheduler, "agent_selector": g.selector,
		}})
		if g.n == 2 {
			o := settingsOptions()
			r.values["scheduler_opts"], r.values["default_session_options"] = o.scheduler, o.session
			r.values["default_deployment_options"], r.values["fair_share_spec"] = o.deployment, o.fairShare
			r.want = append(r.want, settingsWants()...)
		}
		rows = append(rows, r)
		rows = append(rows, entityRows(g.name, "resource_group", groupTestID(g.n), globalID)...)
	}
	group := groupTestID(1)
	rows = append(rows,
		plainRow("s-group of the domain", "sgroups_for_domains", values{"resource_group_id": group, "domain_id": seedDomainID}, want{table: "domain_resource_group_relations", key: values{"resource_group_id": group, "domain_id": seedDomainID}}),
		plainRow("s-group of the project", "sgroups_for_groups", values{"resource_group_id": group, "group": seedProjectID}, want{table: "project_resource_group_relations", key: values{"resource_group_id": group, "project_id": seedProjectID}}),
		plainRow("s-group of the keypair", "sgroups_for_keypairs", values{"resource_group_id": group, "access_key": seedKey}, want{table: "user_resource_group_relations", key: values{"resource_group_id": group, "user_id": seedUserID}}),
	)
	for i, scope := range []string{seedDomainID, seedProjectID, seedUserID} {
		rows = append(rows, relationGraphRows(i, scope)...)
	}
	for i, status := range []string{"ALIVE", "LOST", "RESTARTING", "TERMINATED"} {
		id, name := agentTestID(i+1), "s-agent-"+strings.ToLower(status)
		v := values{
			"uuid": id, "id": name, "status": status, "region": "local", "scaling_group": "s-fifo", "resource_group_id": group,
			"schedulable": status == "ALIVE", "addr": "tcp://10.0.0.1:6001", "version": "26.10.3", "architecture": "x86_64",
			"compute_plugins": values{}, "first_contact": ago(100 * time.Hour), "status_changed": ago(10 * time.Hour),
		}
		observed := ago(10 * time.Hour)
		if status == "LOST" {
			v["lost_at"], observed = ago(9*time.Hour), ago(9*time.Hour)
		}
		r := plainRow(name, "agents", v, want{table: "agents", key: values{"id": id}, values: values{
			"name": name, "resource_group_id": group, "schedulable": status == "ALIVE", "first_contact_at": ago(100 * time.Hour),
			"addr": "tcp://10.0.0.1:6001", "region": "local", "version": "26.10.3", "architecture": "x86_64",
		}})
		r.want = append(r.want, want{table: "runtime_objects", key: values{"target_type": "agent", "target_id": id}, values: values{
			"external_id": name, "observed_state": strings.ToLower(status), "observed_at": observed,
		}})
		rows = append(rows, r)
		rows = append(rows, entityRows(name, "agent", id, group)...)
	}
	rows = append(rows, plainRow("s-agent cpu", "agent_resources", values{
		"agent_id": "s-agent-alive", "agent_uuid": agentTestID(1), "slot_name": "cpu", "capacity": 64,
	}, want{table: "agent_resources", key: values{
		"agent_id": agentTestID(1), "resource_slot_type_id": slotType("cpu"),
	}, values: values{"capacity": 64, "used": 0, "reserved": 0}}))

	preset := func(n int, name string, groupName any, groupID, scope string, shmem any) {
		id := presetTestID(n)
		var rg any
		if groupID != "" {
			rg = groupID
		}
		r := plainRow(name, "resource_presets", values{
			"id": id, "name": name, "resource_slots": values{"cpu": "2", "mem": "1073741824"}, "shared_memory": shmem,
			"scaling_group_name": groupName,
		}, want{table: "resource_presets", key: values{"id": id}, values: values{"name": name, "resource_group_id": rg, "shared_memory": shmem}})
		for slot, quantity := range map[string]int{"cpu": 2, "mem": 1 << 30} {
			r.want = append(r.want, want{table: "resource_preset_slots", key: values{
				"resource_preset_id": id, "resource_slot_type_id": slotType(slot),
			}, values: values{"quantity": quantity}})
		}
		rows = append(rows, r)
		rows = append(rows, entityRows(name, "resource_preset", id, globalID, scope)...)
	}
	preset(1, "s-preset", nil, "", publicID, nil)
	preset(2, "s-preset-group", "s-fifo", group, group, 1<<26)
	// The group of this preset was deleted: the column of v1 has no foreign key.
	const goneID = "33500000-0000-7000-8012-000000000003"
	gone := func(r row) row {
		for i := range r.want {
			r.want[i].values, r.want[i].gone = nil, "0038 deletes the preset of a group that does not exist"
		}
		return r
	}
	rows = append(rows, gone(plainRow("s-preset-gone", "resource_presets", values{
		"id": goneID, "name": "s-preset-gone", "resource_slots": values{"cpu": "1"}, "scaling_group_name": "s-deleted",
	}, want{table: "resource_presets", key: values{"id": goneID}})))
	for _, r := range entityRows("s-preset-gone", "resource_preset", goneID, globalID) {
		rows = append(rows, gone(r))
	}
	return area{name: "resource_groups", rows: rows}
}

func slotType(name string) ref {
	return ref{table: "resource_slot_types", column: "id", key: values{"slot_name": name}}
}
