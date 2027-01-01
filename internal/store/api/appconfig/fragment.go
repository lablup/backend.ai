package appconfigstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/appconfig/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// FragmentStore runs the operations of the app config fragment. Build it with NewFragment.
type FragmentStore struct {
	std      standard.Env
	graph    *graph.Writer
	global   entity.RuntimeID
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[appconfig.Fragment]
	orders   search.OrderMap[appconfig.FragmentOrderField]
	rows     fragmentRows
}

// NewFragment returns the FragmentStore.
func NewFragment(d Deps) (*FragmentStore, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.AppConfigFragments,
		Entity:    appconfig.FragmentType(),
		ID:        schema.AppConfigFragmentsID,
		CreatedAt: schema.AppConfigFragmentsCreatedAt,
		Scopes: map[entity.Type]schema.AnyCol{
			entity.DomainKind{}.Type(): schema.AppConfigFragmentsScopeID,
			entity.UserKind{}.Type():   schema.AppConfigFragmentsScopeID,
		},
	})
	if err != nil {
		return nil, err
	}
	s := &FragmentStore{
		std:      d.standardEnv(),
		graph:    d.Graph,
		global:   d.Pipeline.Gate.GlobalID(),
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, fragmentScanner{}),
		orders: search.OrderMap[appconfig.FragmentOrderField]{
			appconfig.FragmentOrderCreatedAt: search.Col(schema.AppConfigFragmentsCreatedAt),
		},
	}
	s.rows = fragmentRows{s: s}
	return s, nil
}

// fragmentRow is the columns of a fragment and the name of its definition, as every
// statement of the fragment answers them.
type fragmentRow struct {
	ID           uuid.UUID
	DefinitionID uuid.UUID
	Name         string
	ScopeType    string
	ScopeID      uuid.NullUUID
	Settings     []byte
	CreatedAt    pgtype.Timestamptz
	UpdatedAt    pgtype.Timestamptz
}

func (r fragmentRow) fragment() appconfig.Fragment {
	f := appconfig.Fragment{
		ID:           entity.NewID[entity.AppConfigFragmentKind](r.ID),
		DefinitionID: entity.NewID[entity.AppConfigDefinitionKind](r.DefinitionID),
		Name:         r.Name, ScopeType: appconfig.ScopeType(r.ScopeType),
		Settings: r.Settings, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.ScopeID.Valid {
		v := r.ScopeID.UUID
		f.ScopeID = &v
	}
	return f
}

func toFragment(r sqlgen.GetAppConfigFragmentRow) appconfig.Fragment {
	return fragmentRow{r.ID.UUID(), r.DefinitionID.UUID(), r.Name, r.ScopeType, r.ScopeID, r.Settings, r.CreatedAt, r.UpdatedAt}.fragment()
}

func fragmentColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AppConfigFragmentsID, schema.AppConfigFragmentsDefinitionID, schema.AppConfigFragmentsScopeType,
		schema.AppConfigFragmentsScopeID, schema.AppConfigFragmentsSettings,
		schema.AppConfigFragmentsCreatedAt, schema.AppConfigFragmentsUpdatedAt,
	}
}

// fragmentScanner reads a row of the table. The name of the definition is not a column of
// it: the search fills it after the read.
type fragmentScanner struct{}

func (fragmentScanner) Scan(r search.Row) (appconfig.Fragment, error) {
	var f appconfig.Fragment
	var scope string
	if err := r.Scan(&f.ID, &f.DefinitionID, &scope, &f.ScopeID, &f.Settings, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return appconfig.Fragment{}, err
	}
	f.ScopeType = appconfig.ScopeType(scope)
	return f, nil
}

