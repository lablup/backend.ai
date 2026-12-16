package sshkeystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/sshkey/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func requestUser(ctx context.Context) (entity.UserID, bool) {
	u, ok := requestctx.ActingUser(ctx)
	return u.ID, ok
}

func noActor(op errcode.Operation) error {
	return errcode.NewEntity(sshkey.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
}

// Create registers a public key of a user. The gate is the UPDATE of the user. The first key of
// a user becomes its default. A user that is not ready is a conflict.
func (s *Store) Create(ctx context.Context, in sshkey.CreateInput) (sshkey.SSHKey, error) {
	line, err := in.Validate()
	if err != nil {
		return sshkey.SSHKey{}, err
	}
	in.PublicKey = line
	return pipeline.Write(ctx, s.env, createWrite{s: s, in: in})
}

// CreateMy registers a public key of the acting user.
func (s *Store) CreateMy(ctx context.Context, publicKey string) (sshkey.SSHKey, error) {
	u, ok := requestUser(ctx)
	if !ok {
		return sshkey.SSHKey{}, noActor(errcode.Create)
	}
	return s.Create(ctx, sshkey.CreateInput{UserID: u, PublicKey: publicKey})
}

type createWrite struct {
	s  *Store
	in sshkey.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: sshkey.CreateOperation(), ID: w.in.UserID.Runtime()}
}

func (createWrite) AuditDetail() string { return "ssh key" }

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sshkey.SSHKey, error) {
	if err := w.s.userReady(ctx, tx, w.in.UserID, errcode.Create); err != nil {
		return sshkey.SSHKey{}, err
	}
	got, err := w.s.q.CreateSSHKey(ctx, tx, sqlgen.CreateSSHKeyParams{UserID: w.in.UserID, PublicKey: w.in.PublicKey})
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Create)
	}
	return keyOf(got), nil
}

// Update makes a key the default of its user and clears the previous default in the same
// transaction. A key that is the default already is returned as it is. The gate is the UPDATE
// of the user. Two requests that collide on the default of a user answer a conflict.
func (s *Store) Update(ctx context.Context, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	return pipeline.Write(ctx, s.env, updateWrite{s: s, id: id})
}

type updateWrite struct {
	s  *Store
	id entity.SSHKeyID
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: sshkey.UpdateOperation()}
}

func (w updateWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerIn(ctx, tx, w.id, errcode.Update)
}

func (w updateWrite) AuditDetail() string { return "ssh key " + w.id.String() }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sshkey.SSHKey, error) {
	cur, err := w.s.q.LockSSHKey(ctx, tx, w.id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Update)
	}
	if err := w.s.userReady(ctx, tx, cur.UserID, errcode.Update); err != nil {
		return sshkey.SSHKey{}, err
	}
	if cur.IsDefault {
		return keyOf(sqlgen.CreateSSHKeyRow(cur)), nil
	}
	if _, err := w.s.q.ClearDefaultSSHKey(ctx, tx, sqlgen.ClearDefaultSSHKeyParams{UserID: cur.UserID, ID: cur.ID}); err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Update)
	}
	got, err := w.s.q.SetDefaultSSHKey(ctx, tx, w.id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Update)
	}
	return keyOf(sqlgen.CreateSSHKeyRow(got)), nil
}

// Purge deletes a key and returns it as it was. The default key can be deleted, and no other
// key becomes the default. The gate is the UPDATE of its user.
func (s *Store) Purge(ctx context.Context, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id})
}

type purgeWrite struct {
	s  *Store
	id entity.SSHKeyID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: sshkey.PurgeOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerIn(ctx, tx, w.id, errcode.Purge)
}

// AuditDetail names the key. A bulk purge has no detail: its entries name the users.
func (w purgeWrite) AuditDetail() string { return "ssh key " + w.id.String() }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sshkey.SSHKey, error) {
	return w.s.purge(ctx, tx, w.id)
}

// purge deletes the key and returns it as it was, or NotFound.
func (s *Store) purge(ctx context.Context, tx pgx.Tx, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	cur, err := s.q.LockSSHKey(ctx, tx, id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Purge)
	}
	if err := s.userReady(ctx, tx, cur.UserID, errcode.Purge); err != nil {
		return sshkey.SSHKey{}, err
	}
	n, err := s.q.PurgeSSHKey(ctx, tx, id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Purge)
	}
	if n == 0 {
		return sshkey.SSHKey{}, errcode.NewEntity(sshkey.Type(), errcode.Purge, errcode.NotFound)
	}
	return keyOf(sqlgen.CreateSSHKeyRow(cur)), nil
}

// PartialBulkPurge deletes each key of ids. A key that fails is in Failed and does not undo
// the others. The gate is the UPDATE of the user of each key.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.SSHKeyID) (query.Partial[entity.SSHKeyID, sshkey.SSHKey], error) {
	if err := sshkey.ValidateBulkIDs(ids); err != nil {
		return query.Partial[entity.SSHKeyID, sshkey.SSHKey]{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, bulkPurgeWrite{s: s, ids: ids})
}

type bulkPurgeWrite struct {
	s   *Store
	ids []entity.SSHKeyID
}

func (bulkPurgeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: sshkey.BulkPurgeOperation(), Kind: rbac.BulkFieldOwners}
}

func (w bulkPurgeWrite) Items() []entity.SSHKeyID { return w.ids }

// Targets is not called: the users are read by FieldOwners.
func (bulkPurgeWrite) Targets(entity.SSHKeyID) []entity.RuntimeID { return nil }

func (w bulkPurgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.SSHKeyID) ([]entity.RuntimeID, error) {
	return w.s.ownersIn(ctx, tx, ids, errcode.Purge)
}

func (w bulkPurgeWrite) Write(ctx context.Context, tx pgx.Tx, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	return w.s.purge(ctx, tx, id)
}
