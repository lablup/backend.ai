package namespacestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ProjectRelations is the answer of a partial bulk link, unlink or read: the pairs it
// answered for, in the order named, and the pairs it did not, each with the reason.
type ProjectRelations = query.Partial[registrynamespace.ProjectRelation, registrynamespace.ProjectRelation]

// ProjectStore runs the operations of the relation of projects and container registry
// namespaces. Get it with Store.Projects.
type ProjectStore struct {
	s *Store
}

// Projects returns the store of the relation of projects and namespaces.
func (s *Store) Projects() *ProjectStore { return &ProjectStore{s: s} }

// projectChange is a link, an unlink or a change of the default of a pair.
type projectChange int

const (
	projectLink projectChange = iota
	projectUnlink
	projectDefault
)

// Link relates one project and one namespace. The permission is asked of both ends. A project
// or a namespace that does not exist is not found. A pair that is related already, a project
// or a namespace whose purge is requested or under way, and `IsDefault` for a project that has
// another default are conflicts.
func (p *ProjectStore) Link(ctx context.Context, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	return pipeline.Write(ctx, p.s.std.Pipeline, projectWrite{s: p.s, item: item, change: projectLink})
}

// Unlink unrelates one project and one namespace and answers the pair it removed. The
// permission and the failures are those of Link, and a pair that is not related is not found.
func (p *ProjectStore) Unlink(ctx context.Context, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	return pipeline.Write(ctx, p.s.std.Pipeline, projectWrite{s: p.s, item: item, change: projectUnlink})
}

// UpdateDefault sets or clears the default of a relation. The permission is asked of both ends
// (UPDATE). With IsDefault true the earlier default of the project is cleared in the same
// transaction. A pair that is not related is not found.
func (p *ProjectStore) UpdateDefault(ctx context.Context, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	return pipeline.Write(ctx, p.s.std.Pipeline, projectWrite{s: p.s, item: item, change: projectDefault})
}

// projectWrite is the write of Link, Unlink and UpdateDefault.
type projectWrite struct {
	s      *Store
	item   registrynamespace.ProjectRelation
	change projectChange
}

func (w projectWrite) Requirement() rbac.Requirement {
	ends := w.item.Ends()
	return rbac.RelationRequirement{Op: projectRelationOp(w.change), Ends: ends[:]}
}

func projectRelationOp(c projectChange) rbac.RelationOp {
	switch c {
	case projectUnlink:
		return registrynamespace.UnlinkProjectOperation()
	case projectDefault:
		return registrynamespace.UpdateProjectOperation()
	case projectLink:
	}
	return registrynamespace.LinkProjectOperation()
}

func (w projectWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registrynamespace.ProjectRelation, error) {
	return w.s.applyProject(ctx, tx, w.item, w.change)
}

// applyProject links, unlinks or changes the default of one pair in the transaction.
func (s *Store) applyProject(ctx context.Context, tx pgx.Tx, item registrynamespace.ProjectRelation, change projectChange) (registrynamespace.ProjectRelation, error) {
	code := projectRelationOp(change).CodeOperation
	if err := s.checkProjectEnds(ctx, tx, code, item); err != nil {
		return item, err
	}
	switch change {
	case projectLink:
		return s.linkProject(ctx, tx, code, item)
	case projectUnlink:
		deleted, err := row.PurgeRelation(ctx, s.graph, tx, projectRelationPurge{q: s.q, code: code, item: item})
		if err != nil {
			return item, err
		}
		if !deleted {
			return item, registrynamespace.NotRelated(code)
		}
		return item, nil
	case projectDefault:
		return s.setProjectDefault(ctx, tx, code, item)
	}
	return item, nil
}

func (s *Store) linkProject(ctx context.Context, tx pgx.Tx, code errcode.Operation, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	if item.IsDefault {
		if err := s.checkDefaultFree(ctx, tx, code, item); err != nil {
			return item, err
		}
	}
	inserted, err := row.CreateRelation(ctx, s.graph, tx, projectRelationCreate{q: s.q, code: code, item: item})
	if err != nil {
		return item, err
	}
	if !inserted {
		return item, registrynamespace.RelatedAlready(code)
	}
	return item, nil
}

