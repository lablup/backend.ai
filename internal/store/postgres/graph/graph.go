package graph

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

const (
	// errDomain is the errcode domain of an error the graph writes raise.
	errDomain errcode.ErrorDomain = "permission-graph"

	// Entity types of the rows that go with another entity by foreign key.
	roleType  entity.Type = "role"
	shareType entity.Type = "entity_share"
)

const insertNodeSQL = `
INSERT INTO virtual_entities (entity_type, entity_id)
VALUES ($1, $2)
ON CONFLICT (entity_type, entity_id) DO NOTHING
RETURNING id`

const insertSelfMembershipSQL = `
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
VALUES ($1, $1, false)
ON CONFLICT DO NOTHING`

const insertSelfBindingSQL = `
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
VALUES ($1, $1, NULL)
ON CONFLICT DO NOTHING`

const selectNodesSQL = `
SELECT entity_type, entity_id, id
FROM virtual_entities
WHERE (entity_type, entity_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))`

const upsertScopeMembershipsSQL = `
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s, $1, false FROM unnest($2::uuid[]) AS s
ON CONFLICT (virtual_entity_id, member_entity_id) DO UPDATE SET capped = false
RETURNING id`

const deleteMembershipCapsSQL = `
DELETE FROM entity_membership_caps WHERE membership_id = ANY($1::uuid[])`

const insertScopeBindingsSQL = `
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT $1, s, NULL FROM unnest($2::uuid[]) AS s
ON CONFLICT DO NOTHING`

const selectScopedRolesSQL = `
SELECT id FROM roles
WHERE (scope_type, scope_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))`

const selectRelatedSharesSQL = `
SELECT id FROM entity_shares
WHERE (target_entity_type, target_entity_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))
   OR (recipient_entity_type, recipient_entity_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))`

const deleteNodesSQL = `
DELETE FROM virtual_entities
WHERE (entity_type, entity_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))`

const deleteLabelsSQL = `
DELETE FROM entity_labels
WHERE (entity_type, entity_id) IN (SELECT t, i FROM unnest($1::text[], $2::uuid[]) AS k(t, i))`

// ProvisionGlobal puts the entity into the graph: its virtual entity, which owns and
// governs itself. It does nothing when the entity already has a node.
func ProvisionGlobal(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) error {
	var node uuid.UUID
	err := tx.QueryRow(ctx, insertNodeSQL, string(id.Type), id.UUID).Scan(&node)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return translate(err, id, errcode.Create, "insert the node")
	}
	if _, err := tx.Exec(ctx, insertSelfMembershipSQL, node); err != nil {
		return translate(err, id, errcode.Create, "insert the self own")
	}
	if _, err := tx.Exec(ctx, insertSelfBindingSQL, node); err != nil {
		return translate(err, id, errcode.Create, "insert the self govern")
	}
	return nil
}

// ProvisionIn is ProvisionGlobal followed by the scopes in createdIn owning and
// governing the entity. A scope without a node fails with errcode NotFound. A scope
// that held the entity as a share holds it as own afterwards, and the cap rows of that
// share go.
func ProvisionIn(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, createdIn []entity.RuntimeID) error {
	if err := ProvisionGlobal(ctx, tx, id); err != nil {
		return err
	}
	return createdInScopes(ctx, tx, id, createdIn)
}

func createdInScopes(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, scopes []entity.RuntimeID) error {
	scopes = uniqueIDs(scopes)
	if len(scopes) == 0 {
		return nil
	}
	nodes, err := nodeIDs(ctx, tx, append([]entity.RuntimeID{id}, scopes...))
	if err != nil {
		return err
	}
	entityNode := nodes[id]
	scopeNodes := make([]uuid.UUID, 0, len(scopes))
	for _, s := range scopes {
		scopeNodes = append(scopeNodes, nodes[s])
	}
	memberships, err := collectUUIDs(ctx, tx, upsertScopeMembershipsSQL, entityNode, scopeNodes)
	if err != nil {
		return translate(err, id, errcode.Create, "own")
	}
	if _, err := tx.Exec(ctx, deleteMembershipCapsSQL, memberships); err != nil {
		return translate(err, id, errcode.Create, "clear the caps")
	}
	if _, err := tx.Exec(ctx, insertScopeBindingsSQL, entityNode, scopeNodes); err != nil {
		return translate(err, id, errcode.Create, "govern")
	}
	return nil
}

