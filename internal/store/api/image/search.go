package imagestore

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the images of the whole table (a superadmin or a monitor). A filter
// with no state condition, nested ones included, returns the ready images only. It reads from
// the standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry. The resource limits of the page are read by imageRows.Fill.
func (s *Store) GlobalSearch(ctx context.Context, in image.SearchInput) (query.Result[image.Image], error) {
	return standard.GlobalSearch(ctx, s.std, imageRows{s: s}, in)
}

// ScopedSearch searches the images of the container registry namespaces named in the input.
// The permission is asked of each namespace (the bit for the image type in the namespace),
// and one refused namespace refuses the whole request. A filter with no state condition
// returns the ready images only, and a customized image only to the user who made it (a
// superadmin and a monitor read them all). It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, namespaces []entity.ContainerRegistryNamespaceID, in image.SearchInput) (query.Result[image.Image], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, namespaces: namespaces, in: in})
}

// scopedSearchRead is the read of ScopedSearch.
type scopedSearchRead struct {
	s          *Store
	namespaces []entity.ContainerRegistryNamespaceID
	in         image.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	scopes := make([]entity.RuntimeID, len(r.namespaces))
	for i, id := range r.namespaces {
		scopes[i] = id.Runtime()
	}
	return rbac.ScopeRequirement{Op: image.ScopedSearchOperation(), Scopes: scopes}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[image.Image], error) {
	if err := r.s.namespacesExist(ctx, tx, r.namespaces); err != nil {
		return query.Result[image.Image]{}, err
	}
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	q.Where = search.And(q.Where, personalCond(ctx))
	return r.s.run(ctx, tx, q, g.Scopes)
}

// namespacesExist answers not found when a namespace of the list does not exist. It runs
// after the permission check, so a refused request does not tell whether a namespace exists.
func (s *Store) namespacesExist(ctx context.Context, tx pgx.Tx, namespaces []entity.ContainerRegistryNamespaceID) error {
	ids := make([]uuid.UUID, len(namespaces))
	for i, id := range namespaces {
		ids[i] = id.UUID()
	}
	found, err := s.q.ExistingNamespaceIDs(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, image.EntityType(), errcode.Search)
	}
	have := make(map[entity.ContainerRegistryNamespaceID]bool, len(found))
	for _, id := range found {
		have[id] = true
	}
	for _, id := range namespaces {
		if !have[id] {
			return image.NamespaceNotFound()
		}
	}
	return nil
}

// PublicSearch searches the images of the public container registry namespaces (`is_global`).
// The permission is the bit for the image type in the public scope. A filter with no state
// condition returns the ready images only, and a customized image only to the user who made
// it. It reads from the standby when the standby replayed the write positions of the request
// and records no audit entry.
func (s *Store) PublicSearch(ctx context.Context, in image.SearchInput) (query.Result[image.Image], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in image.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: image.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.gate.PublicID()}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[image.Image], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	namespaces, err := r.s.q.ListPublicNamespaceIDs(ctx, tx)
	if err != nil {
		return query.Result[image.Image]{}, db.TranslateError(err, image.EntityType(), errcode.Search)
	}
	q.Where = search.And(q.Where, search.In(schema.ImagesNamespaceID, namespaces), personalCond(ctx))
	return r.s.run(ctx, tx, q, nil)
}

// SearchOfProject searches the images a project may use: the images of the public namespaces
// and of the namespaces related to the project and to its domain. The permission is the READ of
// the project; the namespaces are not asked, so the images of a namespace the caller may not
// read are returned. A filter with no state condition returns the ready images only, and a
// customized image only to the user who made it (a superadmin and a monitor read them all).
// It reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) SearchOfProject(ctx context.Context, id entity.ProjectID, in image.SearchInput) (query.Result[image.Image], error) {
	return pipeline.Read(ctx, s.std.Pipeline, projectSearchRead{s: s, project: id, in: in})
}

// projectSearchRead is the read of SearchOfProject.
type projectSearchRead struct {
	s       *Store
	project entity.ProjectID
	in      image.SearchInput
}

func (r projectSearchRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: project.SearchImagesOperation(), ID: r.project.Runtime()}
}

