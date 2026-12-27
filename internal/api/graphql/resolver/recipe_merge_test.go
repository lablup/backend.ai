package resolver_test

import (
	"encoding/json"
	"encoding/json/jsontext"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func mergeRecipe(t *testing.T, kind recipe.Kind, common string, inputs []recipe.Input, request ...recipe.Settings) recipe.Settings {
	t.Helper()
	s, err := recipe.Parse(kind, []byte(common))
	if err != nil {
		t.Fatal(err)
	}
	in := recipe.MergeInput{Common: s, Inputs: inputs}
	if len(request) > 0 {
		in.Request = request[0]
	}
	got, err := recipe.Merge(in)
	if err != nil || len(got.Missing) != 0 {
		t.Fatalf("Merge = %v, missing %v", err, got.Missing)
	}
	return got.Settings
}

func referenced[K entity.Kind](t *testing.T, r *recipe.Reference) entity.ID[K] {
	t.Helper()
	id, ok := r.ID()
	if !ok {
		t.Fatal("a deleted reference")
	}
	return entity.NewID[K](id)
}

func folderDefault(name, destination, raw string) recipe.Input {
	var folder recipe.Reference
	if err := folder.UnmarshalJSON([]byte(raw)); err != nil {
		panic(err)
	}
	return recipe.Input{
		Name: name, Type: recipe.InputVFolder, DefaultVFolderID: &folder,
		Target: recipe.Target{MountDestination: &destination},
	}
}

// The merged settings of each kind are a create the kind accepts.
func TestMergedRecipeIsAccepted(t *testing.T) {
	const id = `"0199a000-0000-7000-8000-000000000001"`
	name, max := "MAX_LENGTH", jsontext.Value(`8192`)
	length := recipe.Input{Name: "length", Type: recipe.InputNumber, Default: max, Target: recipe.Target{Environ: &name}}
	image := `"imageId":` + id

	t.Run("session", func(t *testing.T) {
		device := recipe.NewReference(uuid.MustParse("0199a000-0000-7000-8000-000000000002"))
		s := mergeRecipe(t, recipe.KindSession,
			`{"sessionType":"BATCH","batch":{"startupCommand":"run"},"kernelGroups":[{"role":"main",`+image+
				`,"resources":[{"slotName":"cuda.device","quantity":"1"}]}]}`,
			[]recipe.Input{length, folderDefault("data", "/data", id)},
			&recipe.SessionSettings{GroupValues: recipe.GroupValues{DeviceModelID: &device}}).(*recipe.SessionSettings)
		kind := session.KindBatch
		in := session.CreateInput{Kind: &kind, Batch: &session.BatchInput{StartupCommand: *s.Batch.StartupCommand}}
		for _, g := range s.KernelGroups {
			model := referenced[devicemodelentity.Kind](t, g.DeviceModelID)
			group := session.KernelGroupInput{Role: g.Role, DeviceModelID: &model}
			for _, r := range g.Resources {
				group.Resources = append(group.Resources, session.SlotInput{SlotName: r.SlotName, Quantity: r.Quantity})
			}
			for _, e := range g.Environ {
				group.Environ = append(group.Environ, session.EnvironInput{Key: e.Key, Value: *e.Value})
			}
			for _, m := range g.Mounts {
				group.Mounts = append(group.Mounts, session.MountInput{
					VFolderID: referenced[entity.VFolderKind](t, m.VFolderID), MountDestination: m.MountDestination,
				})
			}
			in.KernelGroups = append(in.KernelGroups, group)
		}
		if err := in.Validate(); err != nil || len(in.KernelGroups[0].Mounts) != 1 {
			t.Errorf("Validate = %v of %+v", err, in)
		}
	})

	t.Run("deployment", func(t *testing.T) {
		s := mergeRecipe(t, recipe.KindDeployment, `{"replicaCount":2,"initialRevision":{`+image+`}}`,
			[]recipe.Input{length, folderDefault("data", "/data", id)}).(*recipe.DeploymentSettings)
		r := s.InitialRevision
		in := deployment.CreateInput{Name: "n", ReplicaCount: s.ReplicaCount, Revision: deployment.RevisionInput{
			Environ: []byte(r.Environ),
			Mounts: []deployment.MountInput{{
				VFolderID: referenced[entity.VFolderKind](t, r.Mounts[0].VFolderID), Destination: r.Mounts[0].MountDestination,
			}},
		}}
		if err := in.Validate(); err != nil {
			t.Errorf("Validate = %v of %+v", err, in)
		}
	})

	t.Run("model deployment", func(t *testing.T) {
		s := mergeRecipe(t, recipe.KindModelDeployment,
			`{"initialRevision":{"runtimeVariantId":`+id+`,`+image+`}}`,
			[]recipe.Input{length, folderDefault("model", deployment.DefaultModelMountDestination, id)},
		).(*recipe.ModelDeploymentSettings)
		r := s.InitialRevision
		variant := referenced[entity.RuntimeVariantKind](t, r.RuntimeVariantID)
		in := deployment.CreateInput{Name: "n", Revision: deployment.RevisionInput{
			RuntimeVariantID: &variant, Environ: []byte(r.Environ),
			ModelMount: &deployment.ModelMountInput{VFolderID: referenced[entity.VFolderKind](t, r.ModelMountConfig.VFolderID)},
		}}
		if err := in.ValidateModel(); err != nil || len(r.Mounts) != 0 {
			t.Errorf("ValidateModel = %v of %+v", err, in)
		}
	})
}

// An empty destination of the model mount is the default one, as the create reads it.
func TestMergedRecipeModelDestination(t *testing.T) {
	const id = `"0199a000-0000-7000-8000-000000000001"`
	parsed := func(raw string) recipe.Settings {
		s, err := recipe.Parse(recipe.KindModelDeployment, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	got, err := recipe.Merge(recipe.MergeInput{
		Common:        parsed(`{"initialRevision":{"modelMountConfig":{"mountDestination":"/common"}}}`),
		Configuration: parsed(`{"initialRevision":{"modelMountConfig":{"mountDestination":""}}}`),
		Inputs:        []recipe.Input{folderDefault("model", deployment.DefaultModelMountDestination, id)},
	})
	if err != nil {
		t.Fatal(err)
	}
	mount := got.Settings.(*recipe.ModelDeploymentSettings).InitialRevision.ModelMountConfig
	served, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
		Definitions: []json.RawMessage{json.RawMessage(`{"models":[{"name":"m","service":{"port":80,"start_command":"a"}}]}`)},
		Destination: mount.MountDestination,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mount.VFolderID == nil || served.Destination != deployment.DefaultModelMountDestination {
		t.Errorf("model folder = %v at %q, want the folder of the input at the destination of the create", mount.VFolderID, served.Destination)
	}
}
