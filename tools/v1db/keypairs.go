package main

import "fmt"

// The keypairs of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/keypair/row.py (access_key up to 20 characters, one default
// keypair for a user). The keys are made up. The migrations keep every keypair as it is.
func keypairArea() area {
	rows := []row{}
	add := func(accessKey string, user int, policy string, set values) {
		v := values{
			"access_key": accessKey, "secret_key": "made-up-secret-" + accessKey, "user": testID(userKind, user),
			"is_active": true, "is_admin": false, "is_default": true, "resource_policy": policy,
			"ssh_private_key": "made-up-private-key-" + accessKey,
		}
		after := values{"secret_key": v["secret_key"], "ssh_private_key": v["ssh_private_key"], "user": testID(userKind, user), "is_active": true, "is_admin": false, "is_default": true, "rate_limit": 10000}
		for k, x := range set {
			v[k], after[k] = x, x
		}
		rows = append(rows, row{
			name: accessKey, table: "keypairs", values: v, secrets: []string{"secret_key", "ssh_private_key"},
			want: []want{{table: "keypairs", key: values{"access_key": accessKey}, values: after}},
		})
	}
	add("AKIATEST000000000001", 1, "default", values{"is_admin": true, "rate_limit": 0})
	add("AKIATEST000000000002", 3, "default", values{"ssh_public_key": "ssh-rsa AAAAmadeup", "num_queries": 7})
	// The default keypair gives the policy, before an active one and an older one.
	add("AKIATEST000000000003", 23, "negative", values{"is_active": false, "rate_limit": -1})
	add("AKIATEST000000000004", 23, "zero", values{"is_default": false})
	add("AKIATEST000000000005", 23, "default", values{"is_default": false, "is_active": false})
	add("AKIATEST000000000006", 24, "zero", values{"is_default": false, "is_active": false})
	for i, user := range []int{8, 13, 14} {
		add(fmt.Sprintf("AKIATEST0000000001%02d", i), user, "default", nil)
	}
	return area{name: "keypairs", rows: rows}
}
