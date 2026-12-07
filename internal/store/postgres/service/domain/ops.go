package domainstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/service/domain/internal/sqlgen"
)

// Create makes a domain with its permission graph node and the preset roles of its entity
// type. The gate is the superadmin decision.
func (s *Store) Create(ctx context.Context, in domain.CreateInput) (domain.Domain, error) {
	op := domain.CreateOperation()
	return run(ctx, s, step[domain.Domain]{
		op:        op,
		targetsOf: func(d domain.Domain) []entity.RuntimeID { return []entity.RuntimeID{d.ID.Runtime()} },
		gate:      func(ctx context.Context, _ pgx.Tx) error { return s.gate.Global(ctx, op) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.create(ctx, tx, in)
		},
	})
}

func (s *Store) create(ctx context.Context, tx pgx.Tx, in domain.CreateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	row := in.Row()
	created, err := s.q.CreateDomain(ctx, tx, sqlgen.CreateDomainParams{
		Name:                    row.Name,
		Description:             text(row.Description),
		IsActive:                row.IsActive,
		Status:                  row.Status,
		TotalResourceSlots:      row.TotalResourceSlots,
		AllowedVfolderHosts:     row.AllowedVfolderHosts,
		AllowedDockerRegistries: row.AllowedDockerRegistries,
		Dotfiles:                row.Dotfiles,
		DesiredState:            string(row.DesiredState),
		State:                   string(row.State),
	})
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), errcode.Create)
	}
	d := toDomain(sqlgen.GetDomainRow(created))
	id := d.ID.Runtime()
	if err := s.graph.ProvisionGlobal(ctx, tx, id); err != nil {
		return domain.Domain{}, err
	}
	if err := s.graph.ProvisionPresetRoles(ctx, tx, id, graph.RoleTemplate{ScopeName: string(d.Name)}); err != nil {
		return domain.Domain{}, err
	}
	return d, nil
}

// Get returns a domain whatever its desired state is.
func (s *Store) Get(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	op := domain.GetOperation()
	return run(ctx, s, step[domain.Domain]{
		op:      op,
		targets: []entity.RuntimeID{id.Runtime()},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.get(ctx, tx, id, errcode.Read)
		},
	})
}

func (s *Store) get(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (domain.Domain, error) {
	row, err := s.q.GetDomain(ctx, tx, id)
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), op)
	}
	return toDomain(row), nil
}

// Update changes the fields a user edits: a field left out stays and a null description
// is cleared. A purged domain is a conflict. It never changes the lifetime.
func (s *Store) Update(ctx context.Context, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	op := domain.UpdateOperation()
	return run(ctx, s, step[domain.Domain]{
		op:      op,
		targets: []entity.RuntimeID{id.Runtime()},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.update(ctx, tx, id, in)
		},
	})
}

func (s *Store) update(ctx context.Context, tx pgx.Tx, id entity.DomainID, in domain.UpdateInput) (domain.Domain, error) {
	if err := in.Validate(); err != nil {
		return domain.Domain{}, err
	}
	if in.IsEmpty() {
		cur, err := s.get(ctx, tx, id, errcode.Update)
		if err != nil {
			return domain.Domain{}, err
		}
		return cur, domain.CheckUpdatable(cur.DesiredState)
	}
	p := sqlgen.UpdateDomainParams{ID: id}
	if name, ok := in.Name.Get(); ok {
		p.Name = pgtype.Text{String: string(name), Valid: true}
	}
	if desc, ok := in.Description.Get(); ok {
		p.Description = pgtype.Text{String: desc, Valid: true}
	}
	p.ClearDescription = in.Description.IsNull()
	row, found, err := postgres.Optional(s.q.UpdateDomain(ctx, tx, p))
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), errcode.Update)
	}
	if found {
		return toDomain(sqlgen.GetDomainRow(row)), nil
	}
	// No row matched: the domain is missing or purged.
	cur, err := s.get(ctx, tx, id, errcode.Update)
	if err != nil {
		return domain.Domain{}, err
	}
	if err := domain.CheckUpdatable(cur.DesiredState); err != nil {
		return domain.Domain{}, err
	}
	return domain.Domain{}, changedConcurrently(errcode.Update)
}

