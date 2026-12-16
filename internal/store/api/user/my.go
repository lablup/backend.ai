package userstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// UpdateMy changes the full name and the allowed client IPs of the acting user. A list of
// allowed addresses that leaves out the address of the request is InvalidInput unless Force is
// set. A user whose purge is requested or under way is a conflict.
func (s *Store) UpdateMy(ctx context.Context, in user.MyUpdateInput) (user.User, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return user.User{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Unauthorized)
	}
	return pipeline.Write(ctx, s.std.Pipeline, myWrite{s: s, id: acting.ID, in: in})
}

// myWrite is the write of UpdateMy.
type myWrite struct {
	s  *Store
	id entity.UserID
	in user.MyUpdateInput
}

func (w myWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: user.UpdateMyOperation(), ID: w.id.Runtime()}
}

func (w myWrite) AuditDetail() string { return "my user" }

func (w myWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (user.User, error) {
	in := user.UpdateInput{FullName: w.in.FullName, AllowedClientIPs: w.in.AllowedClientIPs}
	if err := in.Validate(); err != nil {
		return user.User{}, err
	}
	if _, set := w.in.AllowedClientIPs.Get(); set && !w.in.Force {
		client, known := requestctx.ClientIPFrom(ctx)
		if !known {
			return user.User{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.InvalidInput).
				WithMsg("the address of the request is unknown; set force to apply allowedClientIps")
		}
		if err := w.in.CheckClientIP(client); err != nil {
			return user.User{}, err
		}
	}
	if in.IsEmpty() {
		cur, err := w.s.rows.Read(ctx, tx, w.id, errcode.Update)
		if err != nil {
			return user.User{}, err
		}
		return cur, w.s.rows.Updatable(cur)
	}
	u, err := row.Update(ctx, tx, updateSpec{q: w.s.q, id: w.id, in: in, hasher: w.s.hasher, graph: w.s.graph, mine: true})
	if err != nil {
		return user.User{}, err
	}
	if u.Change == row.Missing {
		return user.User{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}