func (s *Store) setProjectDefault(ctx context.Context, tx pgx.Tx, code errcode.Operation, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	if item.IsDefault {
		if err := s.lockProjectDefault(ctx, tx, code, item); err != nil {
			return item, err
		}
	}
	_, found, err := db.Optional(s.q.GetProjectRegistryRelation(ctx, tx, sqlgen.GetProjectRegistryRelationParams{ProjectID: item.ProjectID, NamespaceID: item.NamespaceID}))
	if err != nil {
		return item, db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	if !found {
		return item, registrynamespace.NotRelated(code)
	}
	if item.IsDefault {
		if _, err := s.q.ClearProjectDefaults(ctx, tx, sqlgen.ClearProjectDefaultsParams{ProjectID: item.ProjectID, NamespaceID: item.NamespaceID}); err != nil {
			return item, db.TranslateError(err, registrynamespace.ProjectType(), code)
		}
	}
	if _, err := s.q.SetProjectRegistryDefault(ctx, tx, sqlgen.SetProjectRegistryDefaultParams{
		IsDefault: item.IsDefault, ProjectID: item.ProjectID, NamespaceID: item.NamespaceID,
	}); err != nil {
		return item, db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	return item, nil
}

// lockProjectDefault locks the project row, so two changes of its default registry run one
// after the other.
func (s *Store) lockProjectDefault(ctx context.Context, tx pgx.Tx, code errcode.Operation, item registrynamespace.ProjectRelation) error {
	if _, err := s.q.LockProjectForDefault(ctx, tx, item.ProjectID); err != nil {
		return db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	return nil
}

// checkDefaultFree returns a conflict when the project has a default other than the namespace.
func (s *Store) checkDefaultFree(ctx context.Context, tx pgx.Tx, code errcode.Operation, item registrynamespace.ProjectRelation) error {
	if err := s.lockProjectDefault(ctx, tx, code, item); err != nil {
		return err
	}
	taken, err := s.q.ProjectHasOtherDefault(ctx, tx, sqlgen.ProjectHasOtherDefaultParams{ProjectID: item.ProjectID, NamespaceID: item.NamespaceID})
	if err != nil {
		return db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	if taken {
		return registrynamespace.DefaultTaken(code)
	}
	return nil
}

// checkProjectEnds returns NotFound for a project or a namespace that does not exist and a
// conflict for one whose purge is requested or under way. A soft deleted project is accepted.
func (s *Store) checkProjectEnds(ctx context.Context, tx pgx.Tx, code errcode.Operation, item registrynamespace.ProjectRelation) error {
	project, found, err := db.Optional(s.q.GetProjectForRelation(ctx, tx, item.ProjectID))
	if err != nil {
		return db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	if !found {
		return registrynamespace.ProjectNotFound(code, item.ProjectID)
	}
	if err := registrynamespace.CheckProjectLinkable(code, lifecycle.State(project.State), lifecycle.DesiredState(project.DesiredState.String)); err != nil {
		return err
	}
	ns, found, err := db.Optional(s.q.GetContainerRegistryNamespace(ctx, tx, item.NamespaceID))
	if err != nil {
		return db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	if !found {
		return registrynamespace.NamespaceNotFound(code, item.NamespaceID)
	}
	return registrynamespace.CheckNamespaceLinkable(code, lifecycle.State(ns.State), lifecycle.DesiredState(ns.DesiredState.String))
}

// projectRelationCreate is the row.RelationCreator of one row of
// project_container_registry_relations. The project is the scope and the namespace the target.
type projectRelationCreate struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item registrynamespace.ProjectRelation
}

func (c projectRelationCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.q.InsertProjectRegistryRelation(ctx, tx, sqlgen.InsertProjectRegistryRelationParams{
		ProjectID: c.item.ProjectID, NamespaceID: c.item.NamespaceID, IsDefault: c.item.IsDefault,
	})
	if err != nil {
		return false, db.TranslateError(err, registrynamespace.ProjectType(), c.code)
	}
	return n == 1, nil
}

func (c projectRelationCreate) Pair() row.Pair {
	return row.Pair{Scope: c.item.ProjectID.Runtime(), Target: c.item.NamespaceID.Runtime()}
}

func (projectRelationCreate) Preconditions() []row.Precondition { return nil }

// projectRelationPurge is the row.RelationPurger of the same row.
type projectRelationPurge struct {
	q    *sqlgen.Queries
	code errcode.Operation
	item registrynamespace.ProjectRelation
}

func (p projectRelationPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteProjectRegistryRelation(ctx, tx, sqlgen.DeleteProjectRegistryRelationParams{ProjectID: p.item.ProjectID, NamespaceID: p.item.NamespaceID})
	if err != nil {
		return false, db.TranslateError(err, registrynamespace.ProjectType(), p.code)
	}
	return n == 1, nil
}

func (p projectRelationPurge) Pair() row.Pair {
	return row.Pair{Scope: p.item.ProjectID.Runtime(), Target: p.item.NamespaceID.Runtime()}
}

func (projectRelationPurge) Conflicts() []row.Conflict { return nil }

// BulkGet reads the relation of each pair named. The permission is asked of both ends of each
// pair, and a pair with a refused end, or that is not related, is in Failed with Forbidden or
// NotFound; the other pairs are answered with their default. It reads from the primary and
// records no audit entry. At least one pair and each once.
func (p *ProjectStore) BulkGet(ctx context.Context, items []registrynamespace.ProjectRelation) (ProjectRelations, error) {
	return pipeline.ReadBulk(ctx, p.s.std.Pipeline, bulkGetProjects{projectPairs: items, s: p.s})
}

// projectPairs is the items of a bulk operation on relations: each item is one pair, and its
// ends are the project and the namespace.
type projectPairs []registrynamespace.ProjectRelation

func (p projectPairs) Items() []registrynamespace.ProjectRelation { return p }

func (projectPairs) Targets(item registrynamespace.ProjectRelation) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

// bulkGetProjects is the read of ProjectStore.BulkGet.
type bulkGetProjects struct {
	projectPairs
	s *Store
}

func (bulkGetProjects) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: registrynamespace.BulkGetProjectsOperation(), Kind: rbac.BulkRelations}
}

func (bulkGetProjects) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetProjects) Read(ctx context.Context, tx pgx.Tx, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	code := registrynamespace.BulkGetProjectsOperation().CodeOperation
	isDefault, found, err := db.Optional(r.s.q.GetProjectRegistryRelation(ctx, tx, sqlgen.GetProjectRegistryRelationParams{ProjectID: item.ProjectID, NamespaceID: item.NamespaceID}))
	if err != nil {
		return item, db.TranslateError(err, registrynamespace.ProjectType(), code)
	}
	if !found {
		return item, registrynamespace.NotRelated(code)
	}
	item.IsDefault = isDefault
	return item, nil
}

// PartialBulkLink relates each project and namespace pair named and answers for each pair.
// The permission is asked of the project and of the namespace of each pair, and a pair with a
// refused end is in Failed with Forbidden. A pair that is related already, a missing end, an
// end whose purge is requested and a second default of a project are in Failed and the other
// pairs are processed. At least one pair and at most MaxBulkItems, each pair once.
func (p *ProjectStore) PartialBulkLink(ctx context.Context, items []registrynamespace.ProjectRelation) (ProjectRelations, error) {
	return p.s.projectBulk(ctx, bulkProjects{projectPairs: items, s: p.s, change: projectLink})
}

// PartialBulkUnlink unrelates each project and namespace pair named and answers for each pair.
// The permission and the failures are those of PartialBulkLink, and a pair that is not related
// is not found.
func (p *ProjectStore) PartialBulkUnlink(ctx context.Context, items []registrynamespace.ProjectRelation) (ProjectRelations, error) {
	return p.s.projectBulk(ctx, bulkProjects{projectPairs: items, s: p.s, change: projectUnlink})
}

func (s *Store) projectBulk(ctx context.Context, w bulkProjects) (ProjectRelations, error) {
	if err := registrynamespace.ValidateProjectRelations(w.Requirement().Op.CodeOperation, w.projectPairs); err != nil {
		return ProjectRelations{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

// bulkProjects is the write of ProjectStore.PartialBulkLink and ProjectStore.PartialBulkUnlink.
type bulkProjects struct {
	projectPairs
	s      *Store
	change projectChange
}

func (w bulkProjects) Requirement() rbac.BulkRequirement {
	op := registrynamespace.PartialBulkLinkProjectsOperation()
	if w.change == projectUnlink {
		op = registrynamespace.PartialBulkUnlinkProjectsOperation()
	}
	return rbac.BulkRequirement{Op: op, Kind: rbac.BulkRelations}
}

func (w bulkProjects) Write(ctx context.Context, tx pgx.Tx, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error) {
	return w.s.applyProject(ctx, tx, item, w.change)
}

// GlobalSearch searches the relations of projects and namespaces of the whole table (a
// superadmin or a monitor). It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry. The order is the project id, then the
// namespace id.
func (p *ProjectStore) GlobalSearch(ctx context.Context, in registrynamespace.ProjectSearchInput) (query.Result[registrynamespace.ProjectRelation], error) {
	return standard.GlobalSearch(ctx, p.s.std, projectRows{s: p.s}, in)
}

// projectRows is the relation table of projects and namespaces as standard.GlobalSearch sees it.
type projectRows struct {
	s *Store
}

func (projectRows) SearchOp() rbac.GlobalOp { return registrynamespace.SearchProjectsOperation() }

func (r projectRows) Searcher() *search.Searcher[registrynamespace.ProjectRelation] {
	return r.s.projectSearcher
}

func (projectRows) SearchQuery(in registrynamespace.ProjectSearchInput) (search.Query, error) {
	return search.Query{Where: projectFilterCond(in.Filter), Page: in.Page, Columns: projectColumns(), Skip: in.Skip}, nil
}

func projectColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ProjectContainerRegistryRelationsProjectID, schema.ProjectContainerRegistryRelationsNamespaceID,
		schema.ProjectContainerRegistryRelationsIsDefault,
	}
}

// projectScanner reads a row of the project and namespace relations.
type projectScanner struct{}

func (projectScanner) Scan(r search.Row) (registrynamespace.ProjectRelation, error) {
	var rel registrynamespace.ProjectRelation
	err := r.Scan(&rel.ProjectID, &rel.NamespaceID, &rel.IsDefault)
	return rel, err
}

// projectFilterCond turns a filter of the relations into a condition: the conditions that
// are set apply together.
func projectFilterCond(f registrynamespace.ProjectFilter) search.Cond {
	var cs []search.Cond
	if f.ProjectID != nil {
		cs = append(cs, uuidCond(schema.ProjectContainerRegistryRelationsProjectID, *f.ProjectID))
	}
	if f.NamespaceID != nil {
		cs = append(cs, uuidCond(schema.ProjectContainerRegistryRelationsNamespaceID, *f.NamespaceID))
	}
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.ProjectContainerRegistryRelationsIsDefault, *f.IsDefault))
	}
	if f.And != nil {
		cs = append(cs, search.And(projectFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(projectFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(projectFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func projectFilterConds(fs []registrynamespace.ProjectFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = projectFilterCond(f)
	}
	return out
}

// ProjectLists is the answer of the list of the relations under several projects: one page for
// each project the acting user may read, and the projects it may not in Failed.
type ProjectLists = query.Partial[entity.ProjectID, registrynamespace.ProjectList]

// NamespaceProjectLists is the answer of the list of the relations under several namespaces.
type NamespaceProjectLists = query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.NamespaceProjectList]

// ListByProject reads one page of the relations under each project of in.Projects in one
// statement: the filter, the page and the skip apply to each project on its own. The permission
// is asked of each project (READ), and a project the acting user may not read is in Failed with
// Forbidden. A relation whose namespace the acting user may not read is left out, as if it did
// not exist, before the page is cut. The order is the namespace id. It reads from the standby
// when the standby replayed the write positions of the request and records no audit entry.
func (p *ProjectStore) ListByProject(ctx context.Context, in registrynamespace.ProjectListInput) (ProjectLists, error) {
	return pipeline.ReadNested(ctx, p.s.std.Pipeline, projectListRead{s: p.s, in: in})
}

// projectListRead is the read of ProjectStore.ListByProject.
type projectListRead struct {
	s  *Store
	in registrynamespace.ProjectListInput
}

func (projectListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: registrynamespace.ListProjectRegistriesOperation()}
}

func (projectListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r projectListRead) Parents() []entity.ProjectID { return r.in.Projects }

func (r projectListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := narrowing(r.in.Filter.NamespaceID)
	related, err := r.s.q.ListRelatedProjectNamespaces(ctx, tx, sqlgen.ListRelatedProjectNamespacesParams{ProjectIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.ProjectType(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(related))
	for i, id := range related {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r projectListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ProjectID, readable pipeline.Readable) ([]registrynamespace.ProjectList, error) {
	where, err := readableCond(projectFilterCond(r.in.Filter), readable, schema.ProjectContainerRegistryRelationsNamespaceID)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.projectSearcher, tx, search.Partition[registrynamespace.ProjectRelation, entity.ProjectID]{
		Parents:   parents,
		Column:    schema.ProjectContainerRegistryRelationsProjectID,
		Query:     search.Query{Where: where, Page: r.in.Page, Columns: projectColumns(), Skip: r.in.Skip},
		ParentKey: relationProject{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]registrynamespace.ProjectList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[registrynamespace.ProjectRelation]{Items: []registrynamespace.ProjectRelation{}}
		}
		out[i] = registrynamespace.ProjectList{ProjectID: p, Page: page}
	}
	return out, nil
}

// readableCond is the filter and the condition that keeps the relations whose end in col the
// acting user may read.
func readableCond[K entity.Kind](where search.Cond, readable pipeline.Readable, col schema.Col[entity.ID[K]]) (search.Cond, error) {
	if readable.All {
		return where, nil
	}
	ids := make([]entity.ID[K], 0, len(readable.IDs))
	for _, r := range readable.IDs {
		id, err := entity.As[K](r)
		if err != nil {
			return search.Cond{}, err
		}
		ids = append(ids, id)
	}
	return search.And(where, search.In(col, ids)), nil
}

// narrowing returns the ids an id filter of a list names, so the targets the gate checks are
// only the candidates the filter can keep: the ids it asks for (empty for all) and the ids it
// excludes, never nil (a nil array is NULL in SQL). The filter still applies in the page statement.
func narrowing(f *query.UUIDFilter) (only, except []uuid.UUID) {
	only, except = []uuid.UUID{}, []uuid.UUID{}
	if f == nil {
		return only, except
	}
	switch {
	case f.Equals != nil:
		only = []uuid.UUID{*f.Equals}
	case len(f.In) > 0:
		only = f.In
	}
	if f.NotEquals != nil {
		except = append(except, *f.NotEquals)
	}
	return only, append(except, f.NotIn...)
}

// relationProject names the project of a relation row of a partitioned search.
type relationProject struct{}

func (relationProject) ParentOf(r registrynamespace.ProjectRelation) entity.ProjectID {
	return r.ProjectID
}

// relationNamespace names the namespace of a relation row of a partitioned search.
type relationNamespace struct{}

func (relationNamespace) ParentOf(r registrynamespace.ProjectRelation) entity.ContainerRegistryNamespaceID {
	return r.NamespaceID
}

// ListByNamespace reads one page of the relations under each namespace of in.Namespaces in one
// statement, as ListByProject does under projects. The permission is asked of each namespace
// (READ), and a relation whose project the acting user may not read is left out. The order is
// the project id.
func (p *ProjectStore) ListByNamespace(ctx context.Context, in registrynamespace.NamespaceProjectListInput) (NamespaceProjectLists, error) {
	return pipeline.ReadNested(ctx, p.s.std.Pipeline, namespaceListRead{s: p.s, in: in})
}

// namespaceListRead is the read of ProjectStore.ListByNamespace.
type namespaceListRead struct {
	s  *Store
	in registrynamespace.NamespaceProjectListInput
}

func (namespaceListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: registrynamespace.ListNamespaceProjectsOperation()}
}

func (namespaceListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r namespaceListRead) Parents() []entity.ContainerRegistryNamespaceID { return r.in.Namespaces }

func (r namespaceListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryNamespaceID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := narrowing(r.in.Filter.ProjectID)
	related, err := r.s.q.ListRelatedNamespaceProjects(ctx, tx, sqlgen.ListRelatedNamespaceProjectsParams{NamespaceIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(related))
	for i, id := range related {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r namespaceListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryNamespaceID, readable pipeline.Readable) ([]registrynamespace.NamespaceProjectList, error) {
	where, err := readableCond(projectFilterCond(r.in.Filter), readable, schema.ProjectContainerRegistryRelationsProjectID)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.projectSearcher, tx, search.Partition[registrynamespace.ProjectRelation, entity.ContainerRegistryNamespaceID]{
		Parents:   parents,
		Column:    schema.ProjectContainerRegistryRelationsNamespaceID,
		Query:     search.Query{Where: where, Page: r.in.Page, Columns: projectColumns(), Skip: r.in.Skip},
		ParentKey: relationNamespace{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]registrynamespace.NamespaceProjectList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[registrynamespace.ProjectRelation]{Items: []registrynamespace.ProjectRelation{}}
		}
		out[i] = registrynamespace.NamespaceProjectList{NamespaceID: p, Page: page}
	}
	return out, nil
}
