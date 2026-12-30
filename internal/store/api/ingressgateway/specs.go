package ingressgatewaystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgateway/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// groupForeignKey is the constraint that refuses an ingress gateway group that does not exist.
const groupForeignKey = "fk_ingress_gateways_group_id_ingress_gateway_groups"

// createSpec is the row.EntityCreator of an ingress gateway: the row, the node and the ingress
// gateway group that owns and governs it. The input is a validated one.
type createSpec struct {
	s        *Store
	in       ingressgateway.CreateInput
	settings entityext.Settings
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (ingressgateway.IngressGateway, error) {
	p := sqlgen.CreateIngressGatewayParams{
		IngressGatewayGroupID:  c.in.IngressGatewayGroupID,
		ExecutionEnvironmentID: c.in.ExecutionEnvironmentID,
		Kind:                   c.in.Kind,
		Settings:               c.settings,
	}
	if g := c.in.Gateway; g != nil {
		p.GatewayNamespace = pgtype.Text{String: g.Namespace, Valid: true}
		p.GatewayName = pgtype.Text{String: g.Name, Valid: true}
	}
	created, err := c.s.q.CreateIngressGateway(ctx, tx, p)
	if err != nil {
		return ingressgateway.IngressGateway{}, db.TranslateErrorMsg(err, ingressgateway.Type(), errcode.Create, map[string]string{
			groupForeignKey: "the ingress gateway group does not exist",
		})
	}
	return toIngressGateway(created), nil
}

func (createSpec) Target(v ingressgateway.IngressGateway) entity.RuntimeID { return v.ID.Runtime() }

func (createSpec) CreatedIn(v ingressgateway.IngressGateway) []entity.RuntimeID {
	return []entity.RuntimeID{v.IngressGatewayGroupID.Runtime()}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a superadmin edits. The input is a validated one.
type updateSpec struct {
	s  *Store
	id ingressgatewayid.IngressGatewayID
	in ingressgateway.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[ingressgateway.IngressGateway], error) {
	held, found, err := u.lock(ctx, tx)
	if err != nil || !found {
		return row.Updated[ingressgateway.IngressGateway]{}, err
	}
	next, err := u.next(held)
	if err != nil {
		return row.Updated[ingressgateway.IngressGateway]{}, err
	}
	updated, changed, err := u.write(ctx, tx, next)
	if err != nil {
		return row.Updated[ingressgateway.IngressGateway]{}, err
	}
	if !changed {
		v, err := u.s.withAuth(ctx, tx, held.ingressGateway, errcode.Update)
		if err != nil {
			return row.Updated[ingressgateway.IngressGateway]{}, err
		}
		return row.Updated[ingressgateway.IngressGateway]{Value: v, Change: row.Unchanged}, nil
	}
	if err := u.s.pendFrontends(ctx, tx, updated, errcode.Update); err != nil {
		return row.Updated[ingressgateway.IngressGateway]{}, err
	}
	if updated, err = u.s.withAuth(ctx, tx, updated, errcode.Update); err != nil {
		return row.Updated[ingressgateway.IngressGateway]{}, err
	}
	return row.Updated[ingressgateway.IngressGateway]{Value: updated, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// locked is the ingress gateway and its execution environment under their locks.
type locked struct {
	ingressGateway ingressgateway.IngressGateway
	cluster        ingressgateway.Cluster
}

// lock takes the locks of the ingress gateway group, the execution environment and the ingress gateway, in this
// order. The group and the environment of an ingress gateway do not change, so they are read with no
// lock.
func (u updateSpec) lock(ctx context.Context, tx pgx.Tx) (locked, bool, error) {
	cur, found, err := db.Optional(u.s.q.GetIngressGateway(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingressgateway.Type(), errcode.Update)
	}
	if err := u.s.q.LockIngressGatewayGroupOfWrite(ctx, tx, cur.IngressGatewayGroupID); err != nil {
		return locked{}, false, db.TranslateError(err, ingressgateway.Type(), errcode.Update)
	}
	env, err := u.s.q.LockIngressGatewayCluster(ctx, tx, cur.ExecutionEnvironmentID)
	if err != nil {
		return locked{}, false, db.TranslateError(err, ingressgateway.Type(), errcode.Update)
	}
	got, found, err := db.Optional(u.s.q.LockIngressGateway(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingressgateway.Type(), errcode.Update)
	}
	return locked{
		ingressGateway: toIngressGateway(sqlgen.IngressGateway(got)),
		cluster: ingressgateway.Cluster{
			Kubernetes: executionenvironment.Kind(env.Kind) == executionenvironment.KindKubernetes,
			Namespace:  env.Namespace.String,
		},
	}, true, nil
}

// next is the ingress gateway as the input leaves it, checked against its kind and environment.
func (u updateSpec) next(held locked) (ingressgateway.IngressGateway, error) {
	cur, next := held.ingressGateway, held.ingressGateway
	if u.in.Kind != nil {
		name, err := entityext.ParseName(*u.in.Kind)
		if err != nil {
			return ingressgateway.IngressGateway{}, err
		}
		next.Kind = name
	}
	if err := u.s.registry.CheckChange(&cur.Kind, next.Kind, false); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	raw := u.in.Settings
	if raw == nil && next.Kind == cur.Kind {
		raw = cur.Settings.JSON()
	} else if raw == nil {
		raw = []byte(`{}`)
	}
	settings, err := u.s.registry.Validate(errcode.Update, next.Kind, raw, nil)
	if err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	next.Settings = settings
	if next.Gateway, err = u.in.CheckGateway(next.Kind, cur.Gateway); err != nil {
		return ingressgateway.IngressGateway{}, err
	}
	// An environment whose namespace changed after the create does not refuse an update that
	// keeps the kind and the Gateway.
	if next.Kind == cur.Kind && sameGateway(cur.Gateway, next.Gateway) {
		return next, nil
	}
	return next, held.cluster.Check(errcode.Update, next.Kind, next.Gateway)
}

func sameGateway(a, b *ingressgateway.Gateway) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// write reports false when the row holds the values of v already.
func (u updateSpec) write(ctx context.Context, tx pgx.Tx, v ingressgateway.IngressGateway) (ingressgateway.IngressGateway, bool, error) {
	p := sqlgen.UpdateIngressGatewayParams{ID: u.id, Kind: string(v.Kind), Settings: v.Settings}
	if g := v.Gateway; g != nil {
		p.GatewayNamespace = pgtype.Text{String: g.Namespace, Valid: true}
		p.GatewayName = pgtype.Text{String: g.Name, Valid: true}
	}
	got, found, err := db.Optional(u.s.q.UpdateIngressGateway(ctx, tx, p))
	if err != nil {
		return ingressgateway.IngressGateway{}, false, db.TranslateError(err, ingressgateway.Type(), errcode.Update)
	}
	if !found {
		return ingressgateway.IngressGateway{}, false, nil
	}
	return toIngressGateway(sqlgen.IngressGateway(got)), true, nil
}

// purgeSpec is the row.Purger of an ingress gateway. Its component tokens go with the row by their
// foreign key, and the record of its Gateway stays for the worker to delete the settings.
type purgeSpec struct {
	s  *Store
	id ingressgatewayid.IngressGatewayID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteIngressGateway(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, ingressgateway.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

// Conflicts are read under the lock of the ingress gateway group, so no frontend is added meanwhile.
func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{hasFrontends(p)} }

type hasFrontends purgeSpec

func (c hasFrontends) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(c.s.q.GetIngressGateway(ctx, tx, c.id))
	if err != nil || !found {
		return false, db.TranslateError(err, ingressgateway.Type(), errcode.Purge)
	}
	ok, err := c.s.q.IngressGatewayHasFrontends(ctx, tx, sqlgen.IngressGatewayHasFrontendsParams{
		IngressGatewayGroupID: cur.IngressGatewayGroupID, ExecutionEnvironmentID: cur.ExecutionEnvironmentID.UUID(),
	})
	if err != nil {
		return false, db.TranslateError(err, ingressgateway.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasFrontends) Err() error { return ingressgateway.FrontendsLeft() }

func toIngressGateway(r sqlgen.IngressGateway) ingressgateway.IngressGateway {
	v := ingressgateway.IngressGateway{
		ID:                     r.ID,
		IngressGatewayGroupID:  r.IngressGatewayGroupID,
		ExecutionEnvironmentID: r.ExecutionEnvironmentID,
		Kind:                   entityext.Name(r.Kind),
		Settings:               r.Settings,
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
	}
	if r.GatewayNamespace.Valid && r.GatewayName.Valid {
		v.Gateway = &ingressgateway.Gateway{Namespace: r.GatewayNamespace.String, Name: r.GatewayName.String}
	}
	return v
}
