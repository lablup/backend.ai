package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	appconfigstore "github.com/lablup/backend.ai/internal/store/api/appconfig"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const (
	// appConfigDefinitionSeedKind is the kind of the files in the directory of the same name.
	appConfigDefinitionSeedKind = "app_config_definition"
	// appConfigAllowListSeedKind is the kind of the files in the directory of the same name.
	appConfigAllowListSeedKind = "app_config_allow_list"
)

// appConfigSeeds are the app config items of the seed directory.
type appConfigSeeds struct {
	definitions []appconfig.DefinitionCreateInput
	allowList   []appconfig.AllowListItemSeedInput
}

// appConfigDefinitionSeedFile is a file of <dir>/app_config_definition.
type appConfigDefinitionSeedFile struct {
	Kind    string                         `yaml:"kind"`
	Version int                            `yaml:"version"`
	Items   []appConfigDefinitionSeedEntry `yaml:"items"`
}

type appConfigDefinitionSeedEntry struct {
	ConfigName string `yaml:"config_name"`
}

// appConfigAllowListSeedFile is a file of <dir>/app_config_allow_list.
type appConfigAllowListSeedFile struct {
	Kind    string                        `yaml:"kind"`
	Version int                           `yaml:"version"`
	Items   []appConfigAllowListSeedEntry `yaml:"items"`
}

type appConfigAllowListSeedEntry struct {
	ConfigName string `yaml:"config_name"`
	ScopeType  string `yaml:"scope_type"`
	Rank       int32  `yaml:"rank"`
}

// readAppConfigSeeds reads the files of <dir>/app_config_definition and <dir>/app_config_allow_list
// and checks each item with the checks of a create. A directory that does not exist has no items.
func readAppConfigSeeds(dir string) (appConfigSeeds, error) {
	var out appConfigSeeds
	var err error
	if out.definitions, err = readSeedKind(filepath.Join(dir, appConfigDefinitionSeedKind), readAppConfigDefinitionSeedFile); err != nil {
		return appConfigSeeds{}, err
	}
	if out.allowList, err = readSeedKind(filepath.Join(dir, appConfigAllowListSeedKind), readAppConfigAllowListSeedFile); err != nil {
		return appConfigSeeds{}, err
	}
	for _, in := range out.definitions {
		if err := in.Validate(); err != nil {
			return appConfigSeeds{}, fmt.Errorf("%s %s: %w", appConfigDefinitionSeedKind, in.Name, err)
		}
	}
	for _, in := range out.allowList {
		if err := in.Validate(); err != nil {
			return appConfigSeeds{}, fmt.Errorf("%s %s/%s: %w", appConfigAllowListSeedKind, in.DefinitionName, in.ScopeType, err)
		}
	}
	return out, nil
}

// readSeedKind reads the .yaml files of dir in the order of their names. It returns no item for
// a directory that does not exist.
func readSeedKind[T any](dir string, readFile func(string) ([]T, error)) ([]T, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s has no .yaml file", dir)
	}
	slices.Sort(names)
	var out []T
	for _, name := range names {
		items, err := readFile(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, items...)
	}
	return out, nil
}

func decodeSeedFile[F any](name string) (F, error) {
	var file F
	data, err := os.ReadFile(name)
	if err != nil {
		return file, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(&file)
	return file, err
}

func checkSeedKind(kind string, version int, want string) error {
	if kind != want || version != 1 {
		return fmt.Errorf("kind %q version %d, want %s version 1", kind, version, want)
	}
	return nil
}

func readAppConfigDefinitionSeedFile(name string) ([]appconfig.DefinitionCreateInput, error) {
	file, err := decodeSeedFile[appConfigDefinitionSeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, appConfigDefinitionSeedKind); err != nil {
		return nil, err
	}
	out := make([]appconfig.DefinitionCreateInput, 0, len(file.Items))
	for _, e := range file.Items {
		out = append(out, appconfig.DefinitionCreateInput{Name: e.ConfigName})
	}
	return out, nil
}

func readAppConfigAllowListSeedFile(name string) ([]appconfig.AllowListItemSeedInput, error) {
	file, err := decodeSeedFile[appConfigAllowListSeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, appConfigAllowListSeedKind); err != nil {
		return nil, err
	}
	out := make([]appconfig.AllowListItemSeedInput, 0, len(file.Items))
	for _, e := range file.Items {
		out = append(out, appconfig.AllowListItemSeedInput{DefinitionName: e.ConfigName, ScopeType: appconfig.ScopeType(e.ScopeType), Rank: e.Rank})
	}
	return out, nil
}

// applyAppConfigSeeds makes the definitions, then the allow list items, and prints a line for each.
func applyAppConfigSeeds(ctx context.Context, pools *db.Pools, seeds appConfigSeeds, stdout io.Writer) error {
	if len(seeds.definitions) == 0 && len(seeds.allowList) == 0 {
		return nil
	}
	singletons, err := rbacstore.LoadSingletons(ctx, pools.Primary())
	if err != nil {
		return fmt.Errorf("load the global singletons: %w", err)
	}
	wake, err := wakeup.New(pools.Primary(), wakeup.Options{})
	if err != nil {
		return fmt.Errorf("build the wake-up notifier: %w", err)
	}
	recorder, err := newAuditRecorder()
	if err != nil {
		return err
	}
	deps := appconfigstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	}
	definitions, err := appconfigstore.New(deps)
	if err != nil {
		return err
	}
	allowList, err := appconfigstore.NewAllowList(deps)
	if err != nil {
		return err
	}
	for _, in := range seeds.definitions {
		res, err := definitions.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s: %w", appConfigDefinitionSeedKind, in.Name, err)
		}
		outcome := "unchanged"
		if res.Created {
			outcome = "created"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", appConfigDefinitionSeedKind, in.Name, outcome)
	}
	for _, in := range seeds.allowList {
		res, err := allowList.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s/%s: %w", appConfigAllowListSeedKind, in.DefinitionName, in.ScopeType, err)
		}
		outcome := "unchanged"
		if res.Created {
			outcome = "created"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s/%s: %s\n", appConfigAllowListSeedKind, in.DefinitionName, in.ScopeType, outcome)
	}
	return nil
}
