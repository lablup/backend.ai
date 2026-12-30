package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// rootPath is the PATH of the script that runs as root.
const rootPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// dumpPoll is how often the reader of the environment looks whether the script ended.
const dumpPoll = 50 * time.Millisecond

// dumpFD is the file descriptor the environment is written to. A script of an image takes the low
// ones for itself, such as `exec 3>&1`.
const dumpFD = 99

// dumpEnd ends a whole dump: the NUL of the last entry and one more.
const dumpEnd = "\x00\x00"

// rootEnviron is the environment of the root stage and of the script of the image: the one of
// the container without the variables of the user, with a fixed PATH, and the home and the ids
// of the user as main gives them.
func rootEnviron(environ []string, cfg kernelentrypoint.Config) []string {
	return mergeEnviron(withoutNames(environ, cfg.UserEnvironNames), []string{
		"PATH=" + rootPath,
		"HOME=" + homeDir,
		fmt.Sprintf("LOCAL_USER_ID=%d", cfg.UID),
		fmt.Sprintf("LOCAL_GROUP_ID=%d", cfg.MainGID),
	})
}

// residentEnviron is the environment of the user: the one of the container, then what the
// script of the image added. A variable the user set keeps the value of the user.
func residentEnviron(container, added []string, cfg kernelentrypoint.Config) []string {
	return mergeEnviron(container, withoutNames(added, cfg.UserEnvironNames),
		[]string{"HOME=" + homeDir, "USER=" + userName, "LOGNAME=" + userName})
}

func withoutNames(environ, names []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(names, name)
	})
}

// replaceEnviron makes environ the environment of this process.
func replaceEnviron(environ []string) error {
	os.Clearenv()
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	return nil
}

// addedEnviron returns the entries a script added or changed. PATH, the variables of the shell
// and the ones of the contract are not taken.
func addedEnviron(before, after []string) []string {
	skipped := append(kernelentrypoint.EnvNames(), "PATH", "PWD", "OLDPWD", "SHLVL", "_", "__bai_status")
	return slices.DeleteFunc(withoutNames(after, skipped), func(entry string) bool {
		return slices.Contains(before, entry)
	})
}

// dumpEnv writes the environment, each entry ended by NUL and the whole by one more.
func dumpEnv(w io.Writer) int {
	text := strings.Join(os.Environ(), "\x00") + dumpEnd
	if _, err := io.WriteString(w, text); err != nil {
		return kernelentrypoint.ExitFailure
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
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("make the environment pipe: %w", err)
	}
	defer func() { _ = r.Close() }()
	ended, err := b.start(env, w)
	if err != nil {
		return nil, err
	}
	read, err := b.read(ctx, r, ended)
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", b.script, err)
	}
	// The first whole dump counts.
	var added []string
	dump, _, whole := strings.Cut(read.dump, dumpEnd)
	if whole {
		added = addedEnviron(env, strings.Split(dump, "\x00"))
	}
	if read.status.ExitStatus() != 0 {
		return added, fmt.Errorf("%s ended with status %d", b.script, read.status.ExitStatus())
	}
	if !whole {
		// Such as a script that replaced the shell with exec.
		return nil, fmt.Errorf("%s left no environment", b.script)
	}
	return added, nil
}

// start runs the script with w as its file descriptor dumpFD, and closes w here.
func (b imageBootstrap) start(env []string, w *os.File) (<-chan syscall.WaitStatus, error) {
	defer func() { _ = w.Close() }()
	// The dump follows the script, also one that replaced the EXIT trap. The trap covers a
	// script that exits. The shell passes $0 and $1.
	const text = `trap '"$0" dump-env' EXIT; . "$1"; __bai_status=$?; "$0" dump-env; exit $__bai_status`
	started, err := b.sup.start(command{argv: []string{"/bin/sh", "-c", text, b.self, b.script}, env: env, dir: "/", dump: w})
	return started.ended, err
}

// scriptRun is what a script wrote to the pipe and how it ended.
type scriptRun struct {
	dump   string
	status syscall.WaitStatus
}

// read reads the pipe while the script runs, so that a large dump does not block it. A process
// the script left behind keeps the pipe open, so the end of the script ends the reading.
func (b imageBootstrap) read(ctx context.Context, r *os.File, ended <-chan syscall.WaitStatus) (scriptRun, error) {
	var out scriptRun
	var dump strings.Builder
	buf := make([]byte, 32*1024)
	open, running := true, true
	for running || open {
		n := 0
		if open {
			if err := r.SetReadDeadline(time.Now().Add(dumpPoll)); err != nil {
				return scriptRun{}, fmt.Errorf("read the environment: %w", err)
			}
			var err error
			n, err = r.Read(buf)
			dump.Write(buf[:n])
			if err == io.EOF {
				open = false
			} else if err != nil && !os.IsTimeout(err) {
				return scriptRun{}, fmt.Errorf("read the environment: %w", err)
			}
		}
		if running {
			select {
			case out.status = <-ended:
				running = false
				continue
			case <-b.sup.expired:
				return scriptRun{}, ErrStopped
			case <-ctx.Done():
				return scriptRun{}, ctx.Err()
			default:
			}
			if !open {
				time.Sleep(dumpPoll)
			}
		} else if n == 0 || strings.Contains(dump.String(), dumpEnd) {
			break
		}
	}
	out.dump = dump.String()
	return out, nil
}