// fillNames sets the name of the definition of each fragment, read in one statement.
func (s *FragmentStore) fillNames(ctx context.Context, tx pgx.Tx, items []appconfig.Fragment) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, f := range items {
		ids = append(ids, f.DefinitionID.UUID())
	}
	names, err := s.q.NamesOfAppConfigDefinitions(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, appconfig.FragmentType(), errcode.Search)
	}
	byID := make(map[uuid.UUID]string, len(names))
	for _, n := range names {
		byID[n.ID.UUID()] = n.Name
	}
	for i := range items {
		items[i].Name = byID[items[i].DefinitionID.UUID()]
	}
	return nil
}

// fragmentRows is the fragment table as the standard operations see it: standard.Rows and
// standard.Edit.
type fragmentRows struct{ s *FragmentStore }

func (fragmentRows) Type() entity.Type { return appconfig.FragmentType() }

func (fragmentRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               appconfig.FragmentGetOperation(),
		BulkGet:           appconfig.FragmentBulkGetOperation(),
		Update:            appconfig.FragmentUpdateOperation(),
		PartialBulkUpdate: appconfig.FragmentPartialBulkUpdateOperation(),
		Purge:             appconfig.FragmentPurgeOperation(),
		PartialBulkPurge:  appconfig.FragmentPartialBulkPurgeOperation(),
	}
}

func (fragmentRows) ValidateIDs(op errcode.Operation, ids []entity.AppConfigFragmentID) error {
	return appconfig.ValidateBulkIDs(appconfig.FragmentType(), op, ids)
}

func (r fragmentRows) Read(ctx context.Context, tx pgx.Tx, id entity.AppConfigFragmentID, op errcode.Operation) (appconfig.Fragment, error) {
	got, err := r.s.q.GetAppConfigFragment(ctx, tx, id)
	if err != nil {
		return appconfig.Fragment{}, db.TranslateError(err, appconfig.FragmentType(), op)
	}
	return toFragment(got), nil
}

func (r fragmentRows) Lock(ctx context.Context, tx pgx.Tx, id entity.AppConfigFragmentID, op errcode.Operation) (appconfig.Fragment, error) {
	got, err := r.s.q.LockAppConfigFragment(ctx, tx, id)
	if err != nil {
		return appconfig.Fragment{}, db.TranslateError(err, appconfig.FragmentType(), op)
	}
	return toFragment(sqlgen.GetAppConfigFragmentRow(got)), nil
}

func (r fragmentRows) PurgeRow(id entity.AppConfigFragmentID) row.Purger {
	return fragmentPurger{s: r.s, id: id}
}

func (fragmentRows) Updatable(appconfig.Fragment) error { return nil }

func (r fragmentRows) UpdateRow(id entity.AppConfigFragmentID, in appconfig.FragmentUpdateInput) row.Updater[appconfig.Fragment] {
	return fragmentUpdate{q: r.s.q, id: id, in: in}
}

// fragmentUpdate is the row.Updater of the settings: one statement computes
// `(settings || set) - unset` or the replacement, so a concurrent change of another key is kept.
type fragmentUpdate struct {
	q  *sqlgen.Queries
	id entity.AppConfigFragmentID
	in appconfig.FragmentUpdateInput
}

func (u fragmentUpdate) Update(ctx context.Context, tx pgx.Tx) (row.Updated[appconfig.Fragment], error) {
	unset := u.in.Unset
	if unset == nil {
		unset = []string{}
	}
	settings := u.in.Settings
	if settings == nil {
		settings = []byte("{}")
	}
	got, found, err := db.Optional(u.q.UpdateAppConfigFragment(ctx, tx, sqlgen.UpdateAppConfigFragmentParams{
		FragmentID: u.id, Replace: u.in.Replaces(), Settings: settings, Set: u.in.UpdateSet(), Unset: unset,
	}))
	if err != nil {
		return row.Updated[appconfig.Fragment]{}, db.TranslateError(err, appconfig.FragmentType(), errcode.Update)
	}
	if !found {
		return row.Updated[appconfig.Fragment]{}, nil
	}
	f := fragmentRow(got).fragment()
	return row.Updated[appconfig.Fragment]{Value: f, Change: row.Changed}, nil
}

