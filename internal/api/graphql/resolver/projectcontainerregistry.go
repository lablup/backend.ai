package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// projectContainerRegistryResolvers is the part of the Resolver the ProjectContainerRegistry
// resolvers read: its Ops and its node loader.
type projectContainerRegistryResolvers struct {
	// ProjectRegistries runs the operations of the relation of projects and namespaces.
	ProjectRegistries registryapi.ProjectOps
}

// UseProjectContainerRegistries sets the operations of the relation of projects and namespaces.
func (r *Resolver) UseProjectContainerRegistries(ops registryapi.ProjectOps) {
	r.ProjectRegistries = ops
}

func (*projectContainerRegistryResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[projectContainerRegistryTypeName] = dataloadgen.NewLoader(r.projectContainerRegistryNodes, opts...)
}

// projectContainerRegistryTypeName is the GraphQL type name of the relation of a project and a
// container registry namespace.
const projectContainerRegistryTypeName = "ProjectContainerRegistry"

func projectRelationNode(rel registrynamespace.ProjectRelation) *gen.ProjectContainerRegistry {
	return &gen.ProjectContainerRegistry{
		ID:          compat.EncodePairID(projectContainerRegistryTypeName, rel.ProjectID.UUID(), rel.NamespaceID.UUID()),
		ProjectID:   rel.ProjectID.UUID(),
		NamespaceID: rel.NamespaceID.UUID(),
		IsDefault:   rel.IsDefault,
	}
}

func projectRelation(projectUUID, namespaceUUID uuid.UUID, isDefault bool) registrynamespace.ProjectRelation {
	return registrynamespace.ProjectRelation{ProjectID: projectID(projectUUID), NamespaceID: containerRegistryNamespaceID(namespaceUUID), IsDefault: isDefault}
}

func projectRelationLink(in *gen.ProjectContainerRegistryLinkInput) registrynamespace.ProjectRelation {
	return projectRelation(in.ProjectID, in.NamespaceID, in.IsDefault != nil && *in.IsDefault)
}

func projectRelationPair(in *gen.ProjectContainerRegistryPairInput) registrynamespace.ProjectRelation {
	return projectRelation(in.ProjectID, in.NamespaceID, false)
}

func projectRelationFailures(failed []query.Failure[registrynamespace.ProjectRelation]) []*gen.ProjectContainerRegistryFailure {
	out := make([]*gen.ProjectContainerRegistryFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, &gen.ProjectContainerRegistryFailure{
			ProjectID: f.ID.ProjectID.UUID(), NamespaceID: f.ID.NamespaceID.UUID(), Message: registryapi.FailureMessage(f.Err),
		})
	}
	return out
}

func projectRelationPage(res query.Result[registrynamespace.ProjectRelation]) *gen.ProjectContainerRegistryPage {
	out := &gen.ProjectContainerRegistryPage{Items: make([]*gen.ProjectContainerRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, rel := range res.Items {
		out.Items = append(out.Items, projectRelationNode(rel))
	}
	return out
}

// projectRelationFilter converts the filter of the relations under a project or a namespace.
func projectRelationFilter(f *gen.ProjectContainerRegistryFilter) registrynamespace.ProjectFilter {
	if f == nil {
		return registrynamespace.ProjectFilter{}
	}
	return registrynamespace.ProjectFilter{ProjectID: uuidFilter(f.ProjectID), NamespaceID: uuidFilter(f.NamespaceID), IsDefault: f.IsDefault}
}

// globalProjectRelationFilter converts the filter of the search of every relation.
func globalProjectRelationFilter(f gen.AdminProjectContainerRegistryFilter) registrynamespace.ProjectFilter {
	out := projectRelationFilter(&gen.ProjectContainerRegistryFilter{ProjectID: f.ProjectID, NamespaceID: f.NamespaceID, IsDefault: f.IsDefault})
	out.And, out.Or, out.Not = nestedProjectRelationFilters(f.And), nestedProjectRelationFilters(f.Or), nestedProjectRelationFilters(f.Not)
	return out
}

// nestedProjectRelationFilters converts the list of a nested filter; a nil list is nil.
func nestedProjectRelationFilters(list []*gen.AdminProjectContainerRegistryFilter) []registrynamespace.ProjectFilter {
	if list == nil {
		return nil
	}
	out := make([]registrynamespace.ProjectFilter, len(list))
	for i, f := range list {
		out[i] = globalProjectRelationFilter(*f)
	}
	return out
}

// projectRegistryList reads the relations under one project. The page is read with one list of
// one parent, as the field is not a loader: the page arguments of two fields differ.
func (r *Resolver) projectRegistryList(ctx context.Context, project uuid.UUID, filter *gen.ProjectContainerRegistryFilter, limit, offset *int) (*gen.ProjectContainerRegistryPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := r.ProjectRegistries.ListByProject(ctx, registrynamespace.ProjectListInput{
		Projects: []entity.ProjectID{projectID(project)}, Filter: projectRelationFilter(filter), Page: page, Skip: pageSkip(ctx),
	})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return projectRelationPage(query.Result[registrynamespace.ProjectRelation]{}), nil
	}
	return projectRelationPage(res.Successes[0].Page), nil
}

// namespaceProjectList reads the relations under one namespace.
func (r *Resolver) namespaceProjectList(ctx context.Context, namespace uuid.UUID, filter *gen.ProjectContainerRegistryFilter, limit, offset *int) (*gen.ProjectContainerRegistryPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := r.ProjectRegistries.ListByNamespace(ctx, registrynamespace.NamespaceProjectListInput{
		Namespaces: []entity.ContainerRegistryNamespaceID{containerRegistryNamespaceID(namespace)}, Filter: projectRelationFilter(filter), Page: page, Skip: pageSkip(ctx),
	})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return projectRelationPage(query.Result[registrynamespace.ProjectRelation]{}), nil
	}
	return projectRelationPage(res.Successes[0].Page), nil
}

// projectContainerRegistryNodes is the batch function of the ProjectContainerRegistry loader:
// one bulk read of the pairs of keys. A pair that is not related, one with an end the caller
// cannot read, and a key that is not of a pair, is a nil node and no error.
func (r *Resolver) projectContainerRegistryNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []registrynamespace.ProjectRelation
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, projectRelation(k.First, k.Second, false))
		}
	}
	if len(want) == 0 || r.ProjectRegistries == nil {
		return out, nil
	}
	res, err := r.ProjectRegistries.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	type pair struct{ project, namespace uuid.UUID }
	found := make(map[pair]*gen.ProjectContainerRegistry, len(res.Successes))
	for _, rel := range res.Successes {
		found[pair{rel.ProjectID.UUID(), rel.NamespaceID.UUID()}] = projectRelationNode(rel)
	}
	for i, k := range keys {
		if n, ok := found[pair{k.First, k.Second}]; ok && !k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

func unlinkedProjectRelation(rel registrynamespace.ProjectRelation) *gen.UnlinkedProjectContainerRegistry {
	return &gen.UnlinkedProjectContainerRegistry{
		PurgedID:    compat.EncodePairID(projectContainerRegistryTypeName, rel.ProjectID.UUID(), rel.NamespaceID.UUID()),
		ProjectID:   rel.ProjectID.UUID(),
		NamespaceID: rel.NamespaceID.UUID(),
	}
}
