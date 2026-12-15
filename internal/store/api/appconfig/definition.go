package appconfigstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// definitionRows is the definition table as the standard operations see it: standard.Rows
// and standard.Searchable.
type definitionRows struct{ s *DefinitionStore }

func (definitionRows) Type() entity.Type { return appconfig.DefinitionType() }

func (definitionRows) Ops() standard.Ops {
	return standard.Ops{Get: appconfig.DefinitionGetOperation(), BulkGet: appconfig.DefinitionBulkGetOperation()}
}

func (definitionRows) ValidateIDs(op errcode.Operation, ids []entity.AppConfigDefinitionID) error {
	return appconfig.ValidateBulkIDs(appconfig.DefinitionType(), op, ids)
}

func (r definitionRows) Read(ctx context.Context, tx pgx.Tx, id entity.AppConfigDefinitionID, op errcode.Operation) (appconfig.Definition, error) {
	got, err := r.s.q.GetAppConfigDefinition(ctx, tx, id)
	if err != nil {
		return appconfig.Definition{}, db.TranslateError(err, appconfig.DefinitionType(), op)
	}
	return toDefinition(got.ID, got.Name, got.CreatedAt, got.UpdatedAt), nil
}

func (definitionRows) SearchOp() rbac.GlobalOp { return appconfig.DefinitionSearchOperation() }

func (r definitionRows) Searcher() *search.Searcher[appconfig.Definition] { return r.s.searcher }

func (r definitionRows) SearchQuery(in appconfig.DefinitionSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: definitionFilterCond(in.Filter), Order: order, Page: in.Page, Columns: definitionColumns(), Skip: in.Skip}, nil
}

// Get returns a definition. A read records no audit entry.
func (s *DefinitionStore) Get(ctx context.Context, id entity.AppConfigDefinitionID) (appconfig.Definition, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each definition of ids; one the acting user cannot read or that does not
// exist is in Failed.
func (s *DefinitionStore) BulkGet(ctx context.Context, ids []entity.AppConfigDefinitionID) (query.Partial[entity.AppConfigDefinitionID, appconfig.Definition], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// GlobalSearch searches the definitions of the whole table.
func (s *DefinitionStore) GlobalSearch(ctx context.Context, in appconfig.DefinitionSearchInput) (query.Result[appconfig.Definition], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// Create makes a definition and its permission graph node in the global scope. A name that
// is taken is a conflict.
func (s *DefinitionStore) Create(ctx context.Context, in appconfig.DefinitionCreateInput) (appconfig.Definition, error) {
	return pipeline.Write(ctx, s.std.Pipeline, definitionCreate{s: s, in: in})
}

type definitionCreate struct {
	s  *DefinitionStore
	in appconfig.DefinitionCreateInput
}

func (definitionCreate) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: appconfig.DefinitionCreateOperation()}
}

func (w definitionCreate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appconfig.Definition, error) {
	if err := w.in.Validate(); err != nil {
		return appconfig.Definition{}, err
	}
	return row.Create(ctx, w.s.graph, tx, definitionCreator(w))
}

func (definitionCreate) AuditTargets(d appconfig.Definition) []entity.RuntimeID {
	return []entity.RuntimeID{d.ID.Runtime()}
}

// definitionCreator is the row.EntityCreator of a definition.
type definitionCreator struct {
	s  *DefinitionStore
	in appconfig.DefinitionCreateInput
}

func (c definitionCreator) Insert(ctx context.Context, tx pgx.Tx) (appconfig.Definition, error) {
	got, err := c.s.q.CreateAppConfigDefinition(ctx, tx, c.in.Name)
	if err != nil {
		return appconfig.Definition{}, db.TranslateError(err, appconfig.DefinitionType(), errcode.Create)
	}
	return toDefinition(got.ID, got.Name, got.CreatedAt, got.UpdatedAt), nil
}

func (definitionCreator) Target(d appconfig.Definition) entity.RuntimeID { return d.ID.Runtime() }

func (c definitionCreator) CreatedIn(appconfig.Definition) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (definitionCreator) Preconditions() []row.Precondition { return nil }

// Purge deletes a definition with its fragments and allow list items and the graph nodes of
// them, in one transaction.
func (s *DefinitionStore) Purge(ctx context.Context, id entity.AppConfigDefinitionID) (appconfig.Definition, error) {
	return pipeline.Write(ctx, s.std.Pipeline, definitionPurge{s: s, id: id})
}

type definitionPurge struct {
	s  *DefinitionStore
	id entity.AppConfigDefinitionID
}

func (w definitionPurge) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: appconfig.DefinitionPurgeOperation(), ID: w.id.Runtime()}
}