func (fragmentUpdate) Guards() []row.Guard { return nil }

// Get returns a fragment. A read records no audit entry.
func (s *FragmentStore) Get(ctx context.Context, id entity.AppConfigFragmentID) (appconfig.Fragment, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each fragment of ids; one that cannot be read or does not exist is in Failed.
func (s *FragmentStore) BulkGet(ctx context.Context, ids []entity.AppConfigFragmentID) (query.Partial[entity.AppConfigFragmentID, appconfig.Fragment], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the settings of a fragment: replaces all of them, or sets and unsets
// top-level keys.
func (s *FragmentStore) Update(ctx context.Context, id entity.AppConfigFragmentID, in appconfig.FragmentUpdateInput) (appconfig.Fragment, error) {
	return standard.Update(ctx, s.std, s.rows, appconfig.FragmentUpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each fragment; one that fails is in Failed.
func (s *FragmentStore) PartialBulkUpdate(ctx context.Context, items []appconfig.FragmentUpdateItem) (query.Partial[entity.AppConfigFragmentID, appconfig.Fragment], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Create makes a public fragment, a global operation. A fragment of the same definition and
// scope is a conflict, and a definition with no allow list item for the scope type is refused.
func (s *FragmentStore) Create(ctx context.Context, in appconfig.FragmentCreateInput) (appconfig.Fragment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, fragmentCreate{s: s, in: in})
}

// CreateScoped makes a fragment in the domain or the user of in.Scope; the permission is asked
// in that scope.
func (s *FragmentStore) CreateScoped(ctx context.Context, in appconfig.FragmentCreateInput) (appconfig.Fragment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, fragmentCreate{s: s, in: in})
}

type fragmentCreate struct {
	s  *FragmentStore
	in appconfig.FragmentCreateInput
}

func (w fragmentCreate) Requirement() rbac.Requirement {
	if w.in.Scope == nil {
		return rbac.GlobalRequirement{Op: appconfig.FragmentCreateOperation()}
	}
	return rbac.ScopeRequirement{Op: appconfig.FragmentScopedCreateOperation(), Scopes: []entity.RuntimeID{w.in.Scope.Runtime()}}
}

func (w fragmentCreate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (appconfig.Fragment, error) {
	if err := w.in.Validate(); err != nil {
		return appconfig.Fragment{}, err
	}
	def, err := w.s.definitionID(ctx, tx, w.in)
	if err != nil {
		return appconfig.Fragment{}, err
	}
	created, err := row.Create(ctx, w.s.graph, tx, fragmentCreator{s: w.s, in: w.in, def: def})
	if err != nil {
		return appconfig.Fragment{}, err
	}
	return created, nil
}

func (fragmentCreate) AuditTargets(f appconfig.Fragment) []entity.RuntimeID {
	return []entity.RuntimeID{f.ID.Runtime()}
}

// definitionID resolves the definition the input names.
func (s *FragmentStore) definitionID(ctx context.Context, tx pgx.Tx, in appconfig.FragmentCreateInput) (entity.AppConfigDefinitionID, error) {
	if in.DefinitionID != nil {
		return *in.DefinitionID, nil
	}
	ids, err := s.q.LookupAppConfigDefinitionIDByName(ctx, tx, *in.Name)
	if err != nil {
		return entity.AppConfigDefinitionID{}, db.TranslateError(err, appconfig.DefinitionType(), errcode.Create)
	}
	if len(ids) == 0 {
		return entity.AppConfigDefinitionID{}, errcode.NewEntity(appconfig.FragmentType(), errcode.Create, errcode.InvalidInput).WithMsg("no app config definition has the name")
	}
	return ids[0], nil
}

// fragmentCreator is the row.EntityCreator of a fragment.
type fragmentCreator struct {
	s   *FragmentStore
	in  appconfig.FragmentCreateInput
	def entity.AppConfigDefinitionID
}

func (c fragmentCreator) Insert(ctx context.Context, tx pgx.Tx) (appconfig.Fragment, error) {
	p := sqlgen.CreateAppConfigFragmentParams{DefinitionID: c.def, ScopeType: string(c.in.ScopeType()), Settings: c.in.Settings}
	if c.in.Scope != nil {
		p.ScopeID = uuid.NullUUID{UUID: c.in.Scope.ID, Valid: true}
	}
	got, err := c.s.q.CreateAppConfigFragment(ctx, tx, p)
	if err != nil {
		return appconfig.Fragment{}, db.TranslateError(err, appconfig.FragmentType(), errcode.Create)
	}
	return fragmentRow(got).fragment(), nil
}

func (fragmentCreator) Target(f appconfig.Fragment) entity.RuntimeID { return f.ID.Runtime() }

func (c fragmentCreator) CreatedIn(appconfig.Fragment) []entity.RuntimeID {
	if c.in.Scope == nil {
		return []entity.RuntimeID{c.s.global}
	}
	return []entity.RuntimeID{c.in.Scope.Runtime()}
}

func (c fragmentCreator) Preconditions() []row.Precondition {
	return []row.Precondition{writeAllowed{q: c.s.q, def: c.def, scope: c.in.ScopeType()}}
}

// writeAllowed is violated when the definition has no allow list item for the scope type.
type writeAllowed struct {
	q     *sqlgen.Queries
	def   entity.AppConfigDefinitionID
	scope appconfig.ScopeType
}

func (p writeAllowed) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	found, err := p.q.AppConfigAllowListItemExists(ctx, tx, sqlgen.AppConfigAllowListItemExistsParams{DefinitionID: p.def, ScopeType: string(p.scope)})
	if err != nil {
		return false, db.TranslateError(err, appconfig.FragmentType(), errcode.Create)
	}
	return !found, nil
}

func (writeAllowed) Err() error {
	return errcode.NewEntity(appconfig.FragmentType(), errcode.Create, errcode.InvalidInput).
		WithMsg("the definition has no allow list item for the scope type")
}

// Purge deletes the row with what hangs on it and the graph nodes, in one transaction.
func (s *FragmentStore) Purge(ctx context.Context, id entity.AppConfigFragmentID) (appconfig.Fragment, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each row of ids; an item that fails is in Failed.
func (s *FragmentStore) PartialBulkPurge(ctx context.Context, ids []entity.AppConfigFragmentID) (query.Partial[entity.AppConfigFragmentID, appconfig.Fragment], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

// fragmentPurger is the row.Purger of a fragment.
type fragmentPurger struct {
	s  *FragmentStore
	id entity.AppConfigFragmentID
}

func (p fragmentPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteAppConfigFragment(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, appconfig.FragmentType(), errcode.Purge)
	}
	return n > 0, nil
}

func (p fragmentPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (fragmentPurger) Guards() []row.Guard { return nil }

func (fragmentPurger) Conflicts() []row.Conflict { return nil }

// GlobalSearch searches the fragments of the whole table.
func (s *FragmentStore) GlobalSearch(ctx context.Context, in appconfig.FragmentSearchInput) (query.Result[appconfig.Fragment], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

func (fragmentRows) SearchOp() rbac.GlobalOp { return appconfig.FragmentSearchOperation() }

func (r fragmentRows) Searcher() *search.Searcher[appconfig.Fragment] { return r.s.searcher }

func (r fragmentRows) SearchQuery(in appconfig.FragmentSearchInput) (search.Query, error) {
	return r.s.searchQuery(in, nil)
}

// Fill sets the name of the definition of each fragment of a page.
func (r fragmentRows) Fill(ctx context.Context, tx pgx.Tx, items []appconfig.Fragment) error {
	return r.s.fillNames(ctx, tx, items)
}

func (s *FragmentStore) searchQuery(in appconfig.FragmentSearchInput, readable *[]entity.AppConfigDefinitionID) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: fragmentFilterCond(in.Filter, readable), Order: order, Page: in.Page, Columns: fragmentColumns(), Skip: in.Skip}, nil
}

// ScopedSearch searches the fragments of one domain or user.
func (s *FragmentStore) ScopedSearch(ctx context.Context, in appconfig.FragmentScopedSearchInput) (query.Result[appconfig.Fragment], error) {
	return pipeline.Read(ctx, s.std.Pipeline, fragmentSearch{s: s, in: in.FragmentSearchInput, scope: in.Scope})
}

type fragmentSearch struct {
	s     *FragmentStore
	in    appconfig.FragmentSearchInput
	scope appconfig.FragmentScope
}

func (r fragmentSearch) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: appconfig.FragmentScopedSearchOperation(), Scopes: []entity.RuntimeID{r.scope.Runtime()}}
}

func (fragmentSearch) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r fragmentSearch) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[appconfig.Fragment], error) {
	readable, err := r.s.readableDefinitions(ctx, tx, r.in.Filter)
	if err != nil {
		return query.Result[appconfig.Fragment]{}, err
	}
	q, err := r.s.searchQuery(r.in, readable)
	if err != nil {
		return query.Result[appconfig.Fragment]{}, err
	}
	q.Where = search.And(q.Where, search.Eq(schema.AppConfigFragmentsScopeType, string(g.Scopes[0].Type)))
	res, err := r.s.searcher.Scoped(ctx, tx, g.Scopes, q)
	if err != nil {
		return res, err
	}
	return res, r.s.fillNames(ctx, tx, res.Items)
}

