package vfolderstore

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolder/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// PutMountPolicy sets the mount permission of one user on a vfolder, and makes the policy when
// the user has none. The gate is the UPDATE of the vfolder. A policy on the owner of a personal
// vfolder is a bad request, and on oneself needs a superadmin. A permission above the level the
// acting user holds needs a superadmin, the owner of a personal vfolder or a user who governs
// the project with UPDATE.
func (s *Store) PutMountPolicy(ctx context.Context, in vfolder.MountPolicyInput) (vfolder.MountPolicy, error) {
	if err := in.Validate(); err != nil {
		return vfolder.MountPolicy{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, policyWrite{s: s, in: in, put: true})
}

// PurgeMountPolicy removes the mount policy of one user on a vfolder and returns it. A user with
// no policy is a not found. The gate and the rules of the user are those of PutMountPolicy.
func (s *Store) PurgeMountPolicy(ctx context.Context, id entity.VFolderID, user entity.UserID) (vfolder.MountPolicy, error) {
	return pipeline.Write(ctx, s.std.Pipeline, policyWrite{s: s, in: vfolder.MountPolicyInput{VFolderID: id, UserID: user}})
}

// policyWrite is the write of the mount policy of one user. The audit entry names the vfolder.
type policyWrite struct {
	s   *Store
	in  vfolder.MountPolicyInput
	put bool
}

func (w policyWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: vfolder.UpdateOperation(), ID: w.in.VFolderID.Runtime()}
}

func (policyWrite) AuditTargets(p vfolder.MountPolicy) []entity.RuntimeID {
	return []entity.RuntimeID{p.VFolderID.Runtime()}
}

func (w policyWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (vfolder.MountPolicy, error) {
	op := errcode.Update
	if !w.put {
		op = errcode.Purge
	}
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return vfolder.MountPolicy{}, errcode.NewEntity(vfolder.Type(), op, errcode.Unauthorized)
	}
	if _, found, err := db.Optional(w.s.q.LockVFolder(ctx, tx, w.in.VFolderID)); err != nil {
		return vfolder.MountPolicy{}, db.TranslateError(err, vfolder.Type(), op)
	} else if !found {
		return vfolder.MountPolicy{}, errcode.NewEntity(vfolder.Type(), op, errcode.NotFound)
	}
	if err := w.s.checkPolicyRules(ctx, tx, w.in, actor); err != nil {
		return vfolder.MountPolicy{}, err
	}
	if !w.put {
		return w.s.deletePolicy(ctx, tx, w.in)
	}
	r, err := w.s.q.UpsertMountPolicy(ctx, tx, sqlgen.UpsertMountPolicyParams{
		VfolderID: w.in.VFolderID, UserID: w.in.UserID, Permission: string(w.in.Permission),
	})
	if err != nil {
		return vfolder.MountPolicy{}, db.TranslateError(err, vfolder.Type(), errcode.Update)
	}
	return policyOf(r), nil
}

func (s *Store) deletePolicy(ctx context.Context, tx pgx.Tx, in vfolder.MountPolicyInput) (vfolder.MountPolicy, error) {
	r, found, err := db.Optional(s.q.DeleteMountPolicy(ctx, tx, sqlgen.DeleteMountPolicyParams{VfolderID: in.VFolderID, UserID: in.UserID}))
	switch {
	case err != nil:
		return vfolder.MountPolicy{}, db.TranslateError(err, vfolder.Type(), errcode.Purge)
	case !found:
		return vfolder.MountPolicy{}, vfolder.ErrMountPolicyMissing()
	}
	return policyOf(r), nil
}

// checkPolicyRules applies the rules of who sets which policy on whom. The level of the acting
// user is the mount permission the vfolder gives the user.
func (s *Store) checkPolicyRules(ctx context.Context, tx pgx.Tx, in vfolder.MountPolicyInput, actor requestctx.ActorUser) error {
	proj, err := s.q.ProjectOfVFolder(ctx, tx, in.VFolderID)
	if err != nil {
		return db.TranslateError(err, vfolder.Type(), errcode.Update)
	}
	personal := proj.Type == projectTypePersonal
	owner := personal && proj.CreatorID != nil && *proj.CreatorID == in.UserID
	switch {
	case owner:
		return vfolder.ErrMountPolicyOwner()
	case in.UserID == actor.ID && actor.Role != rbac.Superadmin:
		return vfolder.ErrMountPolicySelf()
	case actor.Role == rbac.Superadmin || in.Permission == "":
		return nil
	}
	cur, err := s.readOne(ctx, tx, in.VFolderID)
	if err != nil {
		return err
	}
	if in.Permission.Rank() <= cur.MountPermission.Rank() {
		return nil
	}
	if personal && proj.CreatorID != nil && *proj.CreatorID == actor.ID {
		return nil
	}
	governed, err := s.reader.Governed(ctx, tx, actor, rbacstore.ScopeQuery{Type: vfolder.Type(), Scopes: []entity.RuntimeID{proj.ID.Runtime()}})
	if err != nil {
		return err
	}
	if !governed[proj.ID.Runtime()].Covers(rbac.PermissionUpdate) {
		return vfolder.ErrMountPolicyRaise()
	}
	return nil
}

// readOne reads a vfolder with the values of the acting user.
func (s *Store) readOne(ctx context.Context, tx pgx.Tx, id entity.VFolderID) (vfolder.VFolder, error) {
	return s.rows.Read(ctx, tx, id, errcode.Update)
}

func policyOf(r sqlgen.VfolderUserMountPolicy) vfolder.MountPolicy {
	return vfolder.MountPolicy{
		VFolderID:  r.VfolderID,
		UserID:     r.UserID,
		Permission: vfolder.MountPermission(r.Permission),
		CreatedAt:  r.CreatedAt.Time,
		UpdatedAt:  r.UpdatedAt.Time,
	}
}

// ListMountPolicies returns one page of the mount policies of a vfolder, oldest first. The gate
// is the READ of the vfolder.
func (s *Store) ListMountPolicies(ctx context.Context, id entity.VFolderID, page query.Page) (query.Result[vfolder.MountPolicy], error) {
	if err := page.Validate(); err != nil {
		return query.Result[vfolder.MountPolicy]{}, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, policyList{s: s, id: id, page: page})
}

type policyList struct {
	s    *Store
	id   entity.VFolderID
	page query.Page
}

func (r policyList) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: vfolder.GetOperation(), ID: r.id.Runtime()}
}

func (policyList) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r policyList) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[vfolder.MountPolicy], error) {
	limit, offset := query.DefaultLimit, 0
	if r.page.Limit != nil {
		limit = *r.page.Limit
	}
	if r.page.Offset != nil {
		offset = *r.page.Offset
	}
	rows, err := r.s.q.ListMountPolicies(ctx, tx, sqlgen.ListMountPoliciesParams{VfolderID: r.id, Lim: int32(min(limit, math.MaxInt32)), Off: int32(min(offset, math.MaxInt32))})
	if err != nil {
		return query.Result[vfolder.MountPolicy]{}, db.TranslateError(err, vfolder.Type(), errcode.Read)
	}
	out := query.Result[vfolder.MountPolicy]{Items: make([]vfolder.MountPolicy, 0, len(rows))}
	for _, row := range rows {
		out.Total = int(row.Total)
		out.Items = append(out.Items, vfolder.MountPolicy{
			VFolderID: row.VfolderID, UserID: row.UserID, Permission: vfolder.MountPermission(row.Permission),
			CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		})
	}
	out.HasNext, out.HasPrevious = offset+len(rows) < out.Total, offset > 0
	return out, nil
}