func (projectSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r projectSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[image.Image], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	q.Where = search.And(q.Where, projectNamespaceCond(r.project), personalCond(ctx))
	return r.s.run(ctx, tx, q, nil)
}

// projectNamespaceCond is the condition that the namespace of an image is public, related to
// the project or related to the domain of the project.
func projectNamespaceCond(id entity.ProjectID) search.Cond {
	return search.Or(
		search.Reach([]search.Link{{
			Child: schema.ContainerRegistryNamespacesID, Parent: schema.ImagesNamespaceID,
			Where: search.Eq(schema.ContainerRegistryNamespacesIsGlobal, true),
		}}, search.Cond{}),
		search.Reach([]search.Link{{
			Child: schema.ProjectContainerRegistryRelationsNamespaceID, Parent: schema.ImagesNamespaceID,
			Where: search.Eq(schema.ProjectContainerRegistryRelationsProjectID, id),
		}}, search.Cond{}),
		search.Reach([]search.Link{
			{Child: schema.DomainContainerRegistryRelationsNamespaceID, Parent: schema.ImagesNamespaceID},
			{Child: schema.ProjectsDomainID, Parent: schema.DomainContainerRegistryRelationsDomainID, Where: search.Eq(schema.ProjectsID, id)},
		}, search.Cond{}),
	)
}

// run runs a search of images (in the scopes, or global when there are none) and reads the
// resource limits of its page.
func (s *Store) run(ctx context.Context, tx pgx.Tx, q search.Query, scopes []entity.RuntimeID) (query.Result[image.Image], error) {
	var res query.Result[image.Image]
	var err error
	if scopes == nil {
		res, err = s.searcher.Global(ctx, tx, q)
	} else {
		res, err = s.searcher.Scoped(ctx, tx, scopes, q)
	}
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	if err := s.fillLimits(ctx, tx, res.Items); err != nil {
		return query.Result[image.Image]{}, err
	}
	return res, nil
}

// ListUnderNamespaces reads one page of the images under each namespace of in.Namespaces in
// one statement: the filter, the order, the page and the skip apply to each namespace on its
// own. The permission is asked of each namespace as a scope (the bit for the image type), and
// the list of a namespace the acting user may not read is empty, not an error. It answers one
// list per namespace, in request order. The customized images are left out as in ScopedSearch.
// It reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) ListUnderNamespaces(ctx context.Context, in image.NamespaceListInput) ([]image.NamespaceList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, namespaceListRead{s: s, in: in})
}

// namespaceListRead is the read of ListUnderNamespaces.
type namespaceListRead struct {
	s  *Store
	in image.NamespaceListInput
}

func (namespaceListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: image.NamespaceListOperation()}
}

func (namespaceListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r namespaceListRead) Parents() []entity.ContainerRegistryNamespaceID { return r.in.Namespaces }

func (namespaceListRead) Empty(parent entity.ContainerRegistryNamespaceID) image.NamespaceList {
	return image.NamespaceList{NamespaceID: parent, Page: query.Result[image.Image]{Items: []image.Image{}}}
}

func (r namespaceListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]image.NamespaceList, error) {
	s := r.s
	parents := make([]entity.ContainerRegistryNamespaceID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.ContainerRegistryNamespaceKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(image.EntityType(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	q, err := s.searchQuery(r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	q.Where = search.And(q.Where, personalCond(ctx))
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[image.Image, entity.ContainerRegistryNamespaceID]{
		Parents:   parents,
		Column:    schema.ImagesNamespaceID,
		Query:     q,
		ParentKey: imageNamespace{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]image.NamespaceList, len(parents))
	lists := make([][]image.Image, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[image.Image]{Items: []image.Image{}}
		}
		out[i] = image.NamespaceList{NamespaceID: p, Page: page}
		lists[i] = out[i].Page.Items
	}
	if err := s.fillLimits(ctx, tx, lists...); err != nil {
		return nil, err
	}
	return out, nil
}

// imageNamespace names the namespace of an image row of a partitioned search.
type imageNamespace struct{}

func (imageNamespace) ParentOf(img image.Image) entity.ContainerRegistryNamespaceID {
	return img.NamespaceID
}

// ListAliases reads one page of the aliases under each image of in.Images in one statement:
// the filter, the page and the skip apply to each image on its own. The permission is asked
// of each image (READ), and an image the acting user may not read is in Failed with
// Forbidden. An image with no alias has an empty page. The order is the alias. It reads from
// the standby when the standby replayed the write positions of the request and records no
// audit entry.
func (s *Store) ListAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, aliasListRead{s: s, in: in})
}

// GetAliases is ListAliases read from the primary, for the by-id loader of the alias node: a
// node answers what was just written.
func (s *Store) GetAliases(ctx context.Context, in image.AliasListInput) (query.Partial[entity.ImageID, image.AliasList], error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, aliasListRead{s: s, in: in, primary: true})
}

