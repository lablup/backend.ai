package graph

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/postgres"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/graph/internal/sqlgen"
)

const (
	// errDomain is the errcode domain of an error the graph writes raise.
	errDomain errcode.ErrorDomain = "permission-graph"

	// Entity types of the rows that go with another entity by foreign key.
	roleType  entity.Type = "role"
	shareType entity.Type = "entity_share"
)

// Writer writes the permission graph rows. Build it once with New and share it.
type Writer struct {
	q *sqlgen.Queries
}

// New returns a Writer.
func New() *Writer { return &Writer{q: sqlgen.New()} }

// ProvisionGlobal puts the entity into the graph: its virtual entity, which owns and
// governs itself. It does nothing when the entity already has a node.
func (w *Writer) ProvisionGlobal(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) error {
	node, inserted, err := postgres.Optional(w.q.InsertGraphNode(ctx, tx, sqlgen.InsertGraphNodeParams{EntityType: string(id.Type), EntityID: id.UUID}))
	if err != nil {
		return translate(err, id, errcode.Create, "insert the node")
	}
	if !inserted {
		return nil
	}
	if err := w.q.InsertGraphSelfOwn(ctx, tx, node); err != nil {
		return translate(err, id, errcode.Create, "insert the self own")
	}
	if err := w.q.InsertGraphSelfGovern(ctx, tx, node); err != nil {
		return translate(err, id, errcode.Create, "insert the self govern")
	}
	return nil
}

// ProvisionIn is ProvisionGlobal followed by the scopes in createdIn owning and
// governing the entity. A scope without a node fails with errcode NotFound. A scope
// that held the entity as a share holds it as own afterwards, and the cap rows of that
// share go.
func (w *Writer) ProvisionIn(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, createdIn []entity.RuntimeID) error {
	if err := w.ProvisionGlobal(ctx, tx, id); err != nil {
		return err
	}
	return w.CreatedIn(ctx, tx, id, createdIn)
}

// CreatedIn makes each scope own and govern the entity, as ProvisionIn does after the
// node. The entity and the scopes need a node.
func (w *Writer) CreatedIn(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, scopes []entity.RuntimeID) error {
	scopes = uniqueIDs(scopes)
	if len(scopes) == 0 {
		return nil
	}
	nodes, err := w.nodeIDs(ctx, tx, append([]entity.RuntimeID{id}, scopes...))
	if err != nil {
		return err
	}
	entityNode := nodes[id]
	scopeNodes := make([]uuid.UUID, 0, len(scopes))
	for _, s := range scopes {
		scopeNodes = append(scopeNodes, nodes[s])
	}
	memberships, err := w.q.UpsertScopeMemberships(ctx, tx, sqlgen.UpsertScopeMembershipsParams{
		MemberNodeID: entityNode,
		ScopeNodeIds: scopeNodes,
	})
	if err != nil {
		return translate(err, id, errcode.Create, "own")
	}
	if err := w.q.DeleteMembershipCaps(ctx, tx, memberships); err != nil {
		return translate(err, id, errcode.Create, "clear the caps")
	}
	err = w.q.InsertScopeBindings(ctx, tx, sqlgen.InsertScopeBindingsParams{NodeID: entityNode, ScopeNodeIds: scopeNodes})
	if err != nil {
		return translate(err, id, errcode.Create, "govern")
	}
	return nil
}

// Teardown removes the node of the entity, which takes every relation naming it by
// foreign key, and the labels put on the entity. The nodes of the roles scoped to it
// and of the shares naming it go as well, transitively, because the rows of those
// entities go with the node. It does nothing for an entity without a node.
func (w *Writer) Teardown(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) error {
	keys, err := w.cascadedKeys(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := w.q.DeleteGraphNode(ctx, tx, sqlgen.DeleteGraphNodeParams{EntityType: string(k.Type), EntityID: k.UUID}); err != nil {
			return translate(err, id, errcode.Purge, "delete the node")
		}
	}
	for _, k := range keys {
		if err := w.q.DeleteGraphLabels(ctx, tx, sqlgen.DeleteGraphLabelsParams{EntityType: string(k.Type), EntityID: k.UUID}); err != nil {
			return translate(err, id, errcode.Purge, "delete the labels")
		}
	}
	return nil
}

// cascadedKeys returns id and the roles and shares that deleting its node takes by
// foreign key, transitively.
func (w *Writer) cascadedKeys(ctx context.Context, tx pgx.Tx, id entity.RuntimeID) ([]entity.RuntimeID, error) {
	seen := map[entity.RuntimeID]struct{}{id: {}}
	all := []entity.RuntimeID{id}
	frontier := []entity.RuntimeID{id}
	for len(frontier) > 0 {
		var candidates []entity.RuntimeID
		for _, k := range frontier {
			roles, err := w.q.SelectScopedRoleIDs(ctx, tx, sqlgen.SelectScopedRoleIDsParams{ScopeType: string(k.Type), ScopeID: k.UUID})
			if err != nil {
				return nil, translate(err, id, errcode.Purge, "list the roles")
			}
			shares, err := w.q.SelectRelatedShareIDs(ctx, tx, sqlgen.SelectRelatedShareIDsParams{EntityType: string(k.Type), EntityID: k.UUID})
			if err != nil {
				return nil, translate(err, id, errcode.Purge, "list the shares")
			}
			for _, u := range roles {
				candidates = append(candidates, entity.RuntimeID{Type: roleType, UUID: u})
			}
			for _, u := range shares {
				candidates = append(candidates, entity.RuntimeID{Type: shareType, UUID: u})
			}
		}
		frontier = nil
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

// nodeIDs resolves the node of every entity. It never creates one: an entity without a
// node fails with errcode NotFound naming each of them.
func (w *Writer) nodeIDs(ctx context.Context, tx pgx.Tx, keys []entity.RuntimeID) (map[entity.RuntimeID]uuid.UUID, error) {
	nodes := make(map[entity.RuntimeID]uuid.UUID, len(keys))
	var missing []string
	for _, k := range keys {
		node, found, err := postgres.Optional(w.q.SelectGraphNode(ctx, tx, sqlgen.SelectGraphNodeParams{EntityType: string(k.Type), EntityID: k.UUID}))
		if err != nil {
			return nil, translate(err, k, errcode.Create, "resolve the node")
		}
		if !found {
			missing = append(missing, fmt.Sprintf("%s:%s", k.Type, k.UUID))
			continue
		}
		nodes[k] = node
	}
	if len(missing) > 0 {
		return nil, errcode.NewSystem(errDomain, errcode.Create, errcode.NotFound).
			WithMsg(fmt.Sprintf("no node for %v", missing))
	}
	return nodes, nil
}

func translate(err error, id entity.RuntimeID, op errcode.Operation, what string) error {
	if err == nil {
		return nil
	}
	return postgres.TranslateError(fmt.Errorf("%s of %s %s: %w", what, id.Type, id.UUID, err), id.Type, op)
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
