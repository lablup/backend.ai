package authproviderstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an instance with its group projects and its permission graph node in the global
// scope. The gate is the global CREATE. The slug and the kind must not be those of the built-in
// password instance, the kind must be an enabled entity extension, the settings and the secret
// must fit it, and the secret is stored encrypted.
func (s *Store) Create(ctx context.Context, in authprovider.CreateInput) (authprovider.Instance, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in.WithDefaults()})
}

// createWrite is the write of Create. The audit entry names the instance it made.
type createWrite struct {
	s  *Store
	in authprovider.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: authprovider.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (authprovider.Instance, error) {
	s, in := w.s, w.in
	if err := in.Validate(); err != nil {
		return authprovider.Instance{}, err
	}
	kind, err := entityext.ParseName(in.Kind)
	if err != nil {
		return authprovider.Instance{}, err
	}
	if err := s.kinds.CheckChange(nil, kind, in.Secret != nil); err != nil {
		return authprovider.Instance{}, err
	}
	secretJSON := in.Secret
	if secretJSON != nil {
		if secretJSON, err = authprovider.MergeSecret(errcode.Create, nil, in.Secret); err != nil {
			return authprovider.Instance{}, err
		}
	}
	settings, err := s.kinds.Validate(errcode.Create, kind, in.Settings, secretJSON)
	if err != nil {
		return authprovider.Instance{}, err
	}
	in.EmailDomains, err = authprovider.NormalizeEmailDomains(errcode.Create, in.EmailDomains)
	if err != nil {
		return authprovider.Instance{}, err
	}
	stored, err := s.encryptSecret(ctx, secretJSON)
	if err != nil {
		return authprovider.Instance{}, err
	}
	return row.Create(ctx, s.graph, tx, createSpec{s: s, in: in, settings: settings, secret: stored, plain: secretJSON})
}

func (createWrite) AuditTargets(v authprovider.Instance) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an instance, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.AuthProviderID) (authprovider.Instance, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each instance of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.AuthProviderID) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. The settings replace the old
// ones whole. A key of the secret that is sent replaces the key, one sent as null is removed and
// one left out stays. A list that is sent replaces the old list, and group_projects replaces
// the projects of the instance.
func (s *Store) Update(ctx context.Context, id entity.AuthProviderID, in authprovider.UpdateInput) (authprovider.Instance, error) {
	return standard.Update(ctx, s.std, s.rows, authprovider.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each instance of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []authprovider.UpdateItem) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes the row and its graph node in the request, and returns the row as it was. The
// built-in password instance and an instance that external accounts are linked to are a
// conflict.
func (s *Store) Purge(ctx context.Context, id entity.AuthProviderID) (authprovider.Instance, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each instance of ids. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.AuthProviderID) (query.Partial[entity.AuthProviderID, authprovider.Instance], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
