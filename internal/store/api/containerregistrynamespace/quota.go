package namespacestore

import (
	"context"
	"encoding/json"
	"fmt"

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

// QuotaTarget decides the read of the quota of the namespace and returns the registry
// namespace the call reaches. The gate is the READ of the entity type as a whole: a
// superadmin and a monitor pass. A type with no quota is a conflict. It makes no call to
// the registry and records no audit entry.
func (s *Store) QuotaTarget(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Target, error) {
	return pipeline.Read(ctx, s.std.Pipeline, quotaRead{s: s, id: id, op: registrynamespace.GetQuotaOperation()})
}

// ChangeQuota decides the change of the quota of the namespace, records it in the audit log
// with the change as its detail and returns the registry namespace the call reaches. The gate
// is the UPDATE of the entity type as a whole: a superadmin passes. A type with no quota, and
// a namespace whose purge is requested or under way, are a conflict. It makes no call to the
// registry: the caller makes it after the transaction commits.
func (s *Store) ChangeQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID, change registrynamespace.QuotaChange) (registryclient.Target, error) {
	return pipeline.Write(ctx, s.std.Pipeline, quotaWrite{quotaRead: quotaRead{s: s, id: id, op: registrynamespace.UpdateQuotaOperation(), writes: true}, change: change})
}

// quotaRead is the read of the quota operations: the gate, then the target the registry call
// needs.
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
	login, err := r.s.login(ctx, tx, r.id)
	if err != nil {
		return registryclient.Target{}, err
	}
	return registryclient.Target{
		Type: got.Type, URL: got.Url, SSLVerify: got.SslVerify, Namespace: got.Namespace,
		ServerSettings: serverSettings, NamespaceSettings: nsSettings, Credential: login,
	}, nil
}

// login reads the login of the namespace: the credential that reaches it and serves its
// server, else the oldest that serves the server. A namespace no credential serves has none.
func (s *Store) login(ctx context.Context, tx pgx.Tx, id entity.ContainerRegistryNamespaceID) (registryclient.Credential, error) {
	got, found, err := db.Optional(s.q.GetNamespaceLogin(ctx, tx, id))
	if err != nil {
		return registryclient.Credential{}, db.TranslateError(err, registrynamespace.Type(), errcode.Read)
	}
	if !found {
		return registryclient.Credential{}, nil
	}
	secretJSON, err := s.secrets.Decrypt(ctx, got.Secret)
	if err != nil {
		return registryclient.Credential{}, fmt.Errorf("decrypt the credential of the namespace %s: %w", id, err)
	}
	c, err := registryclient.NewCredential(got.Type, got.Settings, json.RawMessage(secretJSON))
	if err != nil {
		return registryclient.Credential{}, fmt.Errorf("the credential of the namespace %s: %w", id, err)
	}
	return c, nil
}

// quotaWrite is the write of ChangeQuota: it reads the target as quotaRead does, and the audit
// entry names the namespace and the change.
type quotaWrite struct {
	quotaRead
	change registrynamespace.QuotaChange
}

func (w quotaWrite) Write(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (registryclient.Target, error) {
	return w.Read(ctx, tx, g)
}

func (w quotaWrite) AuditTargets(registryclient.Target) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

func (w quotaWrite) AuditDetail() string { return w.change.AuditDetail() }
