// Package credentialservice checks a credential against the registry it serves. The store
// decides the check and holds the login, the registry client asks which namespaces the login
// reaches, and the store replaces the access relation with the answer. It imports
// internal/domain and reaches no database but through its Store.
package credentialservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// Store is what the service asks the database. The store of the credential implements it.
type Store interface {
	// CheckTarget decides the check and returns the server the credential serves with its login.
	CheckTarget(ctx context.Context, id entity.CredentialID) (registryclient.Target, error)
	// ReplaceAccess replaces the namespaces the credential reaches with the namespaces of its
	// server whose names are given, and returns the credential.
	ReplaceAccess(ctx context.Context, id entity.CredentialID, checked credential.Checked, names []string) (credential.Credential, error)
}

// Deps are the objects the service calls.
type Deps struct {
	Store Store
	// Registry asks the registry. Nil is registryclient.Unconfigured.
	Registry registryclient.Reacher
}

// Service runs the check of the credentials. Build it with New.
type Service struct {
	store    Store
	registry registryclient.Reacher
}

// New returns the Service.
func New(d Deps) (*Service, error) {
	if d.Store == nil {
		return nil, errors.New("credential service: Store is required")
	}
	registry := d.Registry
	if registry == nil {
		registry = registryclient.Unconfigured{}
	}
	return &Service{store: d.Store, registry: registry}, nil
}

// Check logs in to the registry the credential serves and replaces the namespaces the
// credential reaches with the namespaces of the server the registry named. A registry that
// cannot be reached, and one that refuses the credential, fail the check and leave the access
// relation as it was.
func (s *Service) Check(ctx context.Context, id entity.CredentialID) (credential.Credential, error) {
	target, err := s.store.CheckTarget(ctx, id)
	if err != nil {
		return credential.Credential{}, err
	}
	names, accepted, err := s.registry.Reach(ctx, target)
	if err != nil {
		return credential.Credential{}, credential.CheckFailed(err.Error())
	}
	if !accepted {
		return credential.Credential{}, credential.CheckRefused()
	}
	return s.store.ReplaceAccess(ctx, id, credential.Checked{Registry: target.Registry, UpdatedAt: target.CredentialUpdatedAt}, names)
}
