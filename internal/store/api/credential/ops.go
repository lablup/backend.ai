package credentialstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a credential with its permission graph node. With a scope the gate is the
// CREATE in that scope and the scope owns and governs the credential; without one the gate
// is the global create and the global scope owns it. A scope that is not ready is a conflict.
// The secret is stored encrypted.
func (s *Store) Create(ctx context.Context, in credential.CreateInput) (credential.Credential, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the credential it made.
type createWrite struct {
	s  *Store
	in credential.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	if w.in.Scope == nil {
		return rbac.GlobalRequirement{Op: credential.CreateGlobalOperation()}
	}
	return rbac.ScopeRequirement{Op: credential.CreateOperation(), Scopes: []entity.RuntimeID{w.in.Scope.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (credential.Credential, error) {
	kind, err := w.in.Validate()
	if err != nil {
		return credential.Credential{}, err
	}
	settings, err := kind.CheckSettings(errcode.Create, w.in.Settings)
	if err != nil {
		return credential.Credential{}, err
	}
	stored, err := w.s.secrets.Encrypt(ctx, string(w.in.Secret))
	if err != nil {
		return credential.Credential{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, settings: settings.JSON(), secret: stored})
}

func (createWrite) AuditTargets(v credential.Credential) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a credential whatever its desired state is, read from the primary. A read
// records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.CredentialID) (credential.Credential, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each credential of ids. One the acting user cannot read or that does not exist
// is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.CredentialID) (query.Partial[entity.CredentialID, credential.Credential], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays, and a secret that names some
// of its fields changes those only (null clears a field the kind allows to clear). The kind does
// not change. A credential whose purge is requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.CredentialID, in credential.UpdateInput) (credential.Credential, error) {
	return standard.Update(ctx, s.std, s.rows, credential.UpdateItem{ID: id, Input: in})
}

// Purge requests the permanent deletion of a credential. It sets desired_state to purged and
// does not wait for the worker; a repeated request returns the same credential.
func (s *Store) Purge(ctx context.Context, id entity.CredentialID) (credential.Credential, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkPurge requests the purge of each credential of ids. An item that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.CredentialID) (query.Partial[entity.CredentialID, credential.Credential], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}

// Types lists the credential kinds with the shape of their values. It needs no permission.
func (s *Store) Types(context.Context) ([]credential.TypeInfo, error) {
	return credential.TypeInfos()
}
