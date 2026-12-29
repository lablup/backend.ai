package main

import "fmt"

// The permission graph of v1. The rows are the ones 26.10.3 writes (repositories/ops/v2/
// graph_write.py): a node owns and governs itself, and each scope its creation names
// (created_in of models/*/creators.py) owns and governs it. A domain, a role preset and a
// resource policy are created in the global scope (models/specs/created_in.py), a project and a
// user in their domain and the global scope, a role in its scope. A member of a project is an own
// edge under the cap READ, in projects.go. models/global_entity/seed.py makes the global and the
// public node, which nothing owns; 0005 finds them and leaves them. The data leaves out the edges
// of a shared resource policy, the edges from the public scope, and the global edges of a registry,
// an artifact, a storage and a namespace.

// The kinds of testID.
const (
	domainKind     = 1
	userKind       = 2
	projectKind    = 3
	roleKind       = 4
	presetKind     = 5
	membershipKind = 6
	policyKind     = 7
)

const (
	globalID = "0192a1b2-0000-7000-8000-00000000a001"
	publicID = "0192a1b2-0000-7000-8000-00000000a002"
)

// testID is the fixed id of the n-th row of a kind of the data.
func testID(kind, n int) string { return fmt.Sprintf("0192a1b2-0000-7000-8%03x-%012x", kind, n) }

// nodeID is the id of the node of the entity entityID.
func nodeID(entityID string) string { return entityID[:19] + "f" + entityID[20:] }

func globalEntityArea() area {
	rows := []row{}
	for _, g := range []struct{ name, id string }{{"global", globalID}, {"public", publicID}} {
		rows = append(rows, row{
			name: g.name, table: "global_entities", values: values{"id": g.id, "name": g.name},
			want: []want{{table: "global_entities", key: values{"name": g.name}, values: values{"id": g.id}}},
		})
		rows = append(rows, entityRows(g.name, "global", g.id)...)
	}
	for _, r := range domainArea().rows {
		rows = append(rows, entityRows(r.name, "domain", fmt.Sprint(r.values["id"]), globalID)...)
	}
	return area{name: "global_entities", rows: append(rows, policyNodeRows()...)}
}

// policyNodeRows is the nodes of the policies of v1, which 0041 replaces with the node of each
// resource policy they become.
func policyNodeRows() []row {
	types := map[string]string{
		"keypair_resource_policies": "keypair_resource_policy",
		"user_resource_policies":    "user_resource_policy",
		"project_resource_policies": "project_resource_policy",
	}
	rows := []row{}
	for _, p := range resourcePolicyArea().rows {
		entityType, ok := types[p.table]
		if !ok {
			continue
		}
		for _, r := range entityRows(p.name, entityType, fmt.Sprint(p.values["uuid"]), globalID) {
			for i := range r.want {
				r.want[i].values, r.want[i].gone = nil, "0041 deletes the nodes of the old policies"
			}
			rows = append(rows, r)
		}
	}
	// The nodes of the policies they become, created in the global scope.
	for _, name := range []string{"default", "zero", "project-default"} {
		node := ref{table: "virtual_entities", column: "id", key: values{
			"entity_type": "resource_policy",
			"entity_id":   ref{table: "resource_policies", column: "id", key: values{"name": name}},
		}}
		rows[0].want = append(rows[0].want,
			want{table: "entity_memberships", key: values{"virtual_entity_id": nodeID(globalID), "member_entity_id": node}},
			want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": nodeID(globalID)}},
		)
	}
	return rows
}

// entityRows is the node of an entity, its own and govern edges to itself and the ones from each
// scope of scopeIDs.
func entityRows(label, entityType, entityID string, scopeIDs ...string) []row {
	id := nodeID(entityID)
	rows := []row{{
		name: label + " node " + entityID, table: "virtual_entities",
		values: values{"id": id, "entity_type": entityType, "entity_id": entityID},
		want:   []want{{table: "virtual_entities", key: values{"entity_type": entityType, "entity_id": entityID}, values: values{"id": id}}},
	}}
	owners := []string{id}
	for _, scope := range scopeIDs {
		owners = append(owners, nodeID(scope))
	}
	for _, owner := range owners {
		own := values{"virtual_entity_id": owner, "member_entity_id": id}
		govern := values{"virtual_entity_id": id, "scope_entity_id": owner}
		rows = append(rows,
			row{
				name: label + " own " + entityID + " of " + owner, table: "entity_memberships",
				values: own,
				want:   []want{{table: "entity_memberships", key: own, values: values{"capped": false}}},
			},
			row{
				name: label + " govern " + entityID + " of " + owner, table: "scope_bindings",
				values: govern,
				want:   []want{{table: "scope_bindings", key: govern}},
			},
		)
	}
	return rows
}

// readEdge is the edge under the cap READ from the node owner to the entity entityID.
func readEdge(owner, entityType string, entityID ref) want {
	node := ref{table: "virtual_entities", column: "id", key: values{"entity_type": entityType, "entity_id": entityID}}
	return want{table: "entity_memberships", key: values{"virtual_entity_id": owner, "member_entity_id": node}, values: values{"capped": true}}
}
