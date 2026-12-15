package graph

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/graph/internal/sqlgen"
)

// TeardownAll is Teardown for each entity of ids. An entity named twice, or taken by the
// cascade of another, counts once.
func (w *Writer) TeardownAll(ctx context.Context, tx pgx.Tx, ids []entity.RuntimeID) error {
	for _, id := range uniqueIDs(ids) {
		if err := w.Teardown(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// Enroll puts the user of l.Entity on the scope of l.Scope: a share capped to READ
// (ResetShare) and the active auto_assign roles of the scope. With owner it grants the roles
// of the presets that auto_assign_to_owner too. A role the user holds stays.
func (w *Writer) Enroll(ctx context.Context, tx pgx.Tx, l Link, owner bool) error {
	if err := w.ResetShare(ctx, tx, l, rbac.PermissionRead); err != nil {
		return err
	}
	return w.grantScopeRoles(ctx, tx, l, owner)
}

// MoveUser moves the user between scopes, as a user changes its domain: the scopes in
// m.From stop owning and governing the user and the scopes in m.To own and govern it
// (Transfer), the roles scoped to each scope of m.From go, and the active auto_assign roles
// of each scope of m.To are granted. The nodes of m.To must exist.
func (w *Writer) MoveUser(ctx context.Context, tx pgx.Tx, user entity.RuntimeID, m Move) error {
	if err := w.Transfer(ctx, tx, user, m); err != nil {
		return err
	}
	for _, from := range uniqueIDs(m.From) {
		err := w.q.RevokeScopeRoles(ctx, tx, sqlgen.RevokeScopeRolesParams{UserID: user.UUID, ScopeType: string(from.Type), ScopeID: from.UUID})
		if err != nil {
			return translate(err, user, errcode.Update, "revoke the roles")
		}
	}
	for _, to := range uniqueIDs(m.To) {
		if err := w.grantScopeRoles(ctx, tx, Link{Scope: to, Entity: user}, false); err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) grantScopeRoles(ctx context.Context, tx pgx.Tx, l Link, owner bool) error {
	err := w.q.GrantScopeRoles(ctx, tx, sqlgen.GrantScopeRolesParams{UserID: l.Entity.UUID, ScopeType: string(l.Scope.Type), ScopeID: l.Scope.UUID, Owner: owner})
	return translate(err, l.Entity, errcode.Update, "grant the roles")
}
