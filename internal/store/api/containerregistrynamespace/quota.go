package namespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// MinQuotaBytes is the least limit a quota takes.
const MinQuotaBytes = 1

// GetQuota reads the storage quota of the namespace from the registry. The gate is the READ of
// the entity type as a whole: a superadmin and a monitor pass. A type with no quota is a
// conflict. The registry is called after the transaction ends.
func (s *Store) GetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error) {
	op := registrynamespace.GetQuotaOperation()
	target, err := pipeline.Read(ctx, s.std.Pipeline, quotaRead{s: s, id: id, op: op})
	if err != nil {
		return registryclient.Quota{}, err
	}
	q, err := s.registry.Quota(ctx, target)
	if err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(op.CodeOperation, err.Error())
	}
	return q, nil
}

// SetQuota sets the storage quota of the namespace in the registry to limitBytes, at least 1,
// and returns it. The gate is the UPDATE of the entity type as a whole: a superadmin passes. A
// namespace whose purge is requested or under way is a conflict.
func (s *Store) SetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID, limitBytes int64) (registryclient.Quota, error) {
	op := registrynamespace.UpdateQuotaOperation()
	if limitBytes < MinQuotaBytes {
		return registryclient.Quota{}, errcode.NewEntity(registrynamespace.Type(), op.CodeOperation, errcode.InvalidInput).WithMsg("limit_bytes must be at least 1")
	}
	target, err := pipeline.Read(ctx, s.std.Pipeline, quotaRead{s: s, id: id, op: op, writes: true})
	if err != nil {
		return registryclient.Quota{}, err
	}
	if err := s.registry.SetQuota(ctx, target, limitBytes); err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(op.CodeOperation, err.Error())
	}
	return registryclient.Quota{LimitBytes: &limitBytes}, nil
}

// DeleteQuota removes the storage quota of the namespace in the registry and returns a quota
// with no limit. The gate and the failures are those of SetQuota.
func (s *Store) DeleteQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error) {
	op := registrynamespace.UpdateQuotaOperation()
	target, err := pipeline.Read(ctx, s.std.Pipeline, quotaRead{s: s, id: id, op: op, writes: true})
	if err != nil {
		return registryclient.Quota{}, err
	}
	if err := s.registry.DeleteQuota(ctx, target); err != nil {
		return registryclient.Quota{}, registrynamespace.QuotaFailed(op.CodeOperation, err.Error())
	}
	return registryclient.Quota{}, nil
}

// quotaRead is the read of the three quota operations: the gate, then the target the registry
// call needs. The call runs after it returns.
type quotaRead struct {
	s      *Store
	id     entity.ContainerRegistryNamespaceID
	op     rbac.GlobalOp
	writes bool
}

func (r quotaRead) Requirement() rbac.Requirement { return rbac.GlobalRequirement{Op: r.op} }

func (quotaRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r quotaRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registryclient.Target, error) {
	code := r.op.CodeOperation
	got, found, err := db.Optional(r.s.q.GetContainerRegistryNamespaceTarget(ctx, tx, r.id))
	if err != nil {
		return registryclient.Target{}, db.TranslateError(err, registrynamespace.Type(), code)
	}
	if !found {
		return registryclient.Target{}, errcode.NewEntity(registrynamespace.Type(), code, errcode.NotFound)
	}
	if !registrynamespace.SupportsQuota(got.Type) {
		return registryclient.Target{}, registrynamespace.NoQuota(code, got.Type)
	}
	if r.writes {
		if err := registrynamespace.CheckUpdatable(lifecycle.State(got.NamespaceState), lifecycle.DesiredState(got.NamespaceDesiredState)); err != nil {
			return registryclient.Target{}, err
		}
	}
	nsSettings, err := entityext.NewSettings(got.NamespaceSettings)
	if err != nil {
		return registryclient.Target{}, err
	}
	serverSettings, err := entityext.NewSettings(got.ServerSettings)
	if err != nil {
		return registryclient.Target{}, err
	}
	return registryclient.Target{
		Type: got.Type, URL: got.Url, SSLVerify: got.SslVerify, Namespace: got.Namespace,
		ServerSettings: serverSettings, NamespaceSettings: nsSettings,
	}, nil
}
