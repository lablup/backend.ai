package main

// The domains of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/domain/row.py (name up to 64 characters, description up to 512,
// data/domain/types.py for status) and fixtures/manager/example-users.json.
// 0002 and 0006 give the lifecycle columns, 0003 drops the legacy ones, 0034 gives the policy.
func domainArea() area {
	return area{name: "domains", rows: []row{
		domainRow("default", values{"description": "The default domain", "is_default": true},
			values{"description": "The default domain", "state": "ready", "deleted_at": nil, "resource_policy_id": nil}),
		domainRow("no-description", values{"description": nil},
			values{"description": nil, "state": "ready"}),
		domainRow("deleted", values{"is_active": false, "status": "deleted"},
			values{"state": "deleted", "desired_state": nil}),
		domainWithSlots(),
	}}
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

// domainWithSlots has slots, which 0034 moves to a policy of its own.
func domainWithSlots() row {
	r := domainRow("with-slots", values{"total_resource_slots": values{"cpu": "8", "mem": "16g"}},
		values{"state": "ready"})
	r.want = append(r.want, want{
		table: "resource_policies", key: values{"name": "domain-1"},
		values: values{"default_for_unspecified": "UNLIMITED"},
	})
	return r
}
