package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/ops"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
)

// createSpec is the ops.EntityWithRolesCreator of a domain: the row, the node, the preset
// roles of the domain type, and the global scope that owns and governs it.
type createSpec struct {
	q      *sqlgen.Queries
	in     domain.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
	row := c.in.Row()
	created, err := c.q.CreateDomain(ctx, tx, sqlgen.CreateDomainParams{
		Name:         row.Name,
		Description:  text(row.Description),
		DesiredState: string(row.DesiredState),
		State:        string(row.State),
	})
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), errcode.Create)
	}
	return toDomain(sqlgen.GetDomainRow(created)), nil
}

func (createSpec) Target(d domain.Domain) entity.RuntimeID { return d.ID.Runtime() }

func (c createSpec) CreatedIn(domain.Domain) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []ops.Precondition { return nil }

func (createSpec) Template(d domain.Domain) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: string(d.Name)}
}

// updateSpec is the ops.Updater of the fields a user edits. A purged domain is not
// updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.DomainID
	in domain.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (domain.Domain, bool, error) {
	p := sqlgen.UpdateDomainParams{ID: u.id}
	if name, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: string(name), Valid: true}
	}
	if desc, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = u.in.Description.IsNull()
	row, found, err := postgres.Optional(u.q.UpdateDomain(ctx, tx, p))
	if err != nil {
		return domain.Domain{}, false, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	if !found {
		return domain.Domain{}, false, nil
	}
	return toDomain(sqlgen.GetDomainRow(row)), true, nil
}

func (u updateSpec) Guards() []ops.Guard {
	return []ops.Guard{u.notPurged()}
}

// notPurged holds for a domain that is not purged, and for a row that does not exist.
func (u updateSpec) notPurged() ops.Guard {
	return ops.Guard{
		Passes: func(ctx context.Context, tx pgx.Tx) (bool, error) {
			row, found, err := postgres.Optional(u.q.GetDomain(ctx, tx, u.id))
			if err != nil {
				return false, postgres.TranslateError(err, domain.Type(), errcode.Update)
			}
			return !found || lifecycle.DesiredState(row.DesiredState) != lifecycle.DesiredPurged, nil
		},
		Err: domain.CheckUpdatable(lifecycle.DesiredPurged),
	}
}
