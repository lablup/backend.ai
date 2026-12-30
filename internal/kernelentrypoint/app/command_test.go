package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

func TestRunCommandExitCodes(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "plain"), "#!/bin/sh\n", 0o644)
	writeFile(t, filepath.Join(dir, "lost"), "#!/no/such/shell\n", 0o755)
	writeFile(t, filepath.Join(dir, "five"), "#!/bin/sh\nexit 5\n", 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := resident{sup: running(t)}
	for name, tc := range map[string]struct {
		cmd  userCommand
		want int
	}{
		"a startup command that succeeds":     {userCommand{startup: "true", home: dir}, 0},
		"a startup command that fails":        {userCommand{startup: "exit 3", home: dir}, 3},
		"a command a signal ended":            {userCommand{startup: "kill -KILL $$", home: dir}, 137},
		"the startup command runs in home":    {userCommand{startup: "test -x ./five", home: dir}, 0},
		"the startup command goes first":      {userCommand{startup: "exit 4", image: []string{"five"}, home: dir}, 4},
		"a command of the image on the PATH":  {userCommand{image: []string{"five"}}, 5},
		"no shell for the command":            {userCommand{image: []string{"sh", "-c", "exit $1", "$0", "6"}}, 6},
		"a command that is not there":         {userCommand{image: []string{"no-such-command"}}, kernelentrypoint.ExitNotFound},
		"a path that is not there":            {userCommand{image: []string{dir + "/none"}}, kernelentrypoint.ExitNotFound},
		"a script without its interpreter":    {userCommand{image: []string{dir + "/lost"}}, kernelentrypoint.ExitNotFound},
		"a file that is not executable":       {userCommand{image: []string{dir + "/plain"}}, kernelentrypoint.ExitNotExecutable},
		"a directory":                         {userCommand{image: []string{dir}}, kernelentrypoint.ExitNotExecutable},
		"a startup command that is not there": {userCommand{startup: "no-such-command", home: dir}, kernelentrypoint.ExitNotFound},
	} {
		if got := r.runCommand(t.Context(), tc.cmd); got != tc.want {
			t.Errorf("%s: exit code = %d, want %d", name, got, tc.want)
		}
	}
}

// runResident runs the resident stage of a session until it ends.
func runResident(t *testing.T, sup *supervisor, cfg kernelentrypoint.Config) int {
	t.Helper()
	cfg.BootstrapDir = t.TempDir()
	r := resident{cfg: cfg, sup: sup, home: cfg.BootstrapDir, addr: "127.0.0.1:0"}
	return supervise(context.Background(), sup, r.run)
}

func TestResidentEndsWithItsCommand(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the resident stage does not run as root")
	}
	for name, tc := range map[string]struct {
		cfg  kernelentrypoint.Config
		want int
	}{
		"a batch session":             {kernelentrypoint.Config{SessionType: kernelentrypoint.SessionBatch, StartupCommand: "exit 3"}, 3},
		"a replica":                   {kernelentrypoint.Config{SessionType: kernelentrypoint.SessionInference, StartupCommand: "exit 0"}, 0},
		"a batch without a command":   {kernelentrypoint.Config{SessionType: kernelentrypoint.SessionBatch}, kernelentrypoint.ExitFailure},
		"a replica without a command": {kernelentrypoint.Config{SessionType: kernelentrypoint.SessionInference}, kernelentrypoint.ExitFailure},
	} {
		sup, release := newSupervisor()
		if got := runResident(t, sup, tc.cfg); got != tc.want {
			t.Errorf("%s: exit code = %d, want %d", name, got, tc.want)
		}
		release()
	}
}

func TestInteractiveResidentOutlivesItsCommand(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the resident stage does not run as root")
	}
	sup, release := newSupervisor()
	defer release()
	cfg := kernelentrypoint.Config{
		SessionType: kernelentrypoint.SessionInteractive, StartupCommand: "exit 3", BootstrapDir: t.TempDir(),
	}
	stays := make(chan struct{}, 1)
	r := resident{cfg: cfg, sup: sup, home: cfg.BootstrapDir, addr: "127.0.0.1:0", stays: stays}
	code := make(chan int, 1)
	go func() { code <- supervise(context.Background(), sup, r.run) }()
	// The resident stays once the command was waited for, so the signal comes after it.
	select {
	case <-stays:
	case got := <-code:
		t.Fatalf("the resident ended with its command: %d", got)
	}
	sup.stop(os.Interrupt)
	if got := <-code; got != kernelentrypoint.ExitSignalBase+2 {
		t.Errorf("exit code = %d", got)
	}
}

func TestRunCommandSearchesThePath(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(first, "plain"), "#!/bin/sh\n", 0o644)
	writeFile(t, filepath.Join(first, "both"), "#!/bin/sh\nexit 6\n", 0o644)
	writeFile(t, filepath.Join(second, "both"), "#!/bin/sh\nexit 7\n", 0o755)
	if err := os.Mkdir(filepath.Join(first, "directory"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := resident{sup: running(t)}
	path := first + string(os.PathListSeparator) + second
	for name, tc := range map[string]struct {
		path, command string
		want          int
		permission    bool
	}{
		"a file that is not executable": {path, "plain", kernelentrypoint.ExitNotExecutable, true},
		"an executable one behind it":   {path, "both", 7, false},
		"a directory":                   {path, "directory", kernelentrypoint.ExitNotFound, false},
		"an empty PATH":                 {"", "both", kernelentrypoint.ExitNotFound, false},
	} {
		t.Setenv("PATH", tc.path)
		cmd := userCommand{image: []string{tc.command}}
		if _, err := cmd.resolve(); os.IsPermission(err) != tc.permission {
			t.Errorf("%s: %v", name, err)
		}
		if got := r.runCommand(t.Context(), cmd); got != tc.want {
			t.Errorf("%s: exit code = %d, want %d", name, got, tc.want)
		}
	}
}
