package namespaceservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// MinQuotaBytes is the least limit a quota takes.
const MinQuotaBytes = 1

// Store is what the service asks the database. The store of the namespace implements it.
type Store interface {
	// QuotaTarget decides the read of the quota and returns the registry namespace to call.
	QuotaTarget(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Target, error)
	// ChangeQuota decides the change of the quota, records it in the audit log with the change
	// as its detail and returns the
	// registry namespace to call.
	ChangeQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID, change registrynamespace.QuotaChange) (registryclient.Target, error)
}

// Deps are the objects the service calls.
type Deps struct {
	Store Store
	// Registry makes the quota calls. Nil is registryclient.Unconfigured.
	Registry registryclient.QuotaClient
}

// Service runs the quota of the namespaces. Build it with New.
type Service struct {
	store    Store
	registry registryclient.QuotaClient
}

// New returns the Service.
func New(d Deps) (*Service, error) {
	if d.Store == nil {
		return nil, errors.New("namespace service: Store is required")
	}
	registry := d.Registry
	if registry == nil {
		registry = registryclient.Unconfigured{}
	}
	return &Service{store: d.Store, registry: registry}, nil
}

// GetQuota reads the storage quota of the namespace from the registry.
func (s *Service) GetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error) {
	target, err := s.store.QuotaTarget(ctx, id)
	if err != nil {
		return registryclient.Quota{}, err
	}
	q, err := s.registry.Quota(ctx, target)
	if err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(registrynamespace.GetQuotaOperation().CodeOperation, err.Error())
	}
	return q, nil
}

// SetQuota sets the storage quota of the namespace in the registry to limitBytes, at least 1,
// and returns it.
func (s *Service) SetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID, limitBytes int64) (registryclient.Quota, error) {
	code := registrynamespace.UpdateQuotaOperation().CodeOperation
	if limitBytes < MinQuotaBytes {
		return registryclient.Quota{}, errcode.NewEntity(registrynamespace.Type(), code, errcode.InvalidInput).WithMsg("limit_bytes must be at least 1")
	}
	target, err := s.store.ChangeQuota(ctx, id, registrynamespace.QuotaChange{LimitBytes: limitBytes})
	if err != nil {
		return registryclient.Quota{}, err
	}
	if err := s.registry.SetQuota(ctx, target, limitBytes); err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(code, err.Error())
	}
	return registryclient.Quota{LimitBytes: &limitBytes}, nil
}

// DeleteQuota removes the storage quota of the namespace in the registry and returns a quota
// with no limit.
func (s *Service) DeleteQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error) {
	target, err := s.store.ChangeQuota(ctx, id, registrynamespace.QuotaChange{Delete: true})
	if err != nil {
		return registryclient.Quota{}, err
	}
	if err := s.registry.DeleteQuota(ctx, target); err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(registrynamespace.UpdateQuotaOperation().CodeOperation, err.Error())
	}
	return registryclient.Quota{}, nil
}
