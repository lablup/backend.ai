// Package readable holds the condition of a statement that filters rows by a permission bit of a
// user, which the API server (`store/api/rbac`) and the worker stores share, and HeldIDs, which
// runs it for the ids of a worker store.
package readable

import "fmt"

// Refs names the SQL expressions of SQL: the id of the entity, which is a column of the
// statement that holds the condition, and the placeholders of the bind arguments.
type Refs struct {
	ID string
	// Type is the entity type of the id, User the user id and Bit the permission bit (smallint).
	Type, User, Bit string
}

// SQL is the condition that the user holds the bit on the entity. It is the rule of
// SelectGrantedBits (store/api/rbac/queries.sql) without the superadmin, whose statement has no
// condition: change both together (TestReaderOwned compares them). A value is a bind argument;
// only the expressions of r are part of the text.
func SQL(r Refs) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM virtual_entities AS pn
 JOIN entity_memberships AS pem ON pem.member_entity_id = pn.id
 JOIN scope_bindings AS psb ON psb.virtual_entity_id = pem.virtual_entity_id
 JOIN virtual_entities AS pg ON pg.id = psb.scope_entity_id
 JOIN roles AS pr ON pr.scope_type = pg.entity_type AND pr.scope_id = pg.entity_id
 JOIN permissions AS pp ON pp.role_id = pr.id AND pp.entity_type = %[2]s AND pp.all_fields
 JOIN role_user_relations AS pur ON pur.role_id = pr.id
 LEFT JOIN entity_membership_caps AS pc ON pc.membership_id = pem.id AND pc.permission = pp.permission AND pc.all_fields
 WHERE pn.entity_type = %[2]s AND pn.entity_id = %[1]s AND pur.user_id = %[3]s AND pr.state = 'ready'
 AND (NOT pem.capped OR (pc.id IS NOT NULL AND psb.scope_entity_id = psb.virtual_entity_id))
 AND pp.permission & COALESCE(psb.permission_cap, 31::smallint) & %[4]s <> 0)`, r.ID, r.Type, r.User, r.Bit)
}
