package resolver

import (
	"context"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// templateOps answers the scoped search and the bulk get with its fields.
type templateOps struct {
	sessiontemplateapi.Ops
	scopes []sessiontemplate.Scope
	found  []sessiontemplate.SessionTemplate
}

func (o *templateOps) ScopedSearch(_ context.Context, scopes []sessiontemplate.Scope, _ sessiontemplate.SearchInput) (query.Result[sessiontemplate.SessionTemplate], error) {
	o.scopes = scopes
	return query.Result[sessiontemplate.SessionTemplate]{Items: o.found, Total: len(o.found)}, nil
}

func (o *templateOps) BulkGet(context.Context, []entity.SessionTemplateID) (query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate], error) {
	return query.Partial[entity.SessionTemplateID, sessiontemplate.SessionTemplate]{Successes: o.found}, nil
}

func newTemplate() sessiontemplate.SessionTemplate {
	id := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	image := entity.NewID[entity.ImageKind](id())
	return sessiontemplate.SessionTemplate{
		ID: entity.NewID[entity.SessionTemplateKind](id()), Name: "t", DomainID: entity.NewID[entity.DomainKind](id()),
		UserID: entity.NewID[entity.UserKind](id()), SessionType: sessiontemplate.SessionBatch, ClusterMode: sessiontemplate.ClusterMultiNode,
		State: lifecycle.StateReady,
		KernelGroups: []sessiontemplate.KernelGroup{{
			ID: id(), Role: "main", ReplicaCount: 1, ImageID: &image,
			Mounts: []sessiontemplate.Mount{{VFolderID: entity.NewID[entity.VFolderKind](id()), MountDestination: "/home/work/d"}},
		}},
	}
}

func TestSessionTemplateNodeCarriesTheIdsOfItsRelations(t *testing.T) {
	tpl := newTemplate()
	n := sessionTemplateNode(tpl)
	require.Equal(t, gen.SessionTypeBatch, n.SessionType)
	require.Equal(t, gen.ClusterModeMultiNode, n.ClusterMode)
	require.Equal(t, gen.SessionTemplateStateReady, n.State)
	require.Equal(t, tpl.UserID.UUID(), n.User.EntityID)
	require.Equal(t, tpl.DomainID.UUID(), n.Domain.EntityID)
	require.Nil(t, n.Project)
	g := n.KernelGroups[0]
	require.Equal(t, tpl.KernelGroups[0].ImageID.UUID(), g.Image.EntityID)
	require.Equal(t, tpl.KernelGroups[0].Mounts[0].VFolderID.UUID(), g.VfolderMounts[0].Vfolder.EntityID)
}

func TestScopedSessionTemplatesKeepTheScopeKinds(t *testing.T) {
	ops := &templateOps{found: []sessiontemplate.SessionTemplate{newTemplate()}}
	r := &Resolver{}
	r.UseSessionTemplates(ops)
	d, p := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ctx := graphql.WithOperationContext(t.Context(), &graphql.OperationContext{})
	ctx = graphql.WithFieldContext(ctx, &graphql.FieldContext{})
	page, err := (&queryResolver{r}).ScopedSessionTemplates(ctx, gen.SessionTemplateScope{DomainIds: []uuid.UUID{d}, ProjectIds: []uuid.UUID{p}}, nil, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, []sessiontemplate.Scope{
		sessiontemplate.DomainScope(entity.NewID[entity.DomainKind](d)),
		sessiontemplate.ProjectScope(entity.NewID[entity.ProjectKind](p)),
	}, ops.scopes)
}

func TestKernelGroupIsANodeOfItsTemplate(t *testing.T) {
	tpl := newTemplate()
	r := &Resolver{}
	r.UseSessionTemplates(&templateOps{found: []sessiontemplate.SessionTemplate{tpl}})
	g := tpl.KernelGroups[0]
	nodes, errs := r.sessionTemplateKernelGroupNodes(t.Context(), []nodeKey{{First: tpl.ID.UUID(), Second: g.ID}, {First: tpl.ID.UUID(), Second: uuid.Must(uuid.NewV7())}})
	require.Nil(t, errs)
	require.Equal(t, g.ID, nodes[0].(*gen.SessionTemplateKernelGroup).FieldID)
	require.Nil(t, nodes[1])
}

func TestATypeWithNoLoaderIsNotImplementedYet(t *testing.T) {
	r := &Resolver{}
	_, err := r.relatedTemplateNode(t.Context(), "SessionTemplate", "designatedAgents", templateAgentType, uuid.Must(uuid.NewV7()))
	require.ErrorIs(t, err, errcode.NotImplemented)
}

func TestAMountOfATemplateNeedsItsDestination(t *testing.T) {
	_, err := sessionTemplateCreateInput(gen.CreateSessionTemplateInput{
		Name: "t", SessionType: gen.SessionTypeBatch, ClusterMode: gen.ClusterModeSingleNode,
		KernelGroups: []*gen.SessionTemplateKernelGroupInput{{
			Role: "main", ReplicaCount: 1,
			VfolderMounts: []*gen.SessionTemplateVFolderMountInput{{VfolderID: uuid.Must(uuid.NewV7())}},
		}},
	})
	require.ErrorIs(t, err, errcode.InvalidInput)
}

func TestTemplateEnumsRoundTrip(t *testing.T) {
	require.Equal(t, "single-node", templateValue(gen.ClusterModeSingleNode))
	require.Equal(t, gen.ClusterModeMultiNode, templateEnum[gen.ClusterMode]("multi-node"))
	require.Equal(t, gen.SessionTypeInference, templateEnum[gen.SessionType]("inference"))
}
