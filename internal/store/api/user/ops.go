package userstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a user in a domain: the row, the node, the preset roles, then the steps of
// afterCreate. The gate is the CREATE of the user type in the domain. A password is hashed
// with the Hasher; a create with no password stores NULL. A policy, a profile or the
// container account is set by a superadmin only, and so is a role superadmin or monitor; a
// policy left out is the default policy of its kind. The email ownership is verified when a
// superadmin creates the user and not verified when any other administrator does; only a
// superadmin sets it (`emailOwnershipVerified`), any other user gets 403.
func (s *Store) Create(ctx context.Context, in user.CreateInput) (user.User, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// PartialBulkCreate runs Create for each item, each in its own transaction, so each item is
// gated in its own domain. An item that fails is in Failed with its index and does not undo the
// others. The request takes 1 to user.MaxBulkItems items.
func (s *Store) PartialBulkCreate(ctx context.Context, items []user.CreateInput) (query.Partial[int, user.User], error) {
	if len(items) == 0 || len(items) > user.MaxBulkItems {
		return query.Partial[int, user.User]{}, errcode.NewEntity(user.Type(), errcode.Create, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("a bulk create takes from 1 to %d items", user.MaxBulkItems))
	}
	var out query.Partial[int, user.User]
	for i, in := range items {
		created, err := s.Create(ctx, in)
		if err != nil {
			out.Failed = append(out.Failed, query.Failure[int]{ID: i, Err: err})
			continue
		}
		out.Successes = append(out.Successes, created)
	}
	return out, nil
}

// createWrite is the write of Create. The audit entry names the user it made.
type createWrite struct {
	s  *Store
	in user.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: user.CreateOperation(), Scopes: []entity.RuntimeID{w.in.DomainID.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (user.User, error) {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return user.User{}, errcode.NewEntity(user.Type(), errcode.Create, errcode.Unauthorized)
	}
	if err := user.CheckOwnershipAccess(errcode.Create, acting.Role, w.in.EmailOwnershipVerified != nil); err != nil {
		return user.User{}, err
	}
	if w.in.EmailOwnershipVerified == nil {
		v := user.EmailOwnershipOnCreate(acting.Role)
		w.in.EmailOwnershipVerified = &v
	}
	w.in = w.in.WithDefaults()
	if err := w.in.Validate(); err != nil {
		return user.User{}, err
	}
	if err := user.CheckPolicyAccess(errcode.Create, acting.Role, w.in.SetsPolicy()); err != nil {
		return user.User{}, err
	}
	if err := user.CheckRoleChange(acting.Role == rbac.Superadmin, user.RoleUser, user.UpdateInput{Role: patch.Set(*w.in.Role)}); err != nil {
		return user.User{}, err
	}
	hash, err := w.s.hash(w.in.Password, errcode.Create)
	if err != nil {
		return user.User{}, err
	}
	spec := newCreateSpec(w.s, w.in, hash)
	if err := checkPreconditions(ctx, tx, spec.Preconditions()); err != nil {
		return user.User{}, err
	}
	u, err := row.CreateWithRoles(ctx, w.s.graph, tx, spec)
	if err != nil {
		return user.User{}, err
	}
	if err := w.s.afterCreate(ctx, tx, u, w.in.ProjectIDs); err != nil {
		return user.User{}, err
	}
	return u, nil
}

func (createWrite) AuditTargets(u user.User) []entity.RuntimeID {
	return []entity.RuntimeID{u.ID.Runtime()}
}

// hash returns the hash of a password, or nil for no password.
func (s *Store) hash(plain *string, op errcode.Operation) (*string, error) {
	if plain == nil {
		return nil, nil
	}
	h, err := s.hasher.Hash(*plain)
	if err != nil {
		return nil, errcode.NewEntity(user.Type(), op, errcode.Internal).Wrap(err)
	}
	return &h, nil
}

// Get returns a user whatever its desired state is, read from the primary.
func (s *Store) Get(ctx context.Context, id entity.UserID) (user.User, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each user of ids. A user the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, user.User], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields an administrator edits; a policy or a profile only by a
// superadmin. A user whose purge is requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.UserID, in user.UpdateInput) (user.User, error) {
	return standard.Update(ctx, s.std, s.rows, user.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each user of items. An item that fails is in Failed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []user.UpdateItem) (query.Partial[entity.UserID, user.User], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. A personal user is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.UserID) (user.User, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready in a ready domain.
func (s *Store) Restore(ctx context.Context, id entity.UserID) (user.User, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// Purge requests the permanent deletion: desired_state becomes purged on a soft deleted
// user. A personal user that has an owner is a conflict. After the commit of a request
// that changed desired_state, it tells the wake-up that the user reconciler has work.
func (s *Store) Purge(ctx context.Context, id entity.UserID) (user.User, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete requests the soft delete of each user of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, user.User], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore requests the restore of each user of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, user.User], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// PartialBulkPurge requests the permanent deletion of each user of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, user.User], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}

// checkPreconditions returns the error of the first precondition the create violates.
func checkPreconditions(ctx context.Context, tx pgx.Tx, pre []row.Precondition) error {
	for _, c := range pre {
		violated, err := c.Violated(ctx, tx)
		if err != nil {
			return err
		}
		if violated {
			return c.Err()
		}
	}
	return nil
}
