package sessiontemplateapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

func ptr[T any](v T) *T { return &v }

func template() sessiontemplate.SessionTemplate {
	image := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	return sessiontemplate.SessionTemplate{
		SessionType: "batch", ClusterMode: "single-node", Tag: ptr("nightly"),
		KernelGroups: []sessiontemplate.KernelGroup{{
			Role: "main", ReplicaCount: 1, ImageID: &image, Shmem: ptr(int64(1024)),
			StartupCommand: ptr("python train.py"), BootstrapScript: ptr("echo hi"),
			Environ:       []sessiontemplate.Environ{{Key: "A", Value: "1"}},
			ResourceSlots: []sessiontemplate.Slot{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "4096"}},
			Mounts:        []sessiontemplate.Mount{{VFolderID: folder, Subpath: "data", MountDestination: "/home/work/data", Permission: ptr("ro")}},
		}},
	}
}

func TestApplyMatchesTheDirectInput(t *testing.T) {
	tpl := template()
	g := tpl.KernelGroups[0]
	batch, mode := session.KindBatch, session.SingleNode
	direct := session.CreateInput{
		Kind: &batch, ClusterMode: &mode, Tag: ptr("nightly"),
		Batch: &session.BatchInput{StartupCommand: "python train.py"},
		KernelGroups: []session.KernelGroupInput{{
			Role: "main", ReplicaCount: ptr(int32(1)), ImageID: g.ImageID, Shmem: g.Shmem, BootstrapScript: g.BootstrapScript,
			Environ:   []session.EnvironInput{{Key: "A", Value: "1"}},
			Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "2"}, {SlotName: "mem", Quantity: "4096"}},
			Mounts: []session.MountInput{{
				VFolderID: g.Mounts[0].VFolderID, Subpath: ptr("data"), MountDestination: ptr("/home/work/data"), Permission: ptr("ro"),
			}},
		}},
	}
	got, err := sessiontemplateapi.Apply(tpl, session.CreateInput{SessionTemplateID: ptr(uuid.Must(uuid.NewV7()))})
	require.NoError(t, err)
	require.Equal(t, direct, got)
	require.NoError(t, got.Validate())
}

func TestApplyKeepsTheValuesTheRequestGives(t *testing.T) {
	interactive := session.KindInteractive
	got, err := sessiontemplateapi.Apply(template(), session.CreateInput{
		Kind: &interactive, Tag: ptr("mine"),
		KernelGroup: session.KernelGroupInput{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "8"}}},
	})
	require.NoError(t, err)
	require.Equal(t, "mine", *got.Tag)
	require.Equal(t, session.KindInteractive, *got.Kind)
	require.Nil(t, got.Batch)
	require.Equal(t, []session.SlotInput{{SlotName: "cpu", Quantity: "8"}}, got.KernelGroups[0].Resources)
	require.Equal(t, "echo hi", *got.KernelGroups[0].BootstrapScript)
	require.NoError(t, got.Validate())
}

func TestApplyKeepsTheGroupsTheRequestGives(t *testing.T) {
	groups := []session.KernelGroupInput{{Role: "main"}}
	got, err := sessiontemplateapi.Apply(template(), session.CreateInput{KernelGroups: groups})
	require.NoError(t, err)
	require.Equal(t, groups, got.KernelGroups)
}

func TestApplyRefusesWhatASessionCannotBe(t *testing.T) {
	tpl := template()
	tpl.SessionType = "inference"
	_, err := sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.Error(t, err)

	tpl = template()
	tpl.KernelGroups[0].StartupCommand = nil
	_, err = sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.Error(t, err)
}

func TestApplyPutsTheTopLevelValuesOnEveryGroup(t *testing.T) {
	tpl := template()
	tpl.KernelGroups = append(tpl.KernelGroups, sessiontemplate.KernelGroup{
		Role: "sub", ReplicaCount: 2, Environ: []sessiontemplate.Environ{{Key: "S", Value: "1"}},
	})
	image := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	got, err := sessiontemplateapi.Apply(tpl, session.CreateInput{KernelGroup: session.KernelGroupInput{
		ImageID: &image, Environ: []session.EnvironInput{{Key: "Z", Value: "9"}},
	}})
	require.NoError(t, err)
	require.Len(t, got.KernelGroups, 2)
	for _, g := range got.KernelGroups {
		require.Equal(t, &image, g.ImageID)
		require.Equal(t, []session.EnvironInput{{Key: "Z", Value: "9"}}, g.Environ, "the environment is replaced as a whole")
	}
	require.Equal(t, int32(2), *got.KernelGroups[1].ReplicaCount)
	require.Equal(t, "echo hi", *got.KernelGroups[0].BootstrapScript)
	require.NoError(t, got.Validate())
}

