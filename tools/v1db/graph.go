package main

import "fmt"

// The permission graph of v1. The rows are the ones 26.10.3 writes:
// src/ai/backend/manager/models/global_entity/seed.py for the global and the public node, and
// models/virtual_entity for the node of an entity, the own and govern edges to itself and the
// edges from the scope it belongs to. 0005 finds the rows of global_entities and leaves them.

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
	for name, id := range map[string]string{"global": globalID, "public": publicID} {
		rows = append(rows, row{
			name: name, table: "global_entities", values: values{"id": id, "name": name},
			want: []want{{table: "global_entities", key: values{"name": name}, values: values{"id": id}}},
		})
	}
	for _, id := range []string{globalID, publicID} {
		rows = append(rows, nodeRows("global", id)...)
	}
	for name, id := range map[string]string{"default": defaultDomainID, "other-domain": otherDomainID} {
		for _, r := range nodeRows("domain", id) {
			r.name = name + " " + r.name
			rows = append(rows, r)
		}
	}
	return area{name: "global_entities", rows: rows}
}

// nodeRows is the node of an entity and its own and govern edges to itself.
func nodeRows(entityType, entityID string) []row {
	id := nodeID(entityID)
	return []row{
		{
			name: "node " + entityID, table: "virtual_entities",
			values: values{"id": id, "entity_type": entityType, "entity_id": entityID},
			want:   []want{{table: "virtual_entities", key: values{"entity_type": entityType, "entity_id": entityID}, values: values{"id": id}}},
		},
		edgeRow("own "+entityID, id, id),
		{
			name: "govern " + entityID, table: "scope_bindings",
			values: values{"virtual_entity_id": id, "scope_entity_id": id},
			want:   []want{{table: "scope_bindings", key: values{"virtual_entity_id": id, "scope_entity_id": id}}},
		},
	}
}

// edgeRow is an own edge from the node owner to the node member.
func edgeRow(name, owner, member string) row {
	key := values{"virtual_entity_id": owner, "member_entity_id": member}
	return row{
		name: name, table: "entity_memberships",
		values: values{"virtual_entity_id": owner, "member_entity_id": member},
		want:   []want{{table: "entity_memberships", key: key, values: values{"capped": false}}},
	}
}
