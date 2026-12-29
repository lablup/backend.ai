package ingressstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an ingress with its permission graph node in the global scope. The gate is the
// global CREATE with the READ of the ingress group and the execution environment. The kind must
// be an enabled entity extension. An ingress group or an execution environment that does not
// exist, and a Gateway outside the namespace of the environment, are invalid inputs. A second
// ingress of the group on the environment, or of the Gateway, is a conflict.
func (s *Store) Create(ctx context.Context, in ingress.CreateInput) (ingress.Ingress, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the ingress it made.
type createWrite struct {
	s  *Store
	in ingress.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingress.CreateOperation()}
}

// References is the READ of the ingress group and of the execution environment the create names.
func (w createWrite) References() []rbac.Requirement {
	return []rbac.Requirement{
		rbac.SingleRequirement{Op: ingress.GroupReadOperation(), ID: w.in.IngressGroupID.Runtime()},
		rbac.SingleRequirement{Op: ingress.ClusterReadOperation(), ID: w.in.ExecutionEnvironmentID.Runtime()},
	}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingress.Ingress, error) {
	name, err := entityext.ParseName(w.in.Kind)
	if err != nil {
		return ingress.Ingress{}, err
	}
	if err := w.s.registry.CheckChange(nil, name, false); err != nil {
		return ingress.Ingress{}, err
	}
	raw := w.in.Settings
	if raw == nil {
		raw = []byte(`{}`)
	}
	settings, err := w.s.registry.Validate(errcode.Create, name, raw, nil)
	if err != nil {
		return ingress.Ingress{}, err
	}
	if err := w.in.Validate(); err != nil {
		return ingress.Ingress{}, err
	}
	if err := w.checkCluster(ctx, tx); err != nil {
		return ingress.Ingress{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, settings: settings})
}

// checkCluster locks the execution environment until the end of the transaction and checks the
// input against it.
func (w createWrite) checkCluster(ctx context.Context, tx pgx.Tx) error {
	got, found, err := db.Optional(w.s.q.LockIngressCluster(ctx, tx, w.in.ExecutionEnvironmentID))
	if err != nil {
		return db.TranslateError(err, ingress.Type(), errcode.Create)
	}
	if !found {
		return ingress.MissingCluster()
	}
	return w.in.CheckCluster(ingress.Cluster{
		Kubernetes: executionenvironment.Kind(got.Kind) == executionenvironment.KindKubernetes,
		Namespace:  got.Namespace.String,
	})
}

func (createWrite) AuditTargets(v ingress.Ingress) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an ingress, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id ingressid.IngressID) (ingress.Ingress, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each ingress of ids. One the acting user cannot read or that does not exist is
// in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []ingressid.IngressID) (query.Partial[ingressid.IngressID, ingress.Ingress], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}
