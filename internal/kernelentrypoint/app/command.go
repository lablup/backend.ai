package app

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// userCommand is the command of the kernel: the startup command, run by the shell as the kernel
// runner of main runs a batch command, else the command of the image, run without one in the
// working directory of the image.
type userCommand struct {
	startup string
	image   []string
	home    string
}

// none reports whether there is no command to run.
func (u userCommand) none() bool { return u.startup == "" && len(u.image) == 0 }

// resolve returns the child to start. The error tells why the command of the image cannot be run.
func (u userCommand) resolve() (command, error) {
	if u.startup != "" {
		return command{argv: []string{"/bin/sh", "-c", u.startup}, env: os.Environ(), dir: u.home}, nil
	}
	path, err := exec.LookPath(u.image[0])
	// A path with an error is one found in a relative directory of PATH, which a shell runs.
	if err != nil && path == "" {
		// What is there cannot be run, as a shell tells it. A name with a slash is a path.
		if strings.Contains(u.image[0], "/") {
			if _, statErr := os.Stat(u.image[0]); !os.IsNotExist(statErr) {
				return command{}, &os.PathError{Op: "exec", Path: u.image[0], Err: syscall.EACCES}
			}
		} else if onPath(u.image[0]) {
			return command{}, &os.PathError{Op: "exec", Path: u.image[0], Err: syscall.EACCES}
		}
		return command{}, &os.PathError{Op: "exec", Path: u.image[0], Err: syscall.ENOENT}
	}
	return command{path: path, argv: u.image, env: os.Environ()}, nil
}

// onPath reports whether a directory of PATH holds a file of the name.
func onPath(name string) bool {
	return slices.ContainsFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !info.IsDir()
	})
}

// endsWithCommand reports whether the entrypoint ends when the command does: a batch session and
// a replica do.
func endsWithCommand(t kernelentrypoint.SessionType) bool {
	return t == kernelentrypoint.SessionBatch || t == kernelentrypoint.SessionInference
}

// runCommand runs the command and returns its exit code. The command and its path are not logged.
func (r resident) runCommand(ctx context.Context, u userCommand) int {
	c, err := u.resolve()
	if err != nil {
		return cannotRun(err)
	}
	started, err := r.sup.start(c)
	if err != nil {
		// No child starts after an end signal, whose exit code the entrypoint takes.
		if r.sup.signal() != 0 {
			return kernelentrypoint.ExitFailure
		}
		return cannotRun(err)
	}
	status, err := r.sup.wait(ctx, started.ended)
	if err != nil {
		slog.Error("the command did not end", "error", err)
		return kernelentrypoint.ExitFailure
	}
	code := status.ExitStatus()
	if status.Signaled() {
		code = kernelentrypoint.ExitSignalBase + int(status.Signal())
	}
	slog.Info("the command ended", "exit_code", code)
	return code
}

// cannotRun logs why a command did not start and returns the exit code of a shell for it.
func cannotRun(err error) int {
	code := kernelentrypoint.ExitNotExecutable
	if os.IsNotExist(err) {
		code = kernelentrypoint.ExitNotFound
	}
	// The error of a path names the command: only its cause is logged.
	reason := "unknown"
	if p, ok := err.(*os.PathError); ok {
		reason = p.Err.Error()
	}
	slog.Error("the command cannot be run", "reason", reason, "exit_code", code)
	return code
}
