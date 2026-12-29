package main

import "strings"

// The domains of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/domain/row.py (name up to 64 characters, description up to 512,
// data/domain/types.py for status) and fixtures/manager/example-users.json.
// 0002 and 0006 give the lifecycle columns, 0003 drops the legacy ones, 0034 moves the slots of a
// domain to a resource policy, where a size such as 16g is in bytes.
// The name is unique and compared as is, so two names may differ in case only.
func domainArea() area {
	rows := []row{
		domainRow("default", values{"id": defaultDomainID, "description": "The default domain", "is_default": true},
			values{"description": "The default domain", "state": "ready", "deleted_at": nil, "resource_policy_id": nil}),
		domainRow("no-description", values{"description": nil},
			values{"description": nil, "state": "ready", "resource_policy_id": nil}),
		domainRow("deleted", values{"is_active": false, "status": "deleted"},
			values{"state": "deleted", "desired_state": nil, "resource_policy_id": nil}),
		domainRow("other-domain", values{"id": otherDomainID, "description": ""},
			values{"id": otherDomainID, "description": "", "state": "ready"}),
		domainRow("Other-Domain", values{"description": strings.Repeat("한", 512)},
			values{"description": strings.Repeat("한", 512), "state": "ready"}),
		domainRow(strings.Repeat("도", 64), values{}, values{"state": "ready"}),
		domainWithSlots("with-slots", values{"cpu": "8", "mem": "16g"}, 8, 16<<30),
		domainRow("templated", values{"id": templatedDomainID}, values{"state": "ready"}),
	}
	// A domain of no fixed id takes one, which its node of the graph refers to.
	for i := range rows {
		if _, ok := rows[i].values["id"]; !ok {
			rows[i].values["id"] = testID(domainKind, 10+i)
		}
	}
	return area{name: "domains", rows: rows}
}

// domainRow is a domain with the values of set over the ones of an empty active domain, and what
// its row of domains is after the migrations.
func domainRow(name string, set, after values) row {
	v := values{
		"name": name, "is_active": true, "status": "active", "total_resource_slots": values{},
		"allowed_vfolder_hosts": values{}, "allowed_docker_registries": []string{"cr.backend.ai"},
		"dotfiles": []byte{0x90},
	}
	for k, x := range set {
		v[k] = x
	}
	return row{
		name: name, table: "domains", values: v,
		want: []want{{table: "domains", key: values{"name": name}, values: after}},
	}
}

// domainWithSlots is a domain with slots, and the policy and the quantities they become.
func domainWithSlots(name string, slots values, cpu, mem int) row {
	r := domainRow(name, values{"total_resource_slots": slots}, values{"state": "ready"})
	policy := ref{table: "domains", column: "resource_policy_id", key: values{"name": name}}
	r.want = append(r.want,
		want{
			table: "resource_policies", key: values{"id": policy},
			values: values{"default_for_unspecified": "UNLIMITED", "is_user_default": false, "is_project_default": false},
		},
		totalSlot(policy, "cpu", cpu),
		totalSlot(policy, "mem", mem),
	)
	return r
}
