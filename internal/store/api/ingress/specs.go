package ingressstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingress/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// groupForeignKey is the constraint that refuses an ingress group that does not exist.
const groupForeignKey = "fk_ingresses_ingress_group_id_ingress_groups"

// createSpec is the row.EntityCreator of an ingress: the row, the node and the global scope
// that owns and governs it. The input is a validated one.
type createSpec struct {
	s        *Store
	in       ingress.CreateInput
	settings entityext.Settings
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (ingress.Ingress, error) {
	p := sqlgen.CreateIngressParams{
		IngressGroupID:         c.in.IngressGroupID,
		ExecutionEnvironmentID: c.in.ExecutionEnvironmentID,
		Kind:                   c.in.Kind,
		Settings:               c.settings,
	}
	if g := c.in.Gateway; g != nil {
		p.GatewayNamespace = pgtype.Text{String: g.Namespace, Valid: true}
		p.GatewayName = pgtype.Text{String: g.Name, Valid: true}
	}
	created, err := c.s.q.CreateIngress(ctx, tx, p)
	if err != nil {
		return ingress.Ingress{}, db.TranslateErrorMsg(err, ingress.Type(), errcode.Create, map[string]string{
			groupForeignKey: "the ingress group does not exist",
		})
	}
	return toIngress(created), nil
}

func (createSpec) Target(v ingress.Ingress) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(ingress.Ingress) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a superadmin edits. The input is a validated one.
type updateSpec struct {
	s  *Store
	id ingressid.IngressID
	in ingress.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[ingress.Ingress], error) {
	held, found, err := u.lock(ctx, tx)
	if err != nil || !found {
		return row.Updated[ingress.Ingress]{}, err
	}
	next, err := u.next(held)
	if err != nil {
		return row.Updated[ingress.Ingress]{}, err
	}
	updated, changed, err := u.write(ctx, tx, next)
	if err != nil {
		return row.Updated[ingress.Ingress]{}, err
	}
	if !changed {
		v, err := u.s.withAuth(ctx, tx, held.ingress, errcode.Update)
		if err != nil {
			return row.Updated[ingress.Ingress]{}, err
		}
		return row.Updated[ingress.Ingress]{Value: v, Change: row.Unchanged}, nil
	}
	if err := u.s.pendFrontends(ctx, tx, updated, errcode.Update); err != nil {
		return row.Updated[ingress.Ingress]{}, err
	}
	if updated, err = u.s.withAuth(ctx, tx, updated, errcode.Update); err != nil {
		return row.Updated[ingress.Ingress]{}, err
	}
	return row.Updated[ingress.Ingress]{Value: updated, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// locked is the ingress and its execution environment under their locks.
type locked struct {
	ingress ingress.Ingress
	cluster ingress.Cluster
}

// lock takes the locks of the ingress group, the execution environment and the ingress, in this
// order. The group and the environment of an ingress do not change, so they are read with no
// lock.
func (u updateSpec) lock(ctx context.Context, tx pgx.Tx) (locked, bool, error) {
	cur, found, err := db.Optional(u.s.q.GetIngress(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingress.Type(), errcode.Update)
	}
	if err := u.s.q.LockIngressGroupOfWrite(ctx, tx, cur.IngressGroupID); err != nil {
		return locked{}, false, db.TranslateError(err, ingress.Type(), errcode.Update)
	}
	env, err := u.s.q.LockIngressCluster(ctx, tx, cur.ExecutionEnvironmentID)
	if err != nil {
		return locked{}, false, db.TranslateError(err, ingress.Type(), errcode.Update)
	}
	got, found, err := db.Optional(u.s.q.LockIngress(ctx, tx, u.id))
	if err != nil || !found {
		return locked{}, false, db.TranslateError(err, ingress.Type(), errcode.Update)
	}
	return locked{
		ingress: toIngress(sqlgen.Ingress(got)),
		cluster: ingress.Cluster{
			Kubernetes: executionenvironment.Kind(env.Kind) == executionenvironment.KindKubernetes,
			Namespace:  env.Namespace.String,
		},
	}, true, nil
}

// next is the ingress as the input leaves it, checked against its kind and environment.
func (u updateSpec) next(held locked) (ingress.Ingress, error) {
	cur, next := held.ingress, held.ingress
	if u.in.Kind != nil {
		name, err := entityext.ParseName(*u.in.Kind)
		if err != nil {
			return ingress.Ingress{}, err
		}
		next.Kind = name
	}
	if err := u.s.registry.CheckChange(&cur.Kind, next.Kind, false); err != nil {
		return ingress.Ingress{}, err
	}
	raw := u.in.Settings
	if raw == nil && next.Kind == cur.Kind {
		raw = cur.Settings.JSON()
	} else if raw == nil {
		raw = []byte(`{}`)
	}
	settings, err := u.s.registry.Validate(errcode.Update, next.Kind, raw, nil)
	if err != nil {
		return ingress.Ingress{}, err
	}
	next.Settings = settings
	if next.Gateway, err = u.in.CheckGateway(next.Kind, cur.Gateway); err != nil {
		return ingress.Ingress{}, err
	}
	// An environment whose namespace changed after the create does not refuse an update that
	// keeps the kind and the Gateway.
	if next.Kind == cur.Kind && sameGateway(cur.Gateway, next.Gateway) {
		return next, nil
	}
	return next, held.cluster.Check(errcode.Update, next.Kind, next.Gateway)
}

func sameGateway(a, b *ingress.Gateway) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// write reports false when the row holds the values of v already.
func (u updateSpec) write(ctx context.Context, tx pgx.Tx, v ingress.Ingress) (ingress.Ingress, bool, error) {
	p := sqlgen.UpdateIngressParams{ID: u.id, Kind: string(v.Kind), Settings: v.Settings}
	if g := v.Gateway; g != nil {
		p.GatewayNamespace = pgtype.Text{String: g.Namespace, Valid: true}
		p.GatewayName = pgtype.Text{String: g.Name, Valid: true}
	}
	got, found, err := db.Optional(u.s.q.UpdateIngress(ctx, tx, p))
	if err != nil {
		return ingress.Ingress{}, false, db.TranslateError(err, ingress.Type(), errcode.Update)
	}
	if !found {
		return ingress.Ingress{}, false, nil
	}
	return toIngress(sqlgen.Ingress(got)), true, nil
}

// purgeSpec is the row.Purger of an ingress. Its component tokens go with the row by their
// foreign key, and the record of its Gateway stays for the worker to delete the settings.
type purgeSpec struct {
	s  *Store
	id ingressid.IngressID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteIngress(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, ingress.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

// Conflicts are read under the lock of the ingress group, so no frontend is added meanwhile.
func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{hasFrontends(p)} }

type hasFrontends purgeSpec

func (c hasFrontends) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(c.s.q.GetIngress(ctx, tx, c.id))
	if err != nil || !found {
		return false, db.TranslateError(err, ingress.Type(), errcode.Purge)
	}
	ok, err := c.s.q.IngressHasFrontends(ctx, tx, sqlgen.IngressHasFrontendsParams{
		IngressGroupID: cur.IngressGroupID, ExecutionEnvironmentID: cur.ExecutionEnvironmentID.UUID(),
	})
	if err != nil {
		return false, db.TranslateError(err, ingress.Type(), errcode.Purge)
	}
	return ok, nil
}

func (hasFrontends) Err() error { return ingress.FrontendsLeft() }

func toIngress(r sqlgen.Ingress) ingress.Ingress {
	v := ingress.Ingress{
		ID:                     r.ID,
		IngressGroupID:         r.IngressGroupID,
		ExecutionEnvironmentID: r.ExecutionEnvironmentID,
		Kind:                   entityext.Name(r.Kind),
		Settings:               r.Settings,
		CreatedAt:              r.CreatedAt.Time,
		UpdatedAt:              r.UpdatedAt.Time,
	}
	if r.GatewayNamespace.Valid && r.GatewayName.Valid {
		v.Gateway = &ingress.Gateway{Namespace: r.GatewayNamespace.String, Name: r.GatewayName.String}
	}
	return v
}
