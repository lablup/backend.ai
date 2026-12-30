package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// rootPath is the PATH of the script that runs as root.
const rootPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// rootEnviron is the environment of the script of the image: the one of the container without
// the variables of the user, with a fixed PATH and the ids of the user as main names them.
func rootEnviron(environ []string, cfg kernelentrypoint.Config) []string {
	kept := slices.DeleteFunc(slices.Clone(environ), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(cfg.UserEnvironNames, name)
	})
	return mergeEnviron(kept, []string{
		"PATH=" + rootPath,
		fmt.Sprintf("LOCAL_USER_ID=%d", cfg.UID),
		fmt.Sprintf("LOCAL_GROUP_ID=%d", cfg.MainGID),
	})
}

// addedEnviron returns the entries a script added or changed. PATH, the variables of the shell
// and the ones of the contract are not taken.
func addedEnviron(before, after []string) []string {
	skipped := append(kernelentrypoint.EnvNames(), "PATH", "PWD", "OLDPWD", "SHLVL", "_")
	var out []string
	for _, entry := range after {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.Contains(before, entry) && !slices.Contains(skipped, name) {
			out = append(out, entry)
		}
	}
	return out
}

// dumpEnv writes the environment, each entry ended by NUL.
func dumpEnv(w io.Writer) int {
	for _, entry := range os.Environ() {
		if _, err := io.WriteString(w, entry+"\x00"); err != nil {
			return kernelentrypoint.ExitFailure
		}
	}
	return kernelentrypoint.ExitOK
}

// imageBootstrap sources the script of the image and reads the environment it left.
type imageBootstrap struct {
	self   string
	script string
	sup    *supervisor
}

// run returns the added and changed variables, also of a script that failed. An image without
// an executable script has none.
func (b imageBootstrap) run(ctx context.Context, env []string) ([]string, error) {
	info, err := os.Stat(b.script)
	if err != nil || info.Mode()&0o111 == 0 {
		return nil, nil
	}
	out, err := os.CreateTemp("", "environ-*")
	if err != nil {
		return nil, fmt.Errorf("make the environment file: %w", err)
	}
	defer func() { _ = out.Close() }()
	if err := os.Remove(out.Name()); err != nil {
		return nil, fmt.Errorf("unlink the environment file: %w", err)
	}
	// The shell passes $0 and $1 to the trap, which runs however the script ends.
	sh := []string{"/bin/sh", "-c", `trap '"$0" dump-env >&3' EXIT; . "$1"`, b.self, b.script}
	status, err := b.sup.run(ctx, command{argv: sh, env: env, dir: "/", extra: []*os.File{out}})
	if err != nil {
		return nil, err
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("read the environment file: %w", err)
	}
	dump, err := io.ReadAll(out)
	if err != nil {
		return nil, fmt.Errorf("read the environment file: %w", err)
	}
	added := addedEnviron(env, strings.FieldsFunc(string(dump), func(r rune) bool { return r == 0 }))
	if status.ExitStatus() != 0 {
		return added, fmt.Errorf("%s ended with status %d", b.script, status.ExitStatus())
	}
	return added, nil
}
