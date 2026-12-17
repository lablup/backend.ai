package sessiontemplatesrest

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/rest/sessiontemplates/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

func ptr[T any](v T) *T { return &v }

func TestResponseMembersAreInTheEnums(t *testing.T) {
	for _, mode := range []string{sessiontemplate.ClusterSingleNode, sessiontemplate.ClusterMultiNode} {
		got := response(sessiontemplate.SessionTemplate{ClusterMode: mode, SessionType: sessiontemplate.SessionBatch, State: lifecycle.StateReady})
		require.True(t, got.ClusterMode.Valid(), mode)
		require.True(t, got.SessionType.Valid())
		require.True(t, got.State.Valid())
	}
}

func TestInputAndResponseOfAMountAgree(t *testing.T) {
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	rw := gen.ReadWrite
	in, err := groupInputs(errcode.Create, []gen.SessionTemplateKernelGroupInput{{
		Role: "main", ReplicaCount: 1, Shmem: &gen.BinarySizeInput{Expr: "1g"},
		VfolderMounts: &[]gen.SessionTemplateVFolderMountInput{{VfolderId: folder.UUID(), MountDestination: ptr("/home/work/data"), MountPermission: &rw}},
	}})
	require.NoError(t, err)
	require.Equal(t, int64(1<<30), *in[0].Shmem)
	require.Equal(t, "rw", *in[0].Mounts[0].Permission)
	got := groupResponse(in[0])
	require.Equal(t, gen.ReadWrite, *got.VfolderMounts[0].MountPermission)
	require.Equal(t, folder.UUID(), got.VfolderMounts[0].VfolderId)
}

func TestAMountNeedsItsDestinationAndMountsSomething(t *testing.T) {
	folder := uuid.Must(uuid.NewV7())
	none := gen.None
	for name, m := range map[string]gen.SessionTemplateVFolderMountInput{
		"no destination":  {VfolderId: folder},
		"permission none": {VfolderId: folder, MountDestination: ptr("/home/work/data"), MountPermission: &none},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mountInput(errcode.Create, m)
			require.Error(t, err)
			require.True(t, errors.Is(err, errcode.InvalidInput))
		})
	}
}

func TestAFilterOnARelationIsConverted(t *testing.T) {
	role := gen.StringFilter{Equals: ptr("worker")}
	f, err := adminFilter(gen.AdminSessionTemplateFilter{KernelGroups: &gen.SessionTemplateKernelGroupRelationFilter{
		Some: &gen.SessionTemplateKernelGroupFilter{Role: &role}, Exists: ptr(true),
	}})
	require.NoError(t, err)
	require.NotNil(t, f.KernelGroups)
	require.NotNil(t, f.KernelGroups.Some)
	require.Equal(t, "worker", *f.KernelGroups.Some.Role.Equals)
	require.Nil(t, f.KernelGroups.None)
	require.True(t, *f.KernelGroups.Exists)
	require.Nil(t, f.Labels)

	key := gen.StringFilter{Equals: ptr("env")}
	f, err = scopedFilter(gen.ScopedSessionTemplateFilter{Labels: &gen.EntityLabelRelationFilter{Some: &gen.EntityLabelFilter{Key: &key}}})
	require.NoError(t, err)
	require.NotNil(t, f.Labels)
	require.Equal(t, "env", *f.Labels.Some.Key.Equals)
	require.Nil(t, f.KernelGroups)
}

func TestUpdateOfAgentsDistinguishesEmptyFromLeftOut(t *testing.T) {
	left, err := updateInput(gen.UpdateSessionTemplateInput{})
	require.NoError(t, err)
	require.False(t, left.SetAgents)
	empty, err := updateInput(gen.UpdateSessionTemplateInput{AgentIds: &[]uuid.UUID{}})
	require.NoError(t, err)
	require.True(t, empty.SetAgents)
	require.True(t, empty.IsEmpty() == false)
}

func TestScopesKeepTheirKind(t *testing.T) {
	d, p, u := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	got := scopes(gen.SessionTemplateScope{DomainIds: &[]uuid.UUID{d}, ProjectIds: &[]uuid.UUID{p}, UserIds: &[]uuid.UUID{u}})
	require.Equal(t, []sessiontemplate.Scope{
		sessiontemplate.DomainScope(entity.NewID[entity.DomainKind](d)),
		sessiontemplate.ProjectScope(entity.NewID[entity.ProjectKind](p)),
		sessiontemplate.UserScope(entity.NewID[entity.UserKind](u)),
	}, got)
}

func TestResponseNamesTheAgentsByID(t *testing.T) {
	a, b := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	got := response(sessiontemplate.SessionTemplate{AgentIDs: []entity.AgentID{a, b}})
	require.Equal(t, []uuid.UUID{a.UUID(), b.UUID()}, []uuid.UUID(got.DesignatedAgentIds))
	empty := response(sessiontemplate.SessionTemplate{})
	require.NotNil(t, empty.DesignatedAgentIds)
	require.Empty(t, empty.DesignatedAgentIds)
}
