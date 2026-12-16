package sessiontemplateapi_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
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
