package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/manager/roleseed"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
	presets, err := roleseed.Read(filepath.Join(dir, roleseed.Kind))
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
	recorder, err := newAuditRecorder()
	if err != nil {
		return nil, err
	}
	return rolepresetstore.New(rolepresetstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
}
