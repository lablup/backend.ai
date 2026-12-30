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
	done := fifo(t)
	sup, release := newSupervisor()
	defer release()
	code := make(chan int, 1)
	go func() {
		code <- runResident(t, sup, kernelentrypoint.Config{
			SessionType: kernelentrypoint.SessionInteractive, StartupCommand: ": > " + done + "; exit 3",
		})
	}()
	// Reading the pipe ends once the command closed it.
	if _, err := os.ReadFile(done); err != nil {
		t.Fatal(err)
	}
	sup.stop(os.Interrupt)
	// The code of the signal, not the one of the command.
	if got := <-code; got != kernelentrypoint.ExitSignalBase+2 {
		t.Errorf("exit code = %d", got)
	}
}