// Teardown removes the node of the entity, which takes every relation naming it by
// foreign key, and the labels put on the entity. The nodes of the roles scoped to it
// and of the shares naming it go as well, transitively, because the rows of those
// entities go with the node. It does nothing for an entity without a node.
func Teardown(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) error {
	keys, err := cascadedKeys(ctx, tx, id)
	if err != nil {
		return err
	}
	types, ids := splitKeys(keys)
	if _, err := tx.Exec(ctx, deleteNodesSQL, types, ids); err != nil {
		return translate(err, id, errcode.Purge, "delete the node")
	}
	if _, err := tx.Exec(ctx, deleteLabelsSQL, types, ids); err != nil {
		return translate(err, id, errcode.Purge, "delete the labels")
	}
	return nil
}

// cascadedKeys returns id and the roles and shares that deleting its node takes by
// foreign key, transitively.
func cascadedKeys(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) ([]entity.RuntimeID, error) {
	seen := map[entity.RuntimeID]struct{}{id: {}}
	all := []entity.RuntimeID{id}
	frontier := []entity.RuntimeID{id}
	for len(frontier) > 0 {
		types, ids := splitKeys(frontier)
		roles, err := collectUUIDs(ctx, tx, selectScopedRolesSQL, types, ids)
		if err != nil {
			return nil, translate(err, id, errcode.Purge, "list the roles")
		}
		shares, err := collectUUIDs(ctx, tx, selectRelatedSharesSQL, types, ids)
		if err != nil {
			return nil, translate(err, id, errcode.Purge, "list the shares")
		}
		frontier = nil
		candidates := make([]entity.RuntimeID, 0, len(roles)+len(shares))
		for _, u := range roles {
			candidates = append(candidates, entity.RuntimeID{Type: roleType, UUID: u})
		}
		for _, u := range shares {
			candidates = append(candidates, entity.RuntimeID{Type: shareType, UUID: u})
		}
		for _, c := range candidates {
			if _, ok := seen[c]; ok {
				continue
			}
			seen[c] = struct{}{}
			frontier = append(frontier, c)
			all = append(all, c)
		}
	}
	return all, nil
}

func collectUUIDs(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// nodeIDs resolves the node of every entity. It never creates one: an entity without a
// node fails with errcode NotFound naming each of them.
func nodeIDs(ctx context.Context, tx pgx.Tx, keys []entity.RuntimeID) (map[entity.RuntimeID]uuid.UUID, error) {
	types, ids := splitKeys(keys)
	rows, err := tx.Query(ctx, selectNodesSQL, types, ids)
	if err != nil {
		return nil, translate(err, keys[0], errcode.Create, "resolve the nodes")
	}
	defer rows.Close()
	nodes := make(map[entity.RuntimeID]uuid.UUID, len(keys))
	for rows.Next() {
		var (
			t    string
			id   uuid.UUID
			node uuid.UUID
		)
		if err := rows.Scan(&t, &id, &node); err != nil {
			return nil, fmt.Errorf("scan a node: %w", err)
		}
		nodes[entity.RuntimeID{Type: entity.Type(t), UUID: id}] = node
	}
	if err := rows.Err(); err != nil {
		return nil, translate(err, keys[0], errcode.Create, "resolve the nodes")
	}
	var missing []string
	for _, k := range keys {
		if _, ok := nodes[k]; !ok {
			missing = append(missing, fmt.Sprintf("%s:%s", k.Type, k.UUID))
		}
	}
	if len(missing) > 0 {
		return nil, errcode.NewSystem(errDomain, errcode.Create, errcode.NotFound).
			WithMsg(fmt.Sprintf("no node for %v", missing))
	}
	return nodes, nil
}

func translate(err error, id entity.RuntimeID, op errcode.Operation, what string) error {
	return postgres.TranslateError(fmt.Errorf("%s of %s %s: %w", what, id.Type, id.UUID, err), id.Type, op)
}

func splitKeys(keys []entity.RuntimeID) ([]string, []uuid.UUID) {
	types := make([]string, len(keys))
	ids := make([]uuid.UUID, len(keys))
	for i, k := range keys {
		types[i] = string(k.Type)
		ids[i] = k.UUID
	}
	return types, ids
}

// uniqueIDs returns ids without duplicates, in the order of first appearance.
func uniqueIDs(ids []entity.RuntimeID) []entity.RuntimeID {
	seen := make(map[entity.RuntimeID]struct{}, len(ids))
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return slices.Clip(out)
}
