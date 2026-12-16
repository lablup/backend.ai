package bootstrapscriptstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/bootstrapscript/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the bootstrap script field. Build it with New.
type Store struct {
	env          pipeline.Env
	q            *sqlgen.Queries
	spec         *search.Spec
	searcher     *search.Searcher[bootstrapscript.Script]
	orders       search.OrderMap[bootstrapscript.OrderField]
	revSpec      *search.Spec
	revSearcher  *search.Searcher[bootstrapscript.Revision]
	revisionSort search.OrderMap[bootstrapscript.RevisionOrderField]
}

// New returns the Store. It builds the sqlc queries and the searchers of the two tables.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("bootstrap script store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("bootstrap script store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("bootstrap script store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("bootstrap script store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.BootstrapScripts,
		Entity:    bootstrapscript.Type(),
		ID:        schema.BootstrapScriptsID,
		CreatedAt: schema.BootstrapScriptsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.BootstrapScriptsUserID},
	})
	if err != nil {
		return nil, err
	}
	revSpec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.BootstrapScriptRevisions,
		Entity:    bootstrapscript.Type(),
		ID:        schema.BootstrapScriptRevisionsID,
		CreatedAt: schema.BootstrapScriptRevisionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{bootstrapscript.Type(): schema.BootstrapScriptRevisionsScriptID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:         pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:           sqlgen.New(),
		spec:        spec,
		searcher:    search.New(spec, scriptScanner{}),
		revSpec:     revSpec,
		revSearcher: search.New(revSpec, revisionScanner{}),
		orders:      search.OrderMap[bootstrapscript.OrderField]{bootstrapscript.OrderCreatedAt: search.Col(schema.BootstrapScriptsCreatedAt)},
		revisionSort: search.OrderMap[bootstrapscript.RevisionOrderField]{
			bootstrapscript.OrderRevisionNumber:    search.Col(schema.BootstrapScriptRevisionsRevisionNumber),
			bootstrapscript.OrderRevisionCreatedAt: search.Col(schema.BootstrapScriptRevisionsCreatedAt),
		},
	}, nil
}

func scriptID(id uuid.UUID) entity.BootstrapScriptID {
	return entity.NewFieldID[entity.BootstrapScriptKind](id)
}

func revisionID(id uuid.UUID) entity.BootstrapScriptRevisionID {
	return entity.NewFieldID[entity.BootstrapScriptRevisionKind](id)
}

func uuids(ids []entity.BootstrapScriptID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// scriptRow is the columns of a script as the statements of the store answer them.
type scriptRow struct {
	ID               uuid.UUID
	UserID           entity.UserID
	CreatedAt        pgtype.Timestamptz
	IsDefault        bool
	LatestRevisionID uuid.UUID
}

func (r scriptRow) script() bootstrapscript.Script {
	return bootstrapscript.Script{
		ID: scriptID(r.ID), UserID: r.UserID, IsDefault: r.IsDefault, CreatedAt: r.CreatedAt.Time,
		LatestRevisionID: revisionID(r.LatestRevisionID),
	}
}

func revisionOf(r sqlgen.BootstrapScriptRevision) bootstrapscript.Revision {
	return bootstrapscript.Revision{
		ID: revisionID(r.ID), ScriptID: scriptID(r.ScriptID), RevisionNumber: r.RevisionNumber,
		Script: r.Script, CreatorID: r.CreatorID, CreatedAt: r.CreatedAt.Time,
	}
}

func scriptColumns() []schema.AnyCol {
	return []schema.AnyCol{schema.BootstrapScriptsID, schema.BootstrapScriptsUserID, schema.BootstrapScriptsCreatedAt}
}

func revisionColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.BootstrapScriptRevisionsID, schema.BootstrapScriptRevisionsScriptID,
		schema.BootstrapScriptRevisionsRevisionNumber, schema.BootstrapScriptRevisionsScript,
		schema.BootstrapScriptRevisionsCreatorID, schema.BootstrapScriptRevisionsCreatedAt,
	}
}

// scriptScanner reads the columns of scriptColumns.
type scriptScanner struct{}

func (scriptScanner) Scan(r search.Row) (bootstrapscript.Script, error) {
	var s bootstrapscript.Script
	var id uuid.UUID
	if err := r.Scan(&id, &s.UserID, &s.CreatedAt); err != nil {
		return bootstrapscript.Script{}, err
	}
	s.ID = scriptID(id)
	return s, nil
}

// revisionScanner reads the columns of revisionColumns.
type revisionScanner struct{}

func (revisionScanner) Scan(r search.Row) (bootstrapscript.Revision, error) {
	var v bootstrapscript.Revision
	var id, script uuid.UUID
	if err := r.Scan(&id, &script, &v.RevisionNumber, &v.Script, &v.CreatorID, &v.CreatedAt); err != nil {
		return bootstrapscript.Revision{}, err
	}
	v.ID, v.ScriptID = revisionID(id), scriptID(script)
	return v, nil
}

// fill sets the default flag and the latest revision of each script, read in two statements.
func (s *Store) fill(ctx context.Context, tx pgx.Tx, items []bootstrapscript.Script) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID.UUID()
	}
	latest, err := s.q.LatestBootstrapScriptRevisions(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, bootstrapscript.Type(), errcode.Search)
	}
	defaults, err := s.q.DefaultBootstrapScripts(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, bootstrapscript.Type(), errcode.Search)
	}
	latestOf := make(map[uuid.UUID]uuid.UUID, len(latest))
	for _, r := range latest {
		latestOf[r.ScriptID] = r.ID
	}
	isDefault := make(map[uuid.UUID]bool, len(defaults))
	for _, id := range defaults {
		isDefault[id] = true
	}
	for i := range items {
		id := items[i].ID.UUID()
		items[i].IsDefault = isDefault[id]
		items[i].LatestRevisionID = revisionID(latestOf[id])
	}
	return nil
}

// ownersOf returns the owner user of each id in order, the zero entity.RuntimeID for a script
// that does not exist.
func (s *Store) ownersOf(ctx context.Context, tx pgx.Tx, ids []entity.BootstrapScriptID, op errcode.Operation) ([]entity.RuntimeID, error) {
	rows, err := s.q.ListBootstrapScriptOwners(ctx, tx, uuids(ids))
	if err != nil {
		return nil, db.TranslateError(err, bootstrapscript.Type(), op)
	}
	byID := make(map[uuid.UUID]entity.UserID, len(rows))
	for _, r := range rows {
		byID[r.ID] = r.UserID
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if u, ok := byID[id.UUID()]; ok {
			out[i] = u.Runtime()
		}
	}
	return out, nil
}

// ownerOf returns the owner user of the script, or NotFound.
func (s *Store) ownerOf(ctx context.Context, tx pgx.Tx, id entity.BootstrapScriptID, op errcode.Operation) ([]entity.RuntimeID, error) {
	owners, err := s.ownersOf(ctx, tx, []entity.BootstrapScriptID{id}, op)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(bootstrapscript.Type(), op, errcode.NotFound)
	}
	return owners, nil
}

// load reads the script of id with its default flag and latest revision.
func (s *Store) load(ctx context.Context, tx pgx.Tx, id entity.BootstrapScriptID, op errcode.Operation) (bootstrapscript.Script, error) {
	got, err := s.q.GetBootstrapScript(ctx, tx, id.UUID())
	if err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, bootstrapscript.Type(), op)
	}
	return scriptRow(got).script(), nil
}
