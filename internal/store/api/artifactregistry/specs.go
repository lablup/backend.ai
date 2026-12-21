package artifactregistrystore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/artifactregistry/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// credentialCheck is the credential a write names for a registry of the type typ.
type credentialCheck struct {
	op  errcode.Operation
	typ string
	id  *entity.CredentialID
}

// checkCredential checks a credential a write names against the entity extension of the
// registry type: the credential type is one the entity extension takes. The READ of the
// credential is a reference of the write.
func (s *Store) checkCredential(ctx context.Context, tx pgx.Tx, c credentialCheck) error {
	op, typ, id := c.op, c.typ, c.id
	ext, ok := s.exts.Get(entityext.Name(typ))
	if !ok {
		return invalidInput(op, fmt.Sprintf("unknown artifact registry type %q", typ))
	}
	if id == nil {
		return artifactregistry.CheckCredential(op, typ, ext.Spec, nil)
	}
	cred, err := s.q.GetCredentialType(ctx, tx, *id)
	if err != nil {
		return db.TranslateError(err, entity.CredentialKind{}.Type(), op)
	}
	if err := credential.CheckCredentialLinkable(op, lifecycle.State(cred.State), lifecycle.DesiredState(cred.DesiredState.String)); err != nil {
		return err
	}
	return artifactregistry.CheckCredential(op, typ, ext.Spec, &cred.Type)
}

// createSpec is the row.EntityCreator of a registry: the row, the node and the global scope
// that owns and governs it.
type createSpec struct {
	q      *sqlgen.Queries
	in     artifactregistry.CreateInput
	global entity.RuntimeID
	checks []row.Precondition
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (artifactregistry.Registry, error) {
	created, err := c.q.CreateArtifactRegistry(ctx, tx, sqlgen.CreateArtifactRegistryParams{
		Name:         c.in.Name,
		Url:          c.in.URL,
		Type:         c.in.Type,
		Settings:     c.in.Settings.JSON(),
		CredentialID: c.in.CredentialID,
	})
	if err != nil {
		return artifactregistry.Registry{}, db.TranslateError(err, artifactregistry.Type(), errcode.Create)
	}
	return toRegistry(created)
}

func (createSpec) Target(v artifactregistry.Registry) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(artifactregistry.Registry) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (c createSpec) Preconditions() []row.Precondition { return c.checks }

// updateSpec is the row.Updater of the fields a user edits. The type does not change. A new
// settings is checked against the type of the registry, and a credential against the type
// and the READ of the acting user.
type updateSpec struct {
	s  *Store
	id entity.ArtifactRegistryID
	in artifactregistry.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[artifactregistry.Registry], error) {
	cur, found, err := db.Optional(u.s.q.LockArtifactRegistry(ctx, tx, u.id))
	if err != nil {
		return row.Updated[artifactregistry.Registry]{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[artifactregistry.Registry]{}, nil
	}
	p := sqlgen.UpdateArtifactRegistryParams{ID: u.id}
	if v, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.URL.Get(); ok {
		p.Url = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.Settings.Get(); ok {
		checked, err := u.s.exts.Validate(errcode.Update, entityext.Name(cur.Type), v.JSON(), nil)
		if err != nil {
			return row.Updated[artifactregistry.Registry]{}, err
		}
		p.Settings = checked.JSON()
	}
	r, err := u.s.q.UpdateArtifactRegistry(ctx, tx, p)
	if err != nil {
		return row.Updated[artifactregistry.Registry]{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
	}
	if !u.in.CredentialID.IsOmitted() {
		var ptr *entity.CredentialID
		if cred, ok := u.in.CredentialID.Get(); ok {
			ptr = &cred
		}
		if err := u.s.checkCredential(ctx, tx, credentialCheck{op: errcode.Update, typ: cur.Type, id: ptr}); err != nil {
			return row.Updated[artifactregistry.Registry]{}, err
		}
		r, err = u.s.q.SetArtifactRegistryCredential(ctx, tx, sqlgen.SetArtifactRegistryCredentialParams{ID: u.id, CredentialID: ptr})
		if err != nil {
			return row.Updated[artifactregistry.Registry]{}, db.TranslateError(err, artifactregistry.Type(), errcode.Update)
		}
	}
	v, err := toRegistry(r)
	if err != nil {
		return row.Updated[artifactregistry.Registry]{}, err
	}
	return row.Updated[artifactregistry.Registry]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a registry. The RESTRICT foreign key of artifacts.registry_id
// refuses a registry that has artifacts: db.TranslateError maps it to a conflict. Its scans
// go with it.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ArtifactRegistryID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteArtifactRegistry(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, artifactregistry.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }

func invalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(artifactregistry.Type(), op, errcode.InvalidInput).WithMsg(msg)
}