// aliasListRead is the read of ListAliases.
type aliasListRead struct {
	s       *Store
	in      image.AliasListInput
	primary bool
}

func (aliasListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: image.ListAliasesOperation()}
}

func (r aliasListRead) ReadTarget() db.ReadTarget {
	if r.primary {
		return db.ReadPrimary
	}
	return db.ReadStandby
}

func (r aliasListRead) Parents() []entity.ImageID { return r.in.Images }

// Targets is none: an alias is a field of its image, and the bit on the image decides the
// page.
func (aliasListRead) Targets(context.Context, pgx.Tx, []entity.ImageID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r aliasListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ImageID, _ pipeline.Readable) ([]image.AliasList, error) {
	s, in := r.s, r.in
	pages, err := search.Partitioned(ctx, s.aliasSearcher, tx, search.Partition[image.Alias, entity.ImageID]{
		Parents: parents,
		Column:  schema.ImageAliasesImageID,
		Query: search.Query{
			Where:   aliasFilterCond(in.Filter),
			Order:   []search.OrderBy{{Ref: search.Col(schema.ImageAliasesAlias), Direction: query.Asc}},
			Page:    in.Page,
			Columns: aliasColumns(),
			Skip:    in.Skip,
		},
		ParentKey: aliasImage{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]image.AliasList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[image.Alias]{Items: []image.Alias{}}
		}
		out[i] = image.AliasList{ImageID: p, Page: page}
	}
	return out, nil
}

// aliasImage names the image of an alias row of a partitioned search.
type aliasImage struct{}

func (aliasImage) ParentOf(a image.Alias) entity.ImageID { return a.ImageID }

