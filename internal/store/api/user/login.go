package userstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// CreateLoginUser makes the user of a first login in the transaction of the caller: the same
// row, node, preset roles and afterCreate steps as Create, with no gate and no audit entry, since
// the caller (the store of the external identities) decides the creation and records it. The
// role is a user or an admin, a password is never set, and the projects are the model-store
// projects of the domain (the caller joins the others).
func (s *Store) CreateLoginUser(ctx context.Context, tx pgx.Tx, in user.CreateInput) (user.User, error) {
	in = in.WithDefaults()
	if err := in.Validate(); err != nil {
		return user.User{}, err
	}
	if in.Role.Privileged() {
		return user.User{}, errcode.NewEntity(user.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg("a login does not create a superadmin or a monitor")
	}
	if in.Password != nil || len(in.ProjectIDs) > 0 {
		return user.User{}, errcode.NewEntity(user.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg("a login creates a user with no password and no named project")
	}
	spec := createSpec{q: s.q, in: in, global: s.global, history: s.history}
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return user.User{}, err
	}
	u, err := row.CreateWithRoles(ctx, s.graph, tx, spec)
	if err != nil {
		return user.User{}, err
	}
	if err := s.afterCreate(ctx, tx, u, nil); err != nil {
		return user.User{}, err
	}
	return u, nil
}
