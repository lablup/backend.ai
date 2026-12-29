package main

import "strings"

// The projects of v1, its table groups. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/project/row.py (name up to 64 characters, description up to 512,
// the name unique in a domain), data/project/types.py (ProjectType, ProjectStatus). A membership
// is a row of association_groups_users and an own edge of the project in the permission graph.
// 0042 refers to the domain by id, turns status and is_active into state and drops the table of
// memberships.

type testProject struct {
	n                  int
	name, kind, status string
	active             any
	policy, domain     string
	set, after         values
}

func (p testProject) id() string { return testID(projectKind, p.n) }

func testProjects() []testProject {
	ready := values{"state": "ready", "desired_state": nil}
	deleted := values{"state": "deleted", "desired_state": nil}
	purging := values{"state": "purging", "desired_state": "purged"}
	long := strings.Repeat("\U0001F600", 512)
	return []testProject{
		{n: 1, name: "team", after: ready},
		{n: 2, name: "Team", after: ready},
		{n: 3, name: "team", domain: otherDomainID, after: ready},
		{n: 4, name: "models", kind: "model-store", after: ready},
		{n: 5, name: "personal", kind: "personal", after: ready},
		{n: 6, name: "inactive", active: false, after: deleted},
		// main lists a project as active only with is_active true.
		{n: 7, name: "active-unset", active: nil, after: deleted},
		{n: 8, name: "deleted", status: "deleted", active: false, after: deleted},
		{n: 9, name: "purging", status: "purging", after: purging},
		{n: 10, name: "purge-error", status: "purge-error", after: purging},
		{n: 11, name: strings.Repeat("프", 64), set: values{"description": long}, after: ready},
		{n: 12, name: "no-description", set: values{"description": nil}, after: ready},
		{n: 13, name: "bounded", policy: "bounded", set: values{"total_resource_slots": values{"cpu": "2"}}, after: ready},
		{n: 14, name: "unbounded-network", policy: "unbounded-network", after: ready},
	}
}

func projectArea() area {
	domains := map[string]string{defaultDomainID: "default", otherDomainID: "other-domain"}
	rows := []row{}
	for _, p := range testProjects() {
		if p.kind == "" {
			p.kind = "general"
		}
		if p.status == "" {
			p.status = "active"
		}
		if p.policy == "" {
			p.policy = "default"
		}
		if p.domain == "" {
			p.domain = defaultDomainID
		}
		// A nil active of an ordinary project is the default of v1, except in active-unset.
		if p.active == nil && p.name != "active-unset" {
			p.active = p.status == "active"
		}
		v := values{
			"id": p.id(), "name": p.name, "type": p.kind, "status": p.status, "is_active": p.active,
			"domain_name": domains[p.domain], "resource_policy": p.policy, "total_resource_slots": values{},
			"allowed_vfolder_hosts": values{}, "dotfiles": []byte{0x90},
		}
		after := values{"name": p.name, "type": p.kind, "domain_id": p.domain}
		if p.kind == "personal" {
			v["creator_id"] = testID(userKind, 3)
			after["creator_id"] = testID(userKind, 3)
		}
		for k, x := range p.set {
			v[k] = x
			if k == "description" {
				after[k] = x
			}
		}
		for k, x := range p.after {
			after[k] = x
		}
		policy := "project-default"
		if p.policy != "default" {
			policy = "project-" + p.policy
		}
		after["resource_policy_id"] = ref{table: "resource_policies", column: "id", key: values{"name": policy}}
		label := p.domain[len(p.domain)-1:] + " " + p.name
		rows = append(rows, row{
			name: label, table: "groups", values: v,
			want: []want{{table: "projects", key: values{"id": p.id()}, values: after}},
		})
		rows = append(rows, entityRows(label, "project", p.id(), p.domain, globalID)...)
	}
	// A member of a project is a user the project owns under the cap READ, and does not govern.
	membership := func(name string, n, project, user int) []row {
		owner, member := nodeID(testID(projectKind, project)), nodeID(testID(userKind, user))
		id := testID(membershipKind, n)
		key := values{"virtual_entity_id": owner, "member_entity_id": member}
		return []row{
			{
				name: name, table: "association_groups_users",
				values: values{"user_id": testID(userKind, user), "group_id": testID(projectKind, project)},
				want: []want{
					{table: "entity_memberships", key: key, values: values{"capped": true}},
					{table: "scope_bindings", key: values{"virtual_entity_id": member, "scope_entity_id": owner}, gone: "a project governs no user"},
				},
			},
			{
				name: name + " edge", table: "entity_memberships",
				values: values{"id": id, "virtual_entity_id": owner, "member_entity_id": member, "capped": true},
				want:   []want{{table: "entity_memberships", key: values{"id": id}}},
			},
			{
				name: name + " cap", table: "entity_membership_caps",
				values: values{"membership_id": id, "permission": 1, "all_fields": true},
				want:   []want{{table: "entity_membership_caps", key: values{"membership_id": id, "permission": 1}}},
			},
		}
	}
	rows = append(rows, membership("membership", 1, 1, 3)...)
	rows = append(rows, membership("personal membership", 2, 5, 3)...)
	lost := membership("membership with no edge", 3, 1, 2)[0]
	lost.want = []want{{
		table: "entity_memberships",
		key:   values{"virtual_entity_id": nodeID(testID(projectKind, 1)), "member_entity_id": nodeID(testID(userKind, 2))},
		gone:  "0042 drops association_groups_users; the graph has no edge of this pair, and a NOTICE names it",
	}}
	return area{name: "projects", rows: append(rows, lost)}
}
