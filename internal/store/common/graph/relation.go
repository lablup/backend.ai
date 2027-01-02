package graph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/graph/internal/sqlgen"
)

// Link names a scope and an entity: the scope owns, governs or holds a share of the entity.
type Link struct {
	Scope  entity.RuntimeID
	Entity entity.RuntimeID
}

// Move names the scopes an entity leaves and the scopes it joins.
type Move struct {
	From []entity.RuntimeID
	To   []entity.RuntimeID
}

// RemovedFrom makes each scope stop owning and governing the entity. It is the reverse of
// CreatedIn and does nothing where a scope never did or where a node is missing.
func (w *Writer) RemovedFrom(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, scopes []entity.RuntimeID) error {
	markChanged(ctx)
	for _, s := range uniqueIDs(scopes) {
		p := sqlgen.DeleteGraphOwnParams{ScopeType: string(s.Type), ScopeID: s.UUID, EntityType: string(id.Type), EntityID: id.UUID}
		if err := w.q.DeleteGraphOwn(ctx, tx, p); err != nil {
			return translate(err, id, errcode.Update, "disown")
		}
		if err := w.Ungovern(ctx, tx, Link{Scope: s, Entity: id}); err != nil {
			return err
		}
	}
	return nil
}

// Transfer moves the entity: the scopes in m.From stop owning and governing it, and the
// scopes in m.To own and govern it as if it had been created there.
func (w *Writer) Transfer(ctx context.Context, tx pgx.Tx, id entity.RuntimeID, m Move) error {
	markChanged(ctx)
	if err := w.RemovedFrom(ctx, tx, id, m.From); err != nil {
		return err
	}
	return w.CreatedIn(ctx, tx, id, m.To)
}

// AddMembership makes each scope own and govern every entity named, beside the scopes
// that already hold them. It is idempotent.
func (w *Writer) AddMembership(ctx context.Context, tx pgx.Tx, scopes, entities []entity.RuntimeID) error {
	markChanged(ctx)
	for _, e := range uniqueIDs(entities) {
		if err := w.CreatedIn(ctx, tx, e, scopes); err != nil {
			return err
		}
	}
	return nil
}

// AddMembers is AddMembership of one scope with every entity of ids, all of one type, in a fixed
// number of statements. The scope and the entities need a node. With no entity it does nothing.
func (w *Writer) AddMembers(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, ids []entity.RuntimeID) error {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return nil
	}
	markChanged(ctx)
	id := ids[0]
	nodes, err := w.memberNodes(ctx, tx, scope, ids)
	if err != nil {
		return err
	}
	memberships, err := w.q.UpsertMemberMemberships(ctx, tx, sqlgen.UpsertMemberMembershipsParams{
		ScopeNodeID: nodes.scope, MemberNodeIds: nodes.members,
	})
	if err != nil {
		return translate(err, id, errcode.Create, "own")
	}
	if err := w.q.DeleteMembershipCaps(ctx, tx, memberships); err != nil {
		return translate(err, id, errcode.Create, "clear the caps")
	}
	err = w.q.InsertMemberBindings(ctx, tx, sqlgen.InsertMemberBindingsParams{ScopeNodeID: nodes.scope, MemberNodeIds: nodes.members})
	return translate(err, id, errcode.Create, "govern")
}

// memberNodeIDs are the node of a scope and the nodes of its members.
type memberNodeIDs struct {
	scope   uuid.UUID
	members []uuid.UUID
}

// memberNodes returns the nodes of the scope and of ids, which are all of one type. ids has at
// least one entity and each once.
func (w *Writer) memberNodes(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, ids []entity.RuntimeID) (memberNodeIDs, error) {
	of := make([]uuid.UUID, len(ids))
	for i, e := range ids {
		of[i] = e.UUID
	}
	scopes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{scope})
	if err != nil {
		return memberNodeIDs{}, err
	}
	id := ids[0]
	nodes, err := w.q.SelectGraphNodes(ctx, tx, sqlgen.SelectGraphNodesParams{EntityType: string(id.Type), EntityIds: of})
	if err != nil {
		return memberNodeIDs{}, translate(err, id, errcode.Create, "resolve the nodes")
	}
	if len(nodes) != len(ids) {
		return memberNodeIDs{}, errcode.NewSystem(errDomain, errcode.Create, errcode.NotFound).
			WithMsg(fmt.Sprintf("no node for %d of the %s entities", len(ids)-len(nodes), id.Type))
	}
	return memberNodeIDs{scope: scopes[scope], members: nodes}, nil
}

