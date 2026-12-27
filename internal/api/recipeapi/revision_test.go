package recipeapi

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// What a request writes comes back as the same revision, beside what is of the request only.
func TestRevisionConversions(t *testing.T) {
	image, folder := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	base := func() deployment.RevisionInput {
		return deployment.RevisionInput{
			ImageID: &image, ClusterMode: new(deployment.ClusterMultiNode), ClusterSize: new(int32(2)),
			Slots:        []deployment.SlotInput{{SlotName: "cpu", Quantity: "1"}},
			ResourceOpts: json.RawMessage(`{"shmem":"64m"}`), Environ: json.RawMessage(`{"A":"b"}`),
			Mounts:      []deployment.MountInput{{VFolderID: folder, Permission: new(deployment.MountReadWrite)}},
			CallbackURL: new("http://example.com"), Activate: true,
		}
	}
	for name, edit := range map[string]func(*deployment.RevisionInput) recipe.Settings{
		"deployment": func(in *deployment.RevisionInput) recipe.Settings {
			in.Ports = []deployment.Port{{Port: 80, Protocol: deployment.PortHTTP}}
			in.HealthCheck = &deployment.HealthCheckInput{Port: 80}
			in.MetricsEndpoint = &deployment.MetricsEndpoint{Port: 80, Path: "/metrics"}
			in.StartupCommand, in.TerminationGracePeriod = new("run"), new(5.0)
			r := WrittenRevision(*in)
			return &recipe.DeploymentSettings{InitialRevision: &r}
		},
		"model deployment": func(in *deployment.RevisionInput) recipe.Settings {
			in.RuntimeVariantID = new(entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7())))
			in.PresetValues = []deployment.PresetValueInput{{
				RuntimeVariantPresetID: entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7())), Value: "v",
			}}
			in.ModelMount = &deployment.ModelMountInput{VFolderID: folder, Permission: new(deployment.MountReadOnly)}
			in.ModelDefinition = json.RawMessage(`{"models":[]}`)
			r := WrittenModelRevision(*in)
			return &recipe.ModelDeploymentSettings{InitialRevision: &r}
		},
	} {
		t.Run(name, func(t *testing.T) {
			want := base()
			settings := edit(&want)
			got, err := StartedRevision(errcode.Create, base(), recipe.Started{Settings: settings})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("revision = %+v, want %+v", got, want)
			}
		})
	}
}

func TestRequestedDevice(t *testing.T) {
	a := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	b := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	if got, err := RequestedDevice(errcode.Create, &a, nil); err != nil || *got != a {
		t.Errorf("of the recipe: %v, %v", got, err)
	}
	if got, err := RequestedDevice(errcode.Create, nil, &b); err != nil || *got != b {
		t.Errorf("of the revision: %v, %v", got, err)
	}
	if _, err := RequestedDevice(errcode.Create, &a, &b); err == nil {
		t.Error("two device models are taken")
	}
}