func (w definitionPurge) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appconfig.Definition, error) {
	return w.s.purge(ctx, tx, w.id)
}

// PartialBulkPurge purges each definition of ids; an item that fails is in Failed.
func (s *DefinitionStore) PartialBulkPurge(ctx context.Context, ids []entity.AppConfigDefinitionID) (query.Partial[entity.AppConfigDefinitionID, appconfig.Definition], error) {
	if err := s.rows.ValidateIDs(errcode.Purge, ids); err != nil {
		return query.Partial[entity.AppConfigDefinitionID, appconfig.Definition]{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, definitionBulkPurge{s: s, ids: ids})
}

type definitionBulkPurge struct {
	s   *DefinitionStore
	ids []entity.AppConfigDefinitionID
}

func (definitionBulkPurge) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: appconfig.DefinitionPartialBulkPurgeOperation(), Kind: rbac.BulkEntities}
}

func (w definitionBulkPurge) Items() []entity.AppConfigDefinitionID { return w.ids }

func (definitionBulkPurge) Targets(id entity.AppConfigDefinitionID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w definitionBulkPurge) Write(ctx context.Context, tx pgx.Tx, id entity.AppConfigDefinitionID) (appconfig.Definition, error) {
	return w.s.purge(ctx, tx, id)
}

func (s *DefinitionStore) purge(ctx context.Context, tx pgx.Tx, id entity.AppConfigDefinitionID) (appconfig.Definition, error) {
	cur, err := s.rows.Read(ctx, tx, id, errcode.Purge)
	if err != nil {
		return appconfig.Definition{}, err
	}
	deleted, err := row.Purge(ctx, s.graph, tx, definitionPurger{s: s, id: id})
	if err != nil {
		return appconfig.Definition{}, err
	}
	if !deleted {
		return appconfig.Definition{}, errcode.NewEntity(appconfig.DefinitionType(), errcode.Purge, errcode.NotFound).WithMsg("the row is already deleted")
	}
	return cur, nil
}

// definitionPurger is the row.Purger of a definition. It deletes the fragments and the
// allow list items first, with their graph nodes.
type definitionPurger struct {
	s  *DefinitionStore
	id entity.AppConfigDefinitionID
}

func (p definitionPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	fragments, err := p.s.q.DeleteAppConfigFragmentsOfDefinition(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.DefinitionType(), errcode.Purge)
	}
	for _, f := range fragments {
		if err := p.s.graph.Teardown(ctx, tx, f.Runtime()); err != nil {
			return false, err
		}
	}
	items, err := p.s.q.DeleteAppConfigAllowListItemsOfDefinition(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.DefinitionType(), errcode.Purge)
	}
	for _, i := range items {
		if err := p.s.graph.Teardown(ctx, tx, i.Runtime()); err != nil {
			return false, err
		}
	}
	n, err := p.s.q.DeleteAppConfigDefinition(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.DefinitionType(), errcode.Purge)
	}
	return n > 0, nil
}

func (p definitionPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (definitionPurger) Guards() []row.Guard { return nil }

func (definitionPurger) Conflicts() []row.Conflict { return nil }
