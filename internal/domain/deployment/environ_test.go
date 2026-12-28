package deployment_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func environOf(t *testing.T, name string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]string{name: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestEnvironNamesOfTheCreatesAndTheRevisionAdds(t *testing.T) {
	image := entity.NewID[entity.ImageKind](uuid.Nil)
	folder := entity.NewID[entity.VFolderKind](uuid.Nil)
	checks := map[string]func(json.RawMessage) error{
		"deployment": func(env json.RawMessage) error {
			in := component("a").Create
			in.Revision.Environ = env
			return in.Validate()
		},
		"model deployment": func(env json.RawMessage) error {
			in := component("a").Create
			in.Revision.Environ, in.Revision.ModelMount = env, &deployment.ModelMountInput{VFolderID: folder}
			return in.ValidateModel()
		},
		"revision add": func(env json.RawMessage) error {
			return deployment.AddRevisionInput{Revision: deployment.RevisionInput{ImageID: &image, Environ: env}}.Validate()
		},
		"model revision add": func(env json.RawMessage) error {
			return deployment.AddModelRevisionInput{Revision: deployment.RevisionInput{
				ImageID: &image, Environ: env, ModelMount: &deployment.ModelMountInput{VFolderID: folder},
			}}.Validate()
		},
		"deployment group": func(env json.RawMessage) error {
			c := component("a")
			c.Create.Revision.Environ = env
			return groupInput(c).Validate()
		},
		"runtime variant preset value": func(env json.RawMessage) error {
			var names map[string]string
			if err := json.Unmarshal(env, &names); err != nil {
				return err
			}
			var values []deployment.PresetValue
			for name := range names {
				values = append(values, presetValue("env", "str", name, "s3cret"))
			}
			_, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
				ServedName: servedName, Values: values,
				Definitions: definitions(`{"models":[{"service":{"port":8000,"start_command":"serve"}}]}`),
			})
			return err
		},
	}
	for path, check := range checks {
		t.Run(path, func(t *testing.T) {
			for _, name := range []string{"A=B", "A B", "1A", "", "bootstrap.sh"} {
				err := check(environOf(t, name))
				if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), strconv.Quote(name)) || strings.Contains(err.Error(), "s3cret") {
					t.Errorf("%q: err = %v, want InvalidInput that names it and not the value", name, err)
				}
			}
			if err := check(environOf(t, "a.b")); err != nil {
				t.Errorf("a.b: %v", err)
			}
		})
	}
}
