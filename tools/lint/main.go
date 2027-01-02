// Command lint is golangci-lint with two module plugins that `.golangci.yml` enables: `bai`, the
// analyzers of this repository, and `devflow`, the shared analyzers of github.com/lablup/devflow.
//
// Usage, from the repository root:
//
//	go tool lint run
//	go tool lint fmt
//
// It takes the arguments of `golangci-lint`. Plain `golangci-lint` cannot load `.golangci.yml`
// because the plugins are not built into it. To add a rule, see `tools/lint/AGENTS.md`.
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/golangci/golangci-lint/v2/pkg/commands"
	"github.com/golangci/plugin-module-register/register"
	"github.com/lablup/devflow/lint/devflow"
	"github.com/lablup/devflow/lint/layers"

	"github.com/lablup/backend.ai/tools/internal/codemap"
	"github.com/lablup/backend.ai/tools/lint/bai"
)

const golangciModule = "github.com/golangci/golangci-lint/v2"

func main() {
	register.Plugin("bai", bai.New)
	register.Plugin(devflow.Name, devflow.New)
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
}

func run() error {
	version, err := layers.Version(golangciVersion(), codemap.Config)
	if err != nil {
		return fmt.Errorf("version of the lint command: %w", err)
	}
	return commands.Execute(commands.BuildInfo{Version: version})
}

// golangciVersion returns the golangci-lint version the module pins.
func golangciVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == golangciModule {
				return dep.Version
			}
		}
	}
	return ""
}