// searchQuery is the query of a search input: the order, the default state and the columns.
func (s *Store) searchQuery(in image.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: s.withDefaultState(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// withDefaultState adds the condition state = ready to a filter that names no state, in the
// filter or in a filter nested in it.
func (s *Store) withDefaultState(f image.Filter) search.Cond {
	where := s.filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.ImagesState, string(lifecycle.StateReady)))
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func (s *Store) filterCond(f image.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ImagesID, *f.EntityID, false))
	}
	if f.NamespaceID != nil {
		cs = append(cs, uuidCond(schema.ImagesNamespaceID, *f.NamespaceID, false))
	}
	for _, m := range []struct {
		col schema.Col[string]
		f   *query.StringFilter
	}{
		{schema.ImagesName, f.Name}, {schema.ImagesRegistry, f.RegistryHost},
		{schema.ImagesImage, f.Image}, {schema.ImagesArchitecture, f.Architecture}, {schema.ImagesConfigDigest, f.ConfigDigest},
	} {
		if m.f != nil {
			cs = append(cs, search.Match(m.col, *m.f))
		}
	}
	// project, tag and accelerators may be NULL: a not operator matches those rows too.
	for _, m := range []struct {
		col schema.Col[string]
		f   *query.StringFilter
	}{
		{schema.ImagesProject, f.Project}, {schema.ImagesTag, f.Tag}, {schema.ImagesAccelerators, f.Accelerators},
	} {
		if m.f != nil {
			cs = append(cs, search.MatchNullable(m.col, *m.f))
		}
	}
	if f.IsLocal != nil {
		cs = append(cs, search.Eq(schema.ImagesIsLocal, *f.IsLocal))
	}
	if f.Customized != nil {
		cs = append(cs, search.Eq(schema.ImagesCustomized, *f.Customized))
	}
	if f.CreatorID != nil {
		cs = append(cs, uuidCond(schema.ImagesCreatorID, *f.CreatorID, true))
	}
	if f.Type != nil {
		cs = append(cs, typeCond(f.Type))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ImagesDesiredState, f.DesiredState, true))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ImagesState, f.State, false))
	}
	if f.LastUsedAt != nil {
		cs = append(cs, search.Time(schema.ImagesLastUsedAt, *f.LastUsedAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ImagesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ImagesUpdatedAt, *f.UpdatedAt))
	}
	if f.Aliases != nil {
		cs = append(cs, aliasRelationCond(*f.Aliases))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(image.EntityType(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(s.filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(s.filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(s.filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func (s *Store) filterConds(fs []image.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = s.filterCond(f)
	}
	return out
}

// typeCond is the condition of an image type filter. The column stores the names in upper
// case.
func typeCond(f *query.EnumFilter[image.Type]) search.Cond {
	up := func(v image.Type) image.Type { return image.Type(strings.ToUpper(string(v))) }
	out := query.EnumFilter[image.Type]{}
	if f.Equals != nil {
		v := up(*f.Equals)
		out.Equals = &v
	}
	if f.NotEquals != nil {
		v := up(*f.NotEquals)
		out.NotEquals = &v
	}
	if f.In != nil {
		out.In = make([]image.Type, len(f.In))
		for i, v := range f.In {
			out.In[i] = up(v)
		}
	}
	if f.NotIn != nil {
		out.NotIn = make([]image.Type, len(f.NotIn))
		for i, v := range f.NotIn {
			out.NotIn[i] = up(v)
		}
	}
	return enumCond(schema.ImagesType, &out, false)
}

// aliasFilterCond is the condition of an alias filter on the alias table.
func aliasFilterCond(f image.AliasFilter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, aliasIDCond(*f.FieldID))
	}
	if f.Alias != nil {
		cs = append(cs, search.Match(schema.ImageAliasesAlias, *f.Alias))
	}
	return search.And(cs...)
}

func aliasIDCond(f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.ImageAliasesID, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(schema.ImageAliasesID, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(aliasIDConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(aliasIDConds(f.NotIn)...)))
	}
	return search.And(cs...)
}

func aliasIDConds(ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(schema.ImageAliasesID, id)
	}
	return out
}

// aliasChildCond is the condition of a matching mode on the aliases. A mode with no condition
// is invalid.
func aliasChildCond(f image.AliasFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	return aliasFilterCond(f)
}

// aliasRelationCond turns the condition of an image search on the aliases of the image into a
// condition on the image: some is an Exists, none its negation, every the negation of an
// Exists of the aliases that do not match, so an image with no alias satisfies it, and exists
// tells whether there is an alias at all. A matching mode with no condition, and a filter that
// sets no mode, are invalid.
func aliasRelationCond(r image.AliasRelationFilter) search.Cond {
	join := schema.ImageAliasesImageID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, aliasChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, aliasChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(aliasChildCond(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// enumCond turns an enum filter on col into a condition. A column that may be NULL (nullable)
// matches a not condition on its NULL rows too, as NULL is not any value.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], nullable bool) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Eq(col, string(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, enumAnyOf(col, f.NotIn), nullable))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// notCond is the not of c: a column that may be NULL (nullable) matches it on its NULL rows too.
func notCond[T any](col schema.Col[T], c search.Cond, nullable bool) search.Cond {
	if nullable {
		return search.NotOrNull(col, c)
	}
	return search.Not(c)
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, notCond(col, search.Eq(col, id(*f.NotEquals)), nullable))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, notCond(col, search.Or(uuidConds(col, f.NotIn)...), nullable))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

// personalCond leaves out the customized images the acting user did not create: a committed
// image stays personally owned (BEP-1077). A superadmin and a monitor read them all.
func personalCond(ctx context.Context) search.Cond {
	u, ok := requestctx.ActingUser(ctx)
	if !ok || u.Role == rbac.Superadmin || u.Role == rbac.Monitor {
		return search.Cond{}
	}
	return search.Or(search.Eq(schema.ImagesCustomized, false), search.Eq(schema.ImagesCreatorID, u.ID))
}
