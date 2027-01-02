package rules

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// devflowConfig is the settings of `devflow` in .golangci.yml that the tests compare.
type devflowConfig struct {
	AnyUse struct {
		Allow []string `yaml:"allow"`
	} `yaml:"anyuse"`
	SiblingImport struct {
		Groups []struct {
			Dir    string   `yaml:"dir"`
			Shared []string `yaml:"shared"`
		} `yaml:"groups"`
	} `yaml:"siblingimport"`
}

func readDevflowConfig(t *testing.T) devflowConfig {
	t.Helper()
	data, err := os.ReadFile("../../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Linters struct {
			Settings struct {
				Custom struct {
					Devflow struct {
						Settings devflowConfig `yaml:"settings"`
					} `yaml:"devflow"`
				} `yaml:"custom"`
			} `yaml:"settings"`
		} `yaml:"linters"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	return config.Linters.Settings.Custom.Devflow.Settings
}

func TestSharedAPIStoreIsTheSharedOfSiblingImport(t *testing.T) {
	for _, group := range readDevflowConfig(t).SiblingImport.Groups {
		if group.Dir != apiStoreDir {
			continue
		}
		got, want := slices.Sorted(slices.Values(group.Shared)), slices.Sorted(slices.Values(sharedAPIStore()))
		if !slices.Equal(got, want) {
			t.Errorf("shared of %s = %q, sharedAPIStore() = %q", apiStoreDir, got, want)
		}
		return
	}
	t.Errorf("siblingimport has no group %s", apiStoreDir)
}

// A directory that may use `any` is one directory, not a package of an entity and not under
// internal/domain.
func TestAnyUseAllowHasNoEntityPackage(t *testing.T) {
	config := readDevflowConfig(t)
	if len(config.AnyUse.Allow) == 0 || len(config.SiblingImport.Groups) == 0 {
		t.Fatalf("no anyuse.allow or no siblingimport.groups: %+v", config)
	}
	for _, dir := range config.AnyUse.Allow {
		if strings.HasSuffix(dir, "/...") {
			t.Errorf("%s includes its subdirectories", dir)
		}
		if strings.HasPrefix(dir, "internal/domain") {
			t.Errorf("%s is under internal/domain", dir)
		}
		for _, group := range config.SiblingImport.Groups {
			rest, found := strings.CutPrefix(dir, group.Dir+"/")
			name, _, _ := strings.Cut(rest, "/")
			if found && !slices.Contains(group.Shared, name) {
				t.Errorf("%s is an entity package", dir)
			}
		}
	}
}
