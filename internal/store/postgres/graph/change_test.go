package graph_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
)

// TestChangeMark checks which calls mark a change of who holds a permission: a
// membership, a share, an ownership or a governance do, a provision and the created_in
// scopes of a new entity do not.
func TestChangeMark(t *testing.T) {
	scope, member := domainID(), domainID()
	link := graph.Link{Scope: scope, Entity: member}
	cases := []struct {
		name string
		call func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error
		want bool
	}{
		{"ProvisionGlobal", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error { return w.ProvisionGlobal(ctx, tx, member) }, false},
		{"ProvisionIn", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.ProvisionIn(ctx, tx, member, []entity.RuntimeID{scope})
		}, false},
		{"CreatedIn", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.CreatedIn(ctx, tx, member, []entity.RuntimeID{scope})
		}, false},
		{"RemovedFrom", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.RemovedFrom(ctx, tx, member, []entity.RuntimeID{scope})
		}, true},
		{"Transfer", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.Transfer(ctx, tx, member, graph.Move{From: []entity.RuntimeID{scope}, To: []entity.RuntimeID{scope}})
		}, true},
		{"AddMembership", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.AddMembership(ctx, tx, []entity.RuntimeID{scope}, []entity.RuntimeID{member})
		}, true},
		{"RemoveMembership", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.RemoveMembership(ctx, tx, []entity.RuntimeID{scope}, []entity.RuntimeID{member})
		}, true},
		{"Govern", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.Govern(ctx, tx, link, rbac.PermissionRead)
		}, true},
		{"Ungovern", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error { return w.Ungovern(ctx, tx, link) }, true},
		{"WidenShare", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.WidenShare(ctx, tx, link, rbac.PermissionRead)
		}, true},
		{"NarrowShare", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error {
			return w.NarrowShare(ctx, tx, link, rbac.PermissionRead)
		}, true},
		{"Unshare", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error { return w.Unshare(ctx, tx, link) }, true},
		{"UnshareIfEmpty", func(ctx context.Context, w *graph.Writer, tx pgx.Tx) error { return w.UnshareIfEmpty(ctx, tx, link) }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pool := newPool(t)
			w := graph.New()
			// The nodes exist, so the calls that need them run.
			mustTx(t, pool, func(tx pgx.Tx) error {
				if err := w.ProvisionGlobal(t.Context(), tx, scope); err != nil {
					return err
				}
				return w.ProvisionGlobal(t.Context(), tx, member)
			})
			ctx, mark := graph.WithChangeMark(t.Context())
			mustTx(t, pool, func(tx pgx.Tx) error { return c.call(ctx, w, tx) })
			if mark.Changed() != c.want {
				t.Fatalf("Changed = %v, want %v", mark.Changed(), c.want)
			}
		})
	}
	t.Run("a context without a mark is fine", func(t *testing.T) {
		pool := newPool(t)
		mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().Ungovern(t.Context(), tx, link) })
	})
}
