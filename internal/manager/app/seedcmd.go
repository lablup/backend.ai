package app

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	rolepresetstore "github.com/lablup/backend.ai/internal/store/api/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// SeedCommand is the first argument of the command that loads the seed files.
const SeedCommand = "seed"

// SeedMain runs `manager seed apply [dir] [flags]` for cmd/manager and returns the exit code.
// args follow the word seed.
func SeedMain(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runSeed(ctx, args, seedProcess{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr})
}

const (
	// seedUsage is printed for a missing or an unknown subcommand of `manager seed`.
	seedUsage = "usage: manager seed apply [dir] [flags]"
	// defaultSeedDir is the directory `manager seed apply` reads when none is given.
	defaultSeedDir = "seeds/manager"
	// rolePresetSeedKind is the kind of the files in the directory of the same name.
	rolePresetSeedKind = "role_preset"
)

// seedProcess is what runSeed takes from the operating system.
type seedProcess struct {
	getenv         func(string) string
	stdout, stderr io.Writer
}

// runSeed runs `manager seed apply [dir] [flags]` and returns the exit code. It runs outside the
// server on the same flags as the server. For each file of <dir>/role_preset it makes the role
// presets of the file the way the API does (rolepresetstore.Seed): a preset of that name is
// made, or made equal to the file when it exists, so a second run changes nothing. Then it makes
// the definitions of <dir>/app_config_definition and the allow list items of
// <dir>/app_config_allow_list, then the metric preset categories of <dir>/metric_preset_category
// and the metric presets of <dir>/metric_preset, each by the id of the file and left as it is
// when it exists (a directory that is absent has none). Last it makes the runtime variants of
// <dir>/runtime_variant and the presets of <dir>/runtime_variant_preset, each by the id of the
// file and left as it is when a row of the id or the name exists. The pass has no acting
// user and runs as the worker.
func runSeed(ctx context.Context, args []string, p seedProcess) int {
	stdout, stderr := p.stdout, p.stderr
	if len(args) == 0 || args[0] != "apply" {
		_, _ = fmt.Fprintln(stderr, seedUsage)
		return 2
	}
	dir, flags := "", args[1:]
	if len(flags) > 0 && !strings.HasPrefix(flags[0], "-") {
		dir, flags = flags[0], flags[1:]
	}
	parsed, err := parseOptionsRest(flags, p.getenv, stderr, seedUsage)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: invalid options: %v\n", err)
		return 2
	}
	opts, rest := parsed.options, parsed.rest
	if len(rest) > 1 || (len(rest) == 1 && dir != "") {
		_, _ = fmt.Fprintf(stderr, "seed: unexpected arguments %q\n%s\n", rest, seedUsage)
		return 2
	}
	if len(rest) == 1 {
		dir = rest[0]
	}
	if dir == "" {
		dir = defaultSeedDir
	}
	c, err := opts.Complete()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: invalid options: %v\n", err)
		return 2
	}
	presets, err := readRolePresetSeeds(filepath.Join(dir, rolePresetSeedKind))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	for _, in := range presets {
		if err := rolepresetstore.ValidateSeed(in); err != nil {
			_, _ = fmt.Fprintf(stderr, "seed: role_preset %s: %v\n", in.Name, err)
			return 1
		}
	}
	appConfigs, err := readAppConfigSeeds(dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	metricPresets, err := readMetricPresetSeeds(dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	runtimeVariants, err := readRuntimeVariantSeeds(dir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	pools, err := db.OpenPools(ctx, c.postgres)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	defer pools.Close()
	runtimeVariantStores, err := newSeedRuntimeVariantStores(ctx, pools)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	if err := runtimeVariantStores.checkVariants(ctx, runtimeVariants); err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	store, err := newSeedRolePresetStore(ctx, pools)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	for _, in := range presets {
		res, err := store.Seed(ctx, in)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "seed: role_preset %s: %v\n", in.Name, err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "role_preset %s: %s\n", in.Name, seedOutcome(res))
	}
	if err := applyAppConfigSeeds(ctx, pools, appConfigs, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	if err := applyMetricPresetSeeds(ctx, pools, metricPresets, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	if err := runtimeVariantStores.apply(ctx, runtimeVariants, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "seed: %v\n", err)
		return 1
	}
	return 0
}

func seedOutcome(r rolepreset.SeedResult) string {
	switch {
	case r.Created:
		return "created"
	case r.Changed:
		return "updated"
	}
	return "unchanged"
}

// newSeedRolePresetStore builds the role preset store the way the server does.
func newSeedRolePresetStore(ctx context.Context, pools *db.Pools) (*rolepresetstore.Store, error) {
	singletons, err := rbacstore.LoadSingletons(ctx, pools.Primary())
	if err != nil {
		return nil, fmt.Errorf("load the global singletons: %w", err)
	}
	wake, err := wakeup.New(pools.Primary(), wakeup.Options{})
	if err != nil {
		return nil, fmt.Errorf("build the wake-up notifier: %w", err)
	}
	return rolepresetstore.New(rolepresetstore.Deps{
		Pools:     pools,
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake,
	})
}

// rolePresetSeedFile is a file of <dir>/role_preset. An unknown key is an error, so a field the
// API does not take cannot stay in a file unnoticed.
type rolePresetSeedFile struct {
	Kind    string                `yaml:"kind"`
	Version int                   `yaml:"version"`
	Items   []rolePresetSeedEntry `yaml:"items"`
}

// rolePresetSeedEntry is one role preset of a file. Permissions maps an entity type to the
// operations it gives: read, update, create, soft_delete and hard_delete.
type rolePresetSeedEntry struct {
	Name              string              `yaml:"name"`
	ScopeType         string              `yaml:"scope_type"`
	RoleNameTemplate  *string             `yaml:"role_name_template"`
	AutoAssign        bool                `yaml:"auto_assign"`
	AutoAssignToOwner bool                `yaml:"auto_assign_to_owner"`
	Permissions       map[string][]string `yaml:"permissions"`
}

// readRolePresetSeeds reads the files of dir in the order of their names.
func readRolePresetSeeds(dir string) ([]rolepreset.CreateInput, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s has no .yaml file", dir)
	}
	slices.Sort(names)
	var out []rolepreset.CreateInput
	for _, name := range names {
		items, err := readRolePresetSeedFile(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, items...)
	}
	return out, nil
}

func readRolePresetSeedFile(name string) ([]rolepreset.CreateInput, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var file rolePresetSeedFile
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}
	if file.Kind != rolePresetSeedKind || file.Version != 1 {
		return nil, fmt.Errorf("kind %q version %d, want %s version 1", file.Kind, file.Version, rolePresetSeedKind)
	}
	out := make([]rolepreset.CreateInput, 0, len(file.Items))
	for _, e := range file.Items {
		perms, err := e.permissionItems()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name, err)
		}
		out = append(out, rolepreset.CreateInput{
			Name:              e.Name,
			ScopeType:         entity.Type(e.ScopeType),
			RoleNameTemplate:  e.RoleNameTemplate,
			AutoAssign:        e.AutoAssign,
			AutoAssignToOwner: e.AutoAssignToOwner,
			Permissions:       perms,
		})
	}
	return out, nil
}

// permissionItems turns the map of entity types and operation names into the pairs the API takes,
// in the order of the entity type and the operation.
func (e rolePresetSeedEntry) permissionItems() ([]rolepreset.PermissionItem, error) {
	var out []rolepreset.PermissionItem
	for entityType, ops := range e.Permissions {
		for _, op := range ops {
			bit, ok := seedOperations(op)
			if !ok {
				return nil, fmt.Errorf("%s: %q is not an operation", entityType, op)
			}
			out = append(out, rolepreset.PermissionItem{EntityType: entityType, Bit: bit})
		}
	}
	slices.SortFunc(out, func(a, b rolepreset.PermissionItem) int {
		if c := strings.Compare(a.EntityType, b.EntityType); c != 0 {
			return c
		}
		return int(a.Bit) - int(b.Bit)
	})
	return out, nil
}

func seedOperations(name string) (rbac.Permission, bool) {
	switch name {
	case "read":
		return rbac.PermissionRead, true
	case "update":
		return rbac.PermissionUpdate, true
	case "create":
		return rbac.PermissionCreate, true
	case "soft_delete":
		return rbac.PermissionSoftDelete, true
	case "hard_delete":
		return rbac.PermissionHardDelete, true
	}
	return 0, false
}
