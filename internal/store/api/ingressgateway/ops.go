package ingressgatewaystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgateway/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an ingress gateway with its permission graph node in its ingress gateway group. The
// gate is the global CREATE with the READ of the ingress gateway group and the execution environment. The
// ingresses that already use the group in the execution environment join the scope of the new
// ingress gateway. The kind must
// be an enabled entity extension. An ingress gateway group or an execution environment that does not
// exist, and a Gateway outside the namespace of the environment, are invalid inputs. A second
// ingress gateway of the group on the environment, or of the Gateway, is a conflict.
func (s *Store) Create(ctx context.Context, in ingressgateway.CreateInput) (ingressgateway.IngressGateway, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the ingress gateway it made.
type createWrite struct {
	s  *Store
	in ingressgateway.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingressgateway.CreateOperation()}
}

// References is the READ of the ingress gateway group and of the execution environment the create names.
func (w createWrite) References() []rbac.Requirement {
	return []rbac.Requirement{
		rbac.SingleRequirement{Op: ingressgateway.GroupReadOperation(), ID: w.in.IngressGatewayGroupID.Runtime()},
		rbac.SingleRequirement{Op: ingressgateway.ClusterReadOperation(), ID: w.in.ExecutionEnvironmentID.Runtime()},
	}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressgateway.IngressGateway, error) {
	name, err := entityext.ParseName(w.in.Kind)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if err := w.s.registry.CheckChange(nil, name, false); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	raw := w.in.Settings
	if raw == nil {
		raw = []byte(`{}`)
	}
	settings, err := w.s.registry.Validate(errcode.Create, name, raw, nil)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if err := w.in.Validate(); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	// The environment before the group: a claim holds the resource group while it waits for the
	// group, and a change of the environment holds it while it waits for the resource group.
	if err := w.checkCluster(ctx, tx); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if err := w.s.q.LockIngressGatewayGroupAgainstClaims(ctx, tx, w.in.IngressGatewayGroupID); err != nil {
		return ingressgateway.IngressGateway{}, db.TranslateError(err, ingressgateway.Type(), errcode.Create)
	}
	created, err := row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, settings: settings})
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	// The pend locks the frontends, so that the close of a previous address commits before the
	// ingresses are read, or waits and sees the ingress gateway.
	if err := w.s.pendFrontends(ctx, tx, created, errcode.Create); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	if err := w.s.takeIngresses(ctx, tx, created); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	return w.s.withAuth(ctx, tx, created, errcode.Create)
}

// checkCluster locks the execution environment until the end of the transaction and checks the
// input against it.
func (w createWrite) checkCluster(ctx context.Context, tx pgx.Tx) error {
	got, found, err := db.Optional(w.s.q.LockIngressGatewayCluster(ctx, tx, w.in.ExecutionEnvironmentID))
	if err != nil {
		return db.TranslateError(err, ingressgateway.Type(), errcode.Create)
	}
	if !found {
		return ingressgateway.MissingCluster()
	}
	return w.in.CheckCluster(ingressgateway.Cluster{
		Kubernetes: executionenvironment.Kind(got.Kind) == executionenvironment.KindKubernetes,
		Namespace:  got.Namespace.String,
	})
}

func (createWrite) AuditTargets(v ingressgateway.IngressGateway) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Update changes the fields given of the kind, the settings and the Gateway: a field left out
// stays. A change makes the ingress frontends of the group that run in the execution environment
// pending, except the releasing ones. An input that changes nothing reads the ingress gateway and writes
// nothing. A Gateway another ingress gateway of the cluster has is a conflict.
func (s *Store) Update(ctx context.Context, id ingressgatewayid.IngressGatewayID, in ingressgateway.UpdateInput) (ingressgateway.IngressGateway, error) {
	return standard.Update(ctx, s.std, s.rows, ingressgateway.UpdateItem{ID: id, Input: in})
}

// Purge deletes the ingress gateway and its graph node in the request, and returns the ingress gateway as it
// was. It is a conflict while an ingress frontend of the group runs in the execution
// environment.
func (s *Store) Purge(ctx context.Context, id ingressgatewayid.IngressGatewayID) (ingressgateway.IngressGateway, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// takeIngresses puts the ingresses that use v in its scope. The caller holds the lock of the
// group against claims.
func (s *Store) takeIngresses(ctx context.Context, tx pgx.Tx, v ingressgateway.IngressGateway) error {
	if v.Kind != ingressgateway.KindKubernetes {
		return nil
	}
	found, err := s.q.ListIngressesOfNewIngressGateway(ctx, tx, sqlgen.ListIngressesOfNewIngressGatewayParams{
		IngressGatewayGroupID: v.IngressGatewayGroupID, ExecutionEnvironmentID: v.ExecutionEnvironmentID.UUID(),
	})
	if err != nil {
		return db.TranslateError(err, ingressgateway.Type(), errcode.Create)
	}
	ids := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		ids[i] = entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: id}
	}
	return s.graph.AddMembers(ctx, tx, v.ID.Runtime(), ids)
}

// pendFrontends makes the ingress frontends that go through v wait for the worker.
func (s *Store) pendFrontends(ctx context.Context, tx pgx.Tx, v ingressgateway.IngressGateway, op errcode.Operation) error {
	err := s.q.PendIngressFrontends(ctx, tx, sqlgen.PendIngressFrontendsParams{
		IngressGatewayGroupID: v.IngressGatewayGroupID, ExecutionEnvironmentID: v.ExecutionEnvironmentID.UUID(),
	})
	if err != nil {
		return db.TranslateError(err, ingressgateway.Type(), op)
	}
	return nil
}

// Get returns an ingress gateway, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id ingressgatewayid.IngressGatewayID) (ingressgateway.IngressGateway, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each ingress gateway of ids. One the acting user cannot read or that does not exist is
// in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []ingressgatewayid.IngressGatewayID) (query.Partial[ingressgatewayid.IngressGatewayID, ingressgateway.IngressGateway], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}
