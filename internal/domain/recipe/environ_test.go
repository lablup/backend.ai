package recipe_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestEnvironNamesOfDeploymentRecipes(t *testing.T) {
	for _, kind := range []recipe.Kind{recipe.KindDeployment, recipe.KindModelDeployment} {
		checks := map[string]func(name string) error{
			"settings": func(name string) error {
				raw, err := json.Marshal(map[string]any{"initialRevision": map[string]any{"environ": map[string]string{name: "s3cret"}}})
				if err != nil {
					return err
				}
				_, err = recipe.Parse(kind, raw)
				return err
			},
			"input target": func(name string) error {
				revision := recipe.Revision{
					Common:         parse(t, kind, `{}`),
					Inputs:         []recipe.Input{{Name: "token", Type: recipe.InputText, Target: recipe.Target{Environ: &name}}},
					Configurations: []recipe.Configuration{{Name: "one", Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}}},
				}
				return revision.Check()
			},
		}
		for path, check := range checks {
			t.Run(string(kind)+" "+path, func(t *testing.T) {
				for _, name := range []string{"A=B", "A B", "1A", "", "bootstrap.sh"} {
					err := check(name)
					if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), strconv.Quote(name)) || strings.Contains(err.Error(), "s3cret") {
						t.Errorf("%q: err = %v, want InvalidInput that names it and not the value", name, err)
					}
				}
				if err := check("a.b"); err != nil {
					t.Errorf("a.b: %v", err)
				}
			})
		}
	}
}
