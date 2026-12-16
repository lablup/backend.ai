package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// artifactListArgs are the arguments of a to-many field under an artifact or a registry and
// what the request selects from its page.
type artifactListArgs[F any, O comparable] struct {
	Filter F
	Order  []query.Order[O]
	Page   query.Page
	Skip   query.Skip
}

type (
	revisionArgs = artifactListArgs[artifactrevision.Filter, artifactrevision.OrderField]
	artifactArgs = artifactListArgs[artifact.Filter, artifact.OrderField]
	scanArgs     = artifactListArgs[artifactregistry.ScanFilter, scanOrderField]
)

// scanOrderField is the order of the scans of a registry: the newest first, no choice.
type scanOrderField int

// artifactLoaders are the loaders of `Artifact.revisions`, `ArtifactRegistry.artifacts` and
// `ArtifactRegistry.scans`.
type artifactLoaders struct {
	revisions *listLoader[uuid.UUID, revisionArgs, *gen.ArtifactRevisionPage]
	artifacts *listLoader[uuid.UUID, artifactArgs, *gen.ArtifactPage]
	scans     *listLoader[uuid.UUID, scanArgs, *gen.ArtifactRegistryScanPage]
}

func newArtifactLoaders(r *Resolver, opts ...dataloadgen.Option) *artifactLoaders {
	return &artifactLoaders{
		revisions: newListLoader(r.revisionLists, opts...),
		artifacts: newListLoader(r.artifactLists, opts...),
		scans:     newListLoader(r.scanLists, opts...),
	}
}

func failedOf[I interface{ UUID() uuid.UUID }](failed []query.Failure[I]) map[uuid.UUID]error {
	out := make(map[uuid.UUID]error, len(failed))
	for _, f := range failed {
		out[f.ID.UUID()] = f.Err
	}
	return out
}

// revisionLists reads the page of the revisions of each artifact of parents.
func (r *Resolver) revisionLists(ctx context.Context, parents []uuid.UUID, args revisionArgs) (listPages[uuid.UUID, *gen.ArtifactRevisionPage], error) {
	in := artifactrevision.ArtifactListInput{Filter: args.Filter, Order: args.Order, Page: args.Page, Skip: args.Skip}
	for _, p := range parents {
		in.Artifacts = append(in.Artifacts, artifactID(p))
	}
	res, err := r.ArtifactRevisions.ListByArtifact(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.ArtifactRevisionPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.ArtifactRevisionPage, len(res.Successes))
	for _, l := range res.Successes {
		page := &gen.ArtifactRevisionPage{Items: make([]*gen.ArtifactRevision, 0, len(l.Page.Items)), TotalCount: l.Page.Total}
		for _, v := range l.Page.Items {
			page.Items = append(page.Items, artifactRevisionNode(v))
		}
		pages[l.ArtifactID.UUID()] = page
	}
	return listPages[uuid.UUID, *gen.ArtifactRevisionPage]{Pages: pages, Failed: failedOf(res.Failed)}, nil
}

// artifactLists reads the page of the artifacts of each registry of parents.
func (r *Resolver) artifactLists(ctx context.Context, parents []uuid.UUID, args artifactArgs) (listPages[uuid.UUID, *gen.ArtifactPage], error) {
	in := artifact.RegistryListInput{Filter: args.Filter, Order: args.Order, Page: args.Page, Skip: args.Skip}
	for _, p := range parents {
		in.Registries = append(in.Registries, artifactRegistryID(p))
	}
	res, err := r.ArtifactOps.ListByRegistry(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.ArtifactPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.ArtifactPage, len(res.Successes))
	for _, l := range res.Successes {
		page := &gen.ArtifactPage{Items: make([]*gen.Artifact, 0, len(l.Page.Items)), TotalCount: l.Page.Total}
		for _, v := range l.Page.Items {
			page.Items = append(page.Items, artifactNode(v))
		}
		pages[l.RegistryID.UUID()] = page
	}
	return listPages[uuid.UUID, *gen.ArtifactPage]{Pages: pages, Failed: failedOf(res.Failed)}, nil
}

// scanLists reads the page of the scans of each registry of parents.
func (r *Resolver) scanLists(ctx context.Context, parents []uuid.UUID, args scanArgs) (listPages[uuid.UUID, *gen.ArtifactRegistryScanPage], error) {
	in := artifactregistry.ScanListInput{Filter: args.Filter, Page: args.Page, Skip: args.Skip}
	for _, p := range parents {
		in.Registries = append(in.Registries, artifactRegistryID(p))
	}
	res, err := r.ArtifactRegistries.ListScans(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.ArtifactRegistryScanPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.ArtifactRegistryScanPage, len(res.Successes))
	for _, l := range res.Successes {
		page := &gen.ArtifactRegistryScanPage{Items: make([]*gen.ArtifactRegistryScan, 0, len(l.Page.Items)), TotalCount: l.Page.Total}
		for _, v := range l.Page.Items {
			page.Items = append(page.Items, artifactRegistryScanNode(v))
		}
		pages[l.RegistryID.UUID()] = page
	}
	return listPages[uuid.UUID, *gen.ArtifactRegistryScanPage]{Pages: pages, Failed: failedOf(res.Failed)}, nil
}

// listPageOf loads the page under parent with the loader l: the arguments name the field.
func listPageOf[F any, O comparable, Pg any](
	ctx context.Context, l *listLoader[uuid.UUID, artifactListArgs[F, O], Pg], parent uuid.UUID,
	raw any, args artifactListArgs[F, O], limit, offset *int,
) (Pg, error) {
	var zero Pg
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return zero, err
	}
	args.Page = page
	name, err := argsName(struct {
		Raw  any
		Page query.Page
		Skip query.Skip
	}{raw, page, args.Skip})
	if err != nil {
		return zero, err
	}
	return l.load(ctx, parent, name, args)
}