// SoftDelete requests the soft delete: desired_state becomes deleted. A deleted domain
// stays as it is; a purged domain is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.RequestSoftDelete)
}

// Restore requests the restore: desired_state becomes ready. A ready domain stays as it
// is; a purged domain is a conflict.
func (s *Store) Restore(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.RequestRestore)
}

// Purge requests the permanent deletion: desired_state becomes purged. The request
// accepts a soft deleted domain only, and repeating it returns the same domain. It does not
// delete the row or the graph node: the worker does it after it sets state to purging.
func (s *Store) Purge(ctx context.Context, id entity.DomainID) (domain.Domain, error) {
	return s.request(ctx, id, domain.RequestPurge)
}

func (s *Store) request(ctx context.Context, id entity.DomainID, req domain.Request) (domain.Domain, error) {
	op := requestOperation(req)
	return run(ctx, s, step[domain.Domain]{
		op:      op,
		targets: []entity.RuntimeID{id.Runtime()},
		gate:    func(ctx context.Context, tx pgx.Tx) error { return s.gate.Single(ctx, tx, op, id.Runtime()) },
		body: func(ctx context.Context, tx pgx.Tx) (domain.Domain, error) {
			return s.applyRequest(ctx, tx, id, req)
		},
	})
}

// applyRequest runs the fixed query of the request. It matches no row when the domain
// is missing or its desired_state does not allow the request: the rule function says
// which, and a repeated request returns the domain unchanged without a history row.
func (s *Store) applyRequest(ctx context.Context, tx pgx.Tx, id entity.DomainID, req domain.Request) (domain.Domain, error) {
	row, found, err := postgres.Optional(s.fixedQuery(ctx, tx, id, req))
	if err != nil {
		return domain.Domain{}, postgres.TranslateError(err, domain.Type(), req.Operation())
	}
	from, to := requestStates(req)
	if found {
		err := s.history.Request(ctx, tx, history.Request{Target: id.Runtime(), From: string(from), To: string(to)})
		if err != nil {
			return domain.Domain{}, err
		}
		return toDomain(row), nil
	}
	cur, err := s.get(ctx, tx, id, req.Operation())
	if err != nil {
		return domain.Domain{}, err
	}
	next, err := req.Next(cur.DesiredState)
	if err != nil {
		return domain.Domain{}, err
	}
	if next != cur.DesiredState {
		return domain.Domain{}, changedConcurrently(req.Operation())
	}
	return cur, nil
}

// fixedQuery runs the query of the request. Its WHERE clause holds the transition the
// request allows.
func (s *Store) fixedQuery(ctx context.Context, tx pgx.Tx, id entity.DomainID, req domain.Request) (sqlgen.GetDomainRow, error) {
	switch req {
	case domain.RequestRestore:
		r, err := s.q.RestoreDomain(ctx, tx, id)
		return sqlgen.GetDomainRow(r), err
	case domain.RequestPurge:
		r, err := s.q.PurgeDomain(ctx, tx, id)
		return sqlgen.GetDomainRow(r), err
	default:
		r, err := s.q.SoftDeleteDomain(ctx, tx, id)
		return sqlgen.GetDomainRow(r), err
	}
}

// requestStates are the desired states a request that changes the row moves between.
func requestStates(req domain.Request) (from, to domain.DesiredState) {
	switch req {
	case domain.RequestRestore:
		return domain.DesiredDeleted, domain.DesiredReady
	case domain.RequestPurge:
		return domain.DesiredDeleted, domain.DesiredPurged
	default:
		return domain.DesiredReady, domain.DesiredDeleted
	}
}

func requestOperation(req domain.Request) rbac.Operation {
	switch req {
	case domain.RequestRestore:
		return domain.RestoreOperation()
	case domain.RequestPurge:
		return domain.PurgeOperation()
	default:
		return domain.SoftDeleteOperation()
	}
}

func changedConcurrently(op errcode.Operation) error {
	return errcode.NewEntity(domain.Type(), op, errcode.Conflict).WithMsg(fmt.Sprintf("the domain changed during the %s", op))
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