func TestApplyClusterSizeMakesMainAndSubFromTheMainGroup(t *testing.T) {
	tpl := template()
	size := int32(4)
	got, err := sessiontemplateapi.Apply(tpl, session.CreateInput{ClusterSize: &size})
	require.NoError(t, err)
	require.Nil(t, got.ClusterSize)
	require.Len(t, got.KernelGroups, 2)
	main, sub := got.KernelGroups[0], got.KernelGroups[1]
	require.Equal(t, "main", main.Role)
	require.Equal(t, int32(1), *main.ReplicaCount)
	require.Equal(t, "sub", sub.Role)
	require.Equal(t, int32(3), *sub.ReplicaCount)
	g := tpl.KernelGroups[0]
	for _, kg := range got.KernelGroups {
		require.Equal(t, g.ImageID, kg.ImageID)
		require.Len(t, kg.Resources, 2)
		require.Len(t, kg.Mounts, 1)
		require.Len(t, kg.Environ, 1)
	}
	_, groupsErr := got.Groups()
	require.NoError(t, groupsErr)

	one := int32(1)
	got, err = sessiontemplateapi.Apply(tpl, session.CreateInput{ClusterSize: &one})
	require.NoError(t, err)
	require.Len(t, got.KernelGroups, 1)
}

func TestApplyFillsTheStartupCommandWhenTheRequestGivesKernelGroups(t *testing.T) {
	tpl := template()
	mine := []session.KernelGroupInput{{Role: "main", ReplicaCount: ptr(int32(1)), ImageID: tpl.KernelGroups[0].ImageID}}
	got, err := sessiontemplateapi.Apply(tpl, session.CreateInput{KernelGroups: mine})
	require.NoError(t, err)
	require.Equal(t, mine, got.KernelGroups)
	require.Equal(t, &session.BatchInput{StartupCommand: "python train.py"}, got.Batch)
	require.NoError(t, got.Validate())

	own := &session.BatchInput{StartupCommand: "python mine.py"}
	got, err = sessiontemplateapi.Apply(tpl, session.CreateInput{KernelGroups: mine, Batch: own})
	require.NoError(t, err)
	require.Equal(t, own, got.Batch)
}

func TestApplyRefusesAClusterSizeThatIsNotPositive(t *testing.T) {
	zero := int32(0)
	_, err := sessiontemplateapi.Apply(template(), session.CreateInput{ClusterSize: &zero})
	require.Error(t, err)
}

func TestApplyPutsTheDeviceModelOfTheRequestOnEveryGroup(t *testing.T) {
	model := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	got, err := sessiontemplateapi.Apply(template(), session.CreateInput{
		ClusterSize: ptr(int32(3)), KernelGroup: session.KernelGroupInput{DeviceModelID: &model},
	})
	require.NoError(t, err)
	require.Len(t, got.KernelGroups, 2)
	for _, g := range got.KernelGroups {
		require.Equal(t, &model, g.DeviceModelID)
	}
}

func TestApplyTakesTheIngressFrontendsOfTheTemplate(t *testing.T) {
	group := entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))
	tpl := template()
	tpl.IngressFrontends = []sessiontemplate.IngressFrontend{{AppName: "web", GroupID: &group}}
	listed := []session.AppFrontendInput{{AppName: "web", GroupID: group}}

	got, err := sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.NoError(t, err)
	require.Equal(t, listed, got.IngressFrontends)

	// A list of the request wins, an empty one too.
	other := []session.AppFrontendInput{{AppName: "ttyd", GroupID: group}}
	for _, given := range [][]session.AppFrontendInput{other, {}} {
		got, err = sessiontemplateapi.Apply(tpl, session.CreateInput{IngressFrontends: given})
		require.NoError(t, err)
		require.Equal(t, given, got.IngressFrontends)
	}

	// An empty list of the template is apart from one not specified.
	tpl.IngressFrontends = []sessiontemplate.IngressFrontend{}
	got, err = sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.NoError(t, err)
	require.NotNil(t, got.IngressFrontends)
	require.Empty(t, got.IngressFrontends)

	tpl.IngressFrontends = nil
	got, err = sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.NoError(t, err)
	require.Nil(t, got.IngressFrontends)
}

func TestApplyRefusesADeletedIngressGatewayGroup(t *testing.T) {
	tpl := template()
	tpl.IngressFrontends = []sessiontemplate.IngressFrontend{{AppName: "web"}}
	_, err := sessiontemplateapi.Apply(tpl, session.CreateInput{})
	require.ErrorContains(t, err, "deleted ingress gateway group for app web")

	_, err = sessiontemplateapi.Apply(tpl, session.CreateInput{IngressFrontends: []session.AppFrontendInput{}})
	require.NoError(t, err)
}