// readableDefinitions returns the definitions the acting user may read when the filter, or a
// filter nested in it, has a condition on the definition of the fragment, and nil otherwise or
// when the user reads every definition (a superadmin, a monitor). The relation then keeps these
// definitions only, so a definition the user may not read does not decide the result.
func (s *FragmentStore) readableDefinitions(ctx context.Context, tx pgx.Tx, f appconfig.FragmentFilter) (*[]entity.AppConfigDefinitionID, error) {
	if !hasDefinition(f) {
		return nil, nil
	}
	op := appconfig.DefinitionBulkGetOperation()
	all, err := s.std.Pipeline.Gate.Unrestricted(ctx, op.Operation)
	if err != nil || all {
		return nil, err
	}
	ids, err := s.q.ListAppConfigDefinitionIDs(ctx, tx)
	if err != nil {
		return nil, db.TranslateError(err, appconfig.FragmentType(), errcode.Search)
	}
	targets := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		targets[i] = id.Runtime()
	}
	decision, err := s.std.Pipeline.Gate.Bulk(ctx, tx, op, targets)
	if err != nil {
		return nil, err
	}
	allowed := make([]entity.AppConfigDefinitionID, 0, len(decision.Allowed))
	for _, t := range decision.Allowed {
		id, err := entity.As[entity.AppConfigDefinitionKind](t)
		if err != nil {
			return nil, errcode.NewEntity(appconfig.FragmentType(), errcode.Search, errcode.Internal).Wrap(err)
		}
		allowed = append(allowed, id)
	}
	return &allowed, nil
}

