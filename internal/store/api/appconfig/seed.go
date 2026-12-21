package appconfigstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/appconfig/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Seed makes the definition of a seed file: it creates the definition of in.Name with its node in
// the global scope, and leaves one that exists as it is. It runs as the worker
// (pipeline.WriteAsWorker): no acting user, gate decision or audit entry. A second run changes
// nothing.
func (s *DefinitionStore) Seed(ctx context.Context, in appconfig.DefinitionCreateInput) (appconfig.DefinitionSeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, definitionSeed{s: s, in: in})
}

type definitionSeed struct {
	s  *DefinitionStore
	in appconfig.DefinitionCreateInput
}

func (w definitionSeed) Write(ctx context.Context, tx pgx.Tx) (appconfig.DefinitionSeedResult, error) {
	if err := w.in.Validate(); err != nil {
		return appconfig.DefinitionSeedResult{}, err
	}
	ids, err := w.s.q.LookupAppConfigDefinitionIDByName(ctx, tx, w.in.Name)
	if err != nil {
		return appconfig.DefinitionSeedResult{}, db.TranslateError(err, appconfig.DefinitionType(), errcode.Create)
	}
	if len(ids) > 0 {
		got, err := w.s.rows.Read(ctx, tx, ids[0], errcode.Create)
		if err != nil {
			return appconfig.DefinitionSeedResult{}, err
		}
		return appconfig.DefinitionSeedResult{Definition: got}, nil
	}
	d, err := row.Create(ctx, w.s.graph, tx, definitionCreator(definitionCreate(w)))
	if err != nil {
		return appconfig.DefinitionSeedResult{}, err
	}
	return appconfig.DefinitionSeedResult{Definition: d, Created: true}, nil
}

// Seed makes the item of a seed file: it creates the item of the definition and scope type with
// its node in the global scope, or makes the rank of the one that exists equal to the file. The
// definition of the name must exist. It runs as the worker (pipeline.WriteAsWorker). A second
// run changes nothing.
func (s *AllowListStore) Seed(ctx context.Context, in appconfig.AllowListItemSeedInput) (appconfig.AllowListItemSeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, allowListSeed{s: s, in: in})
}

type allowListSeed struct {
	s  *AllowListStore
	in appconfig.AllowListItemSeedInput
}

func (w allowListSeed) Write(ctx context.Context, tx pgx.Tx) (appconfig.AllowListItemSeedResult, error) {
	if err := w.in.Validate(); err != nil {
		return appconfig.AllowListItemSeedResult{}, err
	}
	ids, err := w.s.q.LookupAppConfigDefinitionIDByName(ctx, tx, w.in.DefinitionName)
	if err != nil {
		return appconfig.AllowListItemSeedResult{}, db.TranslateError(err, appconfig.DefinitionType(), errcode.Create)
	}
	if len(ids) == 0 {
		return appconfig.AllowListItemSeedResult{}, errcode.NewEntity(appconfig.AllowListItemType(), errcode.Create, errcode.InvalidInput).
			WithMsg("no app config definition has the name " + w.in.DefinitionName)
	}
	def := ids[0]
	cur, found, err := db.Optional(w.s.q.LockAppConfigAllowListItemByDefinitionScope(ctx, tx, sqlgen.LockAppConfigAllowListItemByDefinitionScopeParams{
		DefinitionID: def, ScopeType: string(w.in.ScopeType),
	}))
	if err != nil {
		return appconfig.AllowListItemSeedResult{}, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Create)
	}
	if !found {
		rank := w.in.Rank
		it, err := row.Create(ctx, w.s.graph, tx, allowListCreator{s: w.s, in: appconfig.AllowListItemCreateInput{
			DefinitionID: def, ScopeType: w.in.ScopeType, Rank: &rank,
		}})
		if err != nil {
			return appconfig.AllowListItemSeedResult{}, err
		}
		return appconfig.AllowListItemSeedResult{Item: it, Created: true, Changed: true}, nil
	}
	item := toAllowListItem(sqlgen.GetAppConfigAllowListItemRow(cur))
	if item.Rank == w.in.Rank {
		return appconfig.AllowListItemSeedResult{Item: item}, nil
	}
	got, err := w.s.q.UpdateAppConfigAllowListItem(ctx, tx, sqlgen.UpdateAppConfigAllowListItemParams{ID: item.ID, Rank: w.in.Rank})
	if err != nil {
		return appconfig.AllowListItemSeedResult{}, db.TranslateError(err, appconfig.AllowListItemType(), errcode.Update)
	}
	return appconfig.AllowListItemSeedResult{Item: toAllowListItem(sqlgen.GetAppConfigAllowListItemRow(got)), Changed: true}, nil
}
