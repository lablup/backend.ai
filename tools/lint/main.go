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
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/golangci/golangci-lint/v2/pkg/commands"
	"github.com/golangci/plugin-module-register/register"
	"github.com/lablup/devflow/lint/devflow"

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
	info, err := buildInfo()
	if err != nil {
		return err
	}
	return commands.Execute(info)
}

// buildInfo reports the golangci-lint version the module pins, followed by a hash of the code
// structure data. golangci-lint salts its cache with the version and does not see the data, so a
// change of the data has to change the version.
func buildInfo() (commands.BuildInfo, error) {
	info := commands.BuildInfo{}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range bi.Deps {
			if dep.Path == golangciModule {
				info.Version = dep.Version
			}
		}
	}
	root, err := moduleRoot()
	if err != nil {
		return info, err
	}
	sum, err := codemap.Checksum(filepath.Join(root, filepath.FromSlash(codemap.Dir)))
	if err != nil {
		return info, fmt.Errorf("read the code structure data: %w", err)
	}
	info.Version += "+code." + sum
	return info, nil
}

// moduleRoot returns the nearest directory with a go.mod, from the working directory up.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		_, err := os.Stat(filepath.Join(dir, "go.mod"))
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if dir == filepath.Dir(dir) {
			return "", errors.New("no go.mod in the working directory or above it")
		}
		dir = filepath.Dir(dir)
	}
}
