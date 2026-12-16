package credentialstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// credentialRows is the credentials table as the standard operations see it: standard.Lifetime
// and standard.Edit.
type credentialRows struct {
	s *Store
}

func (credentialRows) Type() entity.Type { return credential.Type() }

func (credentialRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               credential.GetOperation(),
		Update:            credential.UpdateOperation(),
		Purge:             credential.PurgeOperation(),
		BulkGet:           credential.BulkGetOperation(),
		PartialBulkUpdate: credential.PartialBulkUpdateOperation(),
		PartialBulkPurge:  credential.PartialBulkPurgeOperation(),
	}
}

func (credentialRows) ValidateIDs(op errcode.Operation, ids []entity.CredentialID) error {
	return credential.ValidateBulkIDs(op, ids)
}

func (r credentialRows) Read(ctx context.Context, tx pgx.Tx, id entity.CredentialID, op errcode.Operation) (credential.Credential, error) {
	got, err := r.s.q.GetCredential(ctx, tx, id)
	if err != nil {
		return credential.Credential{}, db.TranslateError(err, credential.Type(), op)
	}
	registry, err := r.s.registryOf(ctx, tx, id, op)
	if err != nil {
		return credential.Credential{}, err
	}
	return r.s.credentialOf(ctx, got, registry)
}

func (credentialRows) Updatable(cur credential.Credential) error {
	return credential.CheckUpdatable(cur.State, cur.DesiredState)
}

func (r credentialRows) UpdateRow(id entity.CredentialID, in credential.UpdateInput) row.Updater[credential.Credential] {
	return updateSpec{s: r.s, id: id, in: in}
}

// SoftDeleteRow is not used: a credential has no soft delete.
func (credentialRows) SoftDeleteRow(entity.CredentialID) row.Updater[credential.Credential] {
	return noLifetime{}
}

// RestoreRow is not used: a credential has no soft delete.
func (credentialRows) RestoreRow(entity.CredentialID) row.Updater[credential.Credential] {
	return noLifetime{}
}

// RequestPurgeRow asks the worker to delete a ready credential.
func (r credentialRows) RequestPurgeRow(id entity.CredentialID) row.PurgeRequester[credential.Credential] {
	return purgeRequestSpec{s: r.s, id: id}
}

// registryOf returns the server the credential serves, nil while it serves none.
func (s *Store) registryOf(ctx context.Context, tx pgx.Tx, id entity.CredentialID, op errcode.Operation) (*entity.ContainerRegistryID, error) {
	registry, found, err := db.Optional(s.q.GetCredentialLink(ctx, tx, id))
	if err != nil {
		return nil, db.TranslateError(err, credential.Type(), op)
	}
	if !found {
		return nil, nil
	}
	return &registry, nil
}
