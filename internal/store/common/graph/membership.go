package graph

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/graph/internal/sqlgen"
)

// ResetShare replaces what the scope holds of the entity, a share with its cap rows or
// own, with a fresh share of the bits of cap on every field. Both need a node.
func (w *Writer) ResetShare(ctx context.Context, tx pgx.Tx, l Link, cap rbac.Permission) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	nodes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{id, scope})
	if err != nil {
		return err
	}
	if err := w.q.DeleteGraphMembership(ctx, tx, sqlgen.DeleteGraphMembershipParams{ScopeNodeID: nodes[scope], EntityNodeID: nodes[id]}); err != nil {
		return translate(err, id, errcode.Update, "drop the held entity")
	}
	share, err := w.q.InsertGraphShare(ctx, tx, sqlgen.InsertGraphShareParams{ScopeNodeID: nodes[scope], EntityNodeID: nodes[id]})
	if err != nil {
		return translate(err, id, errcode.Update, "open the share")
	}
	bits := bitsOf(cap)
	if len(bits) == 0 {
		return nil
	}
	err = w.q.UpsertShareCaps(ctx, tx, sqlgen.UpsertShareCapsParams{MembershipID: share, Bits: bits})
	return translate(err, id, errcode.Update, "lend the bits")
}

// Disown makes the scope stop holding the entity, as own or as a share, with the cap rows.
// The governance stays. It does nothing where the scope never held it or a node is missing.
func (w *Writer) Disown(ctx context.Context, tx pgx.Tx, l Link) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	err := w.q.DeleteGraphOwn(ctx, tx, sqlgen.DeleteGraphOwnParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, EntityType: string(id.Type), EntityID: id.UUID,
	})
	return translate(err, id, errcode.Update, "disown")
}

// Reached returns the ids of the members that the scope reaches: a node that the scope
// governs holds the member, as own or as a share. The members share one entity type.
func (w *Writer) Reached(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, members []entity.RuntimeID) ([]uuid.UUID, error) {
	if len(members) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UUID
	}
	out, err := w.q.SelectReachedMembers(ctx, tx, sqlgen.SelectReachedMembersParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, MemberType: string(members[0].Type), MemberIds: ids,
	})
	return out, translate(err, scope, errcode.Read, "read the reached members")
}

// Held returns the ids of the members that the scope itself holds, as own or as a share. A
// member that only a node the scope governs holds, such as a user of a resource group linked to
// a project, is reached and not held. The members share one entity type.
func (w *Writer) Held(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, members []entity.RuntimeID) ([]uuid.UUID, error) {
	if len(members) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.UUID
	}
	out, err := w.q.SelectHeldMembers(ctx, tx, sqlgen.SelectHeldMembersParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, MemberType: string(members[0].Type), MemberIds: ids,
	})
	return out, translate(err, scope, errcode.Read, "read the held members")
}