// RemoveMembership makes each scope stop owning and governing every entity named.
func (w *Writer) RemoveMembership(ctx context.Context, tx pgx.Tx, scopes, entities []entity.RuntimeID) error {
	markChanged(ctx)
	for _, e := range uniqueIDs(entities) {
		if err := w.RemovedFrom(ctx, tx, e, scopes); err != nil {
			return err
		}
	}
	return nil
}

// Govern makes the scope govern the entity, bounded by cap. A scope that already governs
// it keeps its cap. Both need a node.
func (w *Writer) Govern(ctx context.Context, tx pgx.Tx, l Link, cap rbac.Permission) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	nodes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{id, scope})
	if err != nil {
		return err
	}
	err = w.q.InsertGraphGovern(ctx, tx, sqlgen.InsertGraphGovernParams{
		EntityNodeID: nodes[id], ScopeNodeID: nodes[scope], PermissionCap: int16(cap),
	})
	return translate(err, id, errcode.Create, "govern")
}

// Ungovern makes the scope stop governing the entity. It does nothing where it never did
// or where a node is missing.
func (w *Writer) Ungovern(ctx context.Context, tx pgx.Tx, l Link) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	err := w.q.DeleteGraphGovern(ctx, tx, sqlgen.DeleteGraphGovernParams{
		EntityType: string(id.Type), EntityID: id.UUID, ScopeType: string(scope.Type), ScopeID: scope.UUID,
	})
	return translate(err, id, errcode.Update, "ungovern")
}

// WidenShare adds the bits of cap, on every field, to what the scope holds of the entity,
// and never takes away: a share is opened when there is none, and an entity the scope owns
// stays as it is. Both need a node.
func (w *Writer) WidenShare(ctx context.Context, tx pgx.Tx, l Link, cap rbac.Permission) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	bits := bitsOf(cap)
	if len(bits) == 0 {
		return nil
	}
	nodes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{id, scope})
	if err != nil {
		return err
	}
	share, err := w.q.UpsertGraphShare(ctx, tx, sqlgen.UpsertGraphShareParams{ScopeNodeID: nodes[scope], EntityNodeID: nodes[id]})
	if err != nil {
		return translate(err, id, errcode.Update, "open the share")
	}
	if !share.Capped {
		return nil
	}
	if err := w.q.UpsertShareCaps(ctx, tx, sqlgen.UpsertShareCapsParams{MembershipID: share.ID, Bits: bits}); err != nil {
		return translate(err, id, errcode.Update, "widen the share")
	}
	err = w.q.DeleteShareCapFields(ctx, tx, sqlgen.DeleteShareCapFieldsParams{MembershipID: share.ID, Bits: bits})
	return translate(err, id, errcode.Update, "drop the field paths")
}

// NarrowShare takes the bits of cap back from the share, never the share itself. It does
// nothing on a bit never lent, on what the scope owns and on what was never shared.
func (w *Writer) NarrowShare(ctx context.Context, tx pgx.Tx, l Link, cap rbac.Permission) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	bits := bitsOf(cap)
	if len(bits) == 0 {
		return nil
	}
	err := w.q.DeleteShareCaps(ctx, tx, sqlgen.DeleteShareCapsParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, EntityType: string(id.Type), EntityID: id.UUID, Bits: bits,
	})
	return translate(err, id, errcode.Update, "narrow the share")
}

// Unshare takes the entity back from the scope, with the cap rows of the share. What the
// scope owns is not a share and stays.
func (w *Writer) Unshare(ctx context.Context, tx pgx.Tx, l Link) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	err := w.q.DeleteGraphShare(ctx, tx, sqlgen.DeleteGraphShareParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, EntityType: string(id.Type), EntityID: id.UUID,
	})
	return translate(err, id, errcode.Update, "unshare")
}

// UnshareIfEmpty removes the share of the entity to the scope when it holds no cap row.
func (w *Writer) UnshareIfEmpty(ctx context.Context, tx pgx.Tx, l Link) error {
	markChanged(ctx)
	id, scope := l.Entity, l.Scope
	err := w.q.DeleteEmptyGraphShare(ctx, tx, sqlgen.DeleteEmptyGraphShareParams{
		ScopeType: string(scope.Type), ScopeID: scope.UUID, EntityType: string(id.Type), EntityID: id.UUID,
	})
	return translate(err, id, errcode.Update, "unshare the empty share")
}

// bitsOf returns the bits set in cap, one value per bit.
func bitsOf(cap rbac.Permission) []int16 {
	var bits []int16
	for _, p := range []rbac.Permission{
		rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate,
		rbac.PermissionSoftDelete, rbac.PermissionHardDelete,
	} {
		if cap&p != 0 {
			bits = append(bits, int16(p))
		}
	}
	return bits
}
