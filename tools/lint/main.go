// Command lint is golangci-lint with the analyzers of this repository registered as the module
// plugin `bai`, which `.golangci.yml` enables.
//
// Usage, from the repository root:
//
//	go tool lint run
//	go tool lint fmt
//
// It takes the arguments of `golangci-lint`. Plain `golangci-lint` cannot load `.golangci.yml`
// because the plugin `bai` is not built into it. To add a rule, see `tools/lint/AGENTS.md`.
package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/golangci/golangci-lint/v2/pkg/commands"
	"github.com/golangci/plugin-module-register/register"

	"github.com/lablup/backend.ai/tools/lint/bai"
)

const golangciModule = "github.com/golangci/golangci-lint/v2"

func main() {
	register.Plugin("bai", bai.New)
	if err := commands.Execute(buildInfo()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
}

// buildInfo reports the golangci-lint version the module pins.
func buildInfo() commands.BuildInfo {
	info := commands.BuildInfo{}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == golangciModule {
				info.Version = dep.Version
			}
		}
	}
	return info
}
