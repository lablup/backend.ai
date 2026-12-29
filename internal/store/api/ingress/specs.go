package ingressstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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
