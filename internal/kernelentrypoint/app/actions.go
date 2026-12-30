package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
)

// ErrNotRegular is a write_file whose target is no file, such as a FIFO.
var ErrNotRegular = errors.New("the file to write is not a regular file")

// actionRunner runs the prepare actions of one start as main does (service_actions.py). Its
// errors hold the cause alone: a path or a command may hold what an earlier command printed.
type actionRunner struct {
	apps     *apps
	app      *app
	deadline <-chan time.Time // the wait for the port of this start
	cause    error            // why a command was given up
}

// Run runs one action. A relative path is read from the home.
func (r *actionRunner) Run(_ context.Context, action servicedef.Action) (servicedef.Value, error) {
	done := servicedef.Value{Text: "None"}
	var err error
	switch action.Kind {
	case servicedef.WriteFile:
		// main opens with "w+" to append, which overwrites too.
		err = r.writeFile(action)
	case servicedef.WriteTempfile:
		done.Text, err = writeTempfile(action)
	case servicedef.MakeDirectory:
		err = os.MkdirAll(r.path(action.Path), 0o777)
	case servicedef.RunCommand:
		return r.runCommand(action)
	case servicedef.Log:
		level := slog.LevelInfo
		if action.Debug {
			level = slog.LevelDebug
		}
		slog.Log(context.Background(), level, "service definition", "app", r.app.name, "message", action.Message)
	}
	if err != nil {
		return servicedef.Value{}, errorCause(err)
	}
	return done, nil
}

func (r *actionRunner) path(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(r.apps.home, path)
}

func (r *actionRunner) writeFile(action servicedef.Action) error {
	var body strings.Builder
	for _, line := range action.Body {
		body.WriteString(line + "\n")
	}
	// Without blocking, so that a FIFO without a reader does not hold the open.
	f, err := os.OpenFile(r.path(action.Filename), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NONBLOCK, 0o666)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrNotRegular
	}
	return fill(f, body.String(), action.Mode)
}

// writeTempfile writes the lines as they are and returns the path of the new file.
func writeTempfile(action servicedef.Action) (string, error) {
	f, err := os.CreateTemp("", "tmp*.py")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return f.Name(), fill(f, strings.Join(action.Body, ""), action.Mode)
}

// fill writes the content and sets the mode, an octal number.
func fill(f *os.File, content, mode string) error {
	bits, err := strconv.ParseUint(mode, 8, 12)
	if err != nil {
		return fmt.Errorf("the mode of a file is not an octal number")
	}
	if _, err := f.WriteString(content); err != nil {
		return err
	}
	return syscall.Fchmod(int(f.Fd()), uint32(bits))
}

// runCommand runs a command and returns what it wrote. As in main, its exit status is not looked
// at.
func (r *actionRunner) runCommand(action servicedef.Action) (servicedef.Value, error) {
	var none servicedef.Value
	if len(action.Command) == 0 {
		return none, fmt.Errorf("%w: an empty command", servicedef.ErrInvalidDefinition)
	}
	env := appEnviron(nil, r.app.name)
	path, err := lookPath(action.Command[0], env, r.apps.home)
	if err != nil {
		return none, err
	}
	run, err := r.start(command{path: path, argv: action.Command, env: env, dir: r.apps.home})
	if err != nil {
		return none, err
	}
	if err := r.wait(run.child); err != nil {
		return none, err
	}
	fields := map[string]string{"out": run.out.take(), "err": run.errs.take()}
	if action.Echo {
		// The output of the container that is closed fails no start.
		_, _ = os.Stdout.WriteString(fields["out"])
		_, _ = os.Stderr.WriteString(fields["err"])
	}
	return servicedef.Value{Fields: fields}, nil
}

// commandRun is a started command and its two outputs.
type commandRun struct {
	child     child
	out, errs captured
}

// start starts the command with its outputs captured. The ends it writes are closed here, so
// that an output ends once the processes closed it.
func (r *actionRunner) start(c command) (commandRun, error) {
	out, err := r.capture()
	if err != nil {
		return commandRun{}, err
	}
	defer func() { _ = out.write.Close() }()
	errs, err := r.capture()
	if err != nil {
		return commandRun{}, err
	}
	defer func() { _ = errs.write.Close() }()
	c.stdout, c.stderr = out.write, errs.write
	started, err := r.apps.sup.start(c)
	if err != nil {
		return commandRun{}, errorCause(err)
	}
	return commandRun{child: started, out: out, errs: errs}, nil
}

// capture makes a pipe for one output of a command and has it read.
func (r *actionRunner) capture() (captured, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return captured{}, errorCause(err)
	}
	c := capture{read: read, kept: make(chan string, 1)}
	select {
	case r.apps.outputs.captures <- c:
		return captured{capture: c, write: write}, nil
	case <-r.apps.sup.stopped:
		defer func() { _ = read.Close() }()
		defer func() { _ = write.Close() }()
		r.cause = ErrStopped
		return captured{}, r.cause
	}
}

// wait waits for the command. A stop of the app or of the kernel and the end of the wait of the
// start end it.
func (r *actionRunner) wait(started child) error {
	select {
	case <-started.ended:
		return nil
	case <-r.app.abort:
		r.cause = ErrAppStopped
	case <-r.apps.sup.stopped:
		r.cause = ErrStopped
	case <-r.deadline:
		r.cause = ErrAppTimeout
	}
	if remains := r.apps.end(appProcesses{name: r.app.name, group: started.pid}); remains != nil {
		r.cause = remains
	}
	return r.cause
}
