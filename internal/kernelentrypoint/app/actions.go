package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/servicedef"
)

// maxActionOutput is how much of each output of a command of an action is read.
const maxActionOutput = 1 << 20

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
	f, err := os.OpenFile(r.path(action.Filename), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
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
	path, err := lookPath(action.Command[0])
	if err != nil {
		return none, err
	}
	// Files, not pipes: a process the command leaves behind holds up nothing.
	out, err := scratchFile()
	if err != nil {
		return none, errorCause(err)
	}
	defer func() { _ = out.Close() }()
	errs, err := scratchFile()
	if err != nil {
		return none, errorCause(err)
	}
	defer func() { _ = errs.Close() }()
	started, err := r.apps.sup.start(command{
		path: path, argv: action.Command, env: appEnviron(nil, r.app.name), dir: r.apps.home,
		stdout: out, stderr: errs,
	})
	if err != nil {
		return none, errorCause(err)
	}
	if err := r.wait(started); err != nil {
		return none, err
	}
	fields := map[string]string{}
	for name, f := range map[string]*os.File{"out": out, "err": errs} {
		data, err := io.ReadAll(io.NewSectionReader(f, 0, maxActionOutput))
		if err != nil {
			return none, errorCause(err)
		}
		fields[name] = string(data)
	}
	if action.Echo {
		// The output of the container that is closed fails no start.
		_, _ = os.Stdout.WriteString(fields["out"])
		_, _ = os.Stderr.WriteString(fields["err"])
	}
	return servicedef.Value{Fields: fields}, nil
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

// scratchFile is a file without a name, gone once closed.
func scratchFile() (*os.File, error) {
	f, err := os.CreateTemp("", "bai-action-*")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		defer func() { _ = f.Close() }()
		return nil, err
	}
	return f, nil
}