// hasDefinition reports whether the filter or a filter nested in it has a condition on the
// definition.
func hasDefinition(f appconfig.FragmentFilter) bool {
	if f.Definition != nil {
		return true
	}
	for _, list := range [][]appconfig.FragmentFilter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if hasDefinition(n) {
				return true
			}
		}
	}
	return false
}

// ReadMerged returns the settings of each name, merged over the public fragments, the
// fragments of the domain of the acting user and those of the acting user, by the rank of the
// allow list items. A name with no definition or no fragment is `{}`. It reads from the
// standby, records no audit entry and decides the permission in the user scope of the acting
// user.
func (s *FragmentStore) ReadMerged(ctx context.Context, names []string) ([]appconfig.Merged, error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(appconfig.FragmentType(), errcode.Read, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Read(ctx, s.std.Pipeline, mergedRead{s: s, names: names, user: u})
}

// ReadPublic returns the settings of each name from the public fragments only, for a caller
// that has no identity: no gate decides it and no audit entry is recorded. The public rows
// have no scope id, so the statement of PublicSearch (a scope id equal to the public singleton)
// does not match them: the read is a merge query of the public fragments.
func (s *FragmentStore) ReadPublic(ctx context.Context, names []string) ([]appconfig.Merged, error) {
	return pipeline.ReadPublic(ctx, s.std.Pipeline, publicRead{s: s, names: names})
}

type publicRead struct {
	s     *FragmentStore
	names []string
}

func (publicRead) Operation() rbac.Operation { return appconfig.FragmentPublicReadOperation() }

func (publicRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]appconfig.Merged, error) {
	return r.s.readPublicMerged(ctx, tx, r.names)
}

