package graph

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/graph/internal/sqlgen"
)

// Mirror gives the entity `to` the place of `from` in the graph: its node, the scopes that own
// or share it with their caps, and the scopes that govern it. from needs a node, and keeps its
// rows. Rows `to` already has stay. It is for an entity that takes over another one, so it does
// not mark a change of who holds a permission, as a create does not.
func (w *Writer) Mirror(ctx context.Context, tx pgx.Tx, from, to entity.RuntimeID) error {
	if err := w.ProvisionGlobal(ctx, tx, to); err != nil {
		return err
	}
	nodes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{from, to})
	if err != nil {
		return err
	}
	source, target := nodes[from], nodes[to]
	if err := w.q.MirrorGraphMemberships(ctx, tx, sqlgen.MirrorGraphMembershipsParams{FromNodeID: source, ToNodeID: target}); err != nil {
		return translate(err, to, errcode.Create, "mirror the memberships")
	}
	if err := w.q.MirrorGraphCaps(ctx, tx, sqlgen.MirrorGraphCapsParams{FromNodeID: source, ToNodeID: target}); err != nil {
		return translate(err, to, errcode.Create, "mirror the caps")
	}
	if err := w.q.MirrorGraphCapFields(ctx, tx, sqlgen.MirrorGraphCapFieldsParams{FromNodeID: source, ToNodeID: target}); err != nil {
		return translate(err, to, errcode.Create, "mirror the cap fields")
	}
	if err := w.q.MirrorGraphBindings(ctx, tx, sqlgen.MirrorGraphBindingsParams{FromNodeID: source, ToNodeID: target}); err != nil {
		return translate(err, to, errcode.Create, "mirror the governing scopes")
	}
	return nil
}

// MoveShares moves what the shares of from give to to, which Mirror has made: the nodes of the
// shares are owned and governed by to, and from loses every lend of it. Both need a node. It
// marks no change, as Mirror does not.
func (w *Writer) MoveShares(ctx context.Context, tx pgx.Tx, from, to entity.RuntimeID) error {
	nodes, err := w.nodeIDs(ctx, tx, []entity.RuntimeID{from, to})
	if err != nil {
		return err
	}
	source, target := nodes[from], nodes[to]
	shareType := string(entity.EntityShareKind{}.Type())
	err = w.q.MoveGraphShareMemberships(ctx, tx, sqlgen.MoveGraphShareMembershipsParams{FromNodeID: source, ToNodeID: target, ShareType: shareType})
	if err != nil {
		return translate(err, to, errcode.Update, "move the shares")
	}
	err = w.q.MoveGraphShareBindings(ctx, tx, sqlgen.MoveGraphShareBindingsParams{FromNodeID: source, ToNodeID: target, ShareType: shareType})
	if err != nil {
		return translate(err, to, errcode.Update, "move the governance of the shares")
	}
	return translate(w.q.DeleteGraphLends(ctx, tx, source), from, errcode.Update, "drop the lends")
}
