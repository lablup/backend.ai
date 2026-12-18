package artifactstoragestore

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/artifactstorage/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// credentialRef is the credential a storage of the type refers to.
type credentialRef struct {
	typ entityext.Name
	id  entity.CredentialID
}

// checkCredential checks that the credential of a storage of the type exists and is of a type
// the entity extension takes. The share lock keeps the credential while the storage is written.
func (s *Store) checkCredential(ctx context.Context, tx pgx.Tx, op errcode.Operation, ref credentialRef) error {
	e, ok := s.registry.Get(ref.typ)
	if !ok {
		return invalid(op, "unknown artifact storage type")
	}
	credType, found, err := db.Optional(s.q.ShareCredentialType(ctx, tx, ref.id))
	if err != nil {
		return db.TranslateError(err, artifactstorage.Type(), op)
	}
	if !found {
		return artifactstorage.CredentialMissing(op)
	}
	if !e.Spec.TakesCredential(credType) {
		return invalid(op, "a storage of this type does not take a credential of the type "+credType)
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(artifactstorage.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// createSpec is the row.EntityCreator of a storage: the row, the node and the global scope
// that owns and governs it. The settings are the validated ones.
type createSpec struct {
	q        *sqlgen.Queries
	in       artifactstorage.CreateInput
	settings entityext.Settings
	global   entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (artifactstorage.Storage, error) {
	if c.in.IsDefault {
		if err := c.q.ClearDefaultArtifactStorage(ctx, tx, entity.ArtifactStorageID{}); err != nil {
			return artifactstorage.Storage{}, db.TranslateError(err, artifactstorage.Type(), errcode.Create)
		}
	}
	created, err := c.q.CreateArtifactStorage(ctx, tx, sqlgen.CreateArtifactStorageParams{
		Name:             c.in.Name,
		Type:             c.in.Type,
		Settings:         c.settings.JSON(),
		StorageProxyName: c.in.StorageProxyName,
		CredentialID:     c.in.CredentialID,
		IsDefault:        c.in.IsDefault,
	})
	if err != nil {
		return artifactstorage.Storage{}, db.TranslateError(err, artifactstorage.Type(), errcode.Create)
	}
	return toStorage(created)
}

func (createSpec) Target(v artifactstorage.Storage) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(artifactstorage.Storage) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. The row lock serializes the
// updates of one storage, so the type the settings and the credential are checked against is
// the type the statement writes.
type updateSpec struct {
	s  *Store
	id entity.ArtifactStorageID
	in artifactstorage.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[artifactstorage.Storage], error) {
	s := u.s
	cur, found, err := db.Optional(s.q.LockArtifactStorage(ctx, tx, u.id))
	if err != nil {
		return row.Updated[artifactstorage.Storage]{}, db.TranslateError(err, artifactstorage.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[artifactstorage.Storage]{}, nil
	}
	p := sqlgen.UpdateArtifactStorageParams{ID: u.id, ClearCredential: u.in.CredentialID.IsNull()}
	if v, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.StorageProxyName.Get(); ok {
		p.StorageProxyName = pgtype.Text{String: v, Valid: true}
	}
	typ := entityext.Name(cur.Type)
	if raw, ok := u.in.Settings.Get(); ok {
		settings, err := s.registry.Validate(errcode.Update, typ, json.RawMessage(raw), nil)
		if err != nil {
			return row.Updated[artifactstorage.Storage]{}, err
		}
		p.Settings = settings.JSON()
	}
	if id, ok := u.in.CredentialID.Get(); ok {
		if err := s.checkCredential(ctx, tx, errcode.Update, credentialRef{typ: typ, id: id}); err != nil {
			return row.Updated[artifactstorage.Storage]{}, err
		}
		p.CredentialID = &id
	}
	if v, ok := u.in.IsDefault.Get(); ok {
		p.IsDefault = pgtype.Bool{Bool: v, Valid: true}
		if v {
			if err := s.q.ClearDefaultArtifactStorage(ctx, tx, u.id); err != nil {
				return row.Updated[artifactstorage.Storage]{}, db.TranslateError(err, artifactstorage.Type(), errcode.Update)
			}
		}
	}
	r, err := s.q.UpdateArtifactStorage(ctx, tx, p)
	if err != nil {
		return row.Updated[artifactstorage.Storage]{}, db.TranslateError(err, artifactstorage.Type(), errcode.Update)
	}
	v, err := toStorage(r)
	if err != nil {
		return row.Updated[artifactstorage.Storage]{}, err
	}
	return row.Updated[artifactstorage.Storage]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a storage. A namespace that names the storage is a conflict;
// the foreign key stays as the guard of a namespace that is added after the check.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ArtifactStorageID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeArtifactStorage(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, artifactstorage.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{hasNamespaces(p)} }

// hasNamespaces holds while a namespace names the storage.
type hasNamespaces struct {
	q  *sqlgen.Queries
	id entity.ArtifactStorageID
}

func (c hasNamespaces) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	has, err := c.q.ArtifactStorageHasNamespaces(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, artifactstorage.Type(), errcode.Purge)
	}
	return has, nil
}

func (hasNamespaces) Err() error { return artifactstorage.HasNamespaces() }