type mergedRead struct {
	s     *FragmentStore
	names []string
	user  requestctx.ActorUser
}

func (r mergedRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: appconfig.FragmentMergedReadOperation(), Scopes: []entity.RuntimeID{r.user.ID.Runtime()}}
}

func (mergedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r mergedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]appconfig.Merged, error) {
	return r.s.readMerged(ctx, tx, r.names, mergeScopes{domain: r.user.DomainID.UUID(), user: r.user.ID.UUID()})
}

// mergeScopes are the domain and the user whose fragments join the public ones.
type mergeScopes struct{ domain, user uuid.UUID }

// readMerged merges the public fragments with those of the domain and the user of scopes.
func (s *FragmentStore) readMerged(ctx context.Context, tx pgx.Tx, names []string, scopes mergeScopes) ([]appconfig.Merged, error) {
	if err := appconfig.ValidateMergedNames(names); err != nil {
		return nil, err
	}
	rows, err := s.q.ReadAppConfigFragmentsToMerge(ctx, tx, sqlgen.ReadAppConfigFragmentsToMergeParams{
		Names: names, DomainID: scopes.domain, UserID: scopes.user,
	})
	if err != nil {
		return nil, db.TranslateError(err, appconfig.FragmentType(), errcode.Read)
	}
	layers := make([]layer, len(rows))
	for i, row := range rows {
		layers[i] = layer{name: row.Name, settings: row.Settings}
	}
	return mergeLayers(names, layers)
}

// readPublicMerged merges the public fragments only.
func (s *FragmentStore) readPublicMerged(ctx context.Context, tx pgx.Tx, names []string) ([]appconfig.Merged, error) {
	if err := appconfig.ValidateMergedNames(names); err != nil {
		return nil, err
	}
	rows, err := s.q.ReadPublicAppConfigFragmentsToMerge(ctx, tx, names)
	if err != nil {
		return nil, db.TranslateError(err, appconfig.FragmentType(), errcode.Read)
	}
	layers := make([]layer, len(rows))
	for i, row := range rows {
		layers[i] = layer{name: row.Name, settings: row.Settings}
	}
	return mergeLayers(names, layers)
}

type layer struct {
	name     string
	settings []byte
}

// mergeLayers merges the layers of each name, in the order they come, and answers the names
// in the order asked.
func mergeLayers(names []string, layers []layer) ([]appconfig.Merged, error) {
	by := make(map[string][][]byte, len(names))
	for _, l := range layers {
		by[l.name] = append(by[l.name], l.settings)
	}
	out := make([]appconfig.Merged, len(names))
	for i, name := range names {
		merged, err := appconfig.MergeSettings(by[name])
		if err != nil {
			return nil, errcode.NewEntity(appconfig.FragmentType(), errcode.Read, errcode.Internal).Wrap(err)
		}
		out[i] = appconfig.Merged{Name: name, Settings: merged}
	}
	return out, nil
}
