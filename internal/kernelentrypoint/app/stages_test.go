package app

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/routine"
)

// TestMain lets the test binary be the entrypoint a bootstrap script starts.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == stageDumpEnv {
		os.Exit(Main(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// fifo makes a named pipe: opening one end blocks until a script opens the other.
func fifo(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// running starts a supervisor that lasts for the test.
func running(t *testing.T) *supervisor {
	t.Helper()
	sup, release := newSupervisor()
	g, _ := routine.NewGroup(context.Background())
	g.Go(sup)
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
		release()
	})
	return sup
}

func TestImageBootstrap(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "bootstrap.sh")
	writeFile(t, script, "export ADDED=\"$IMAGE_ENV/$BASH_ENV/$LOCAL_USER_ID/$LOCAL_GROUP_ID\"\nexport PATH=/x\nexit 3\n", 0o755)
	cfg := kernelentrypoint.Config{UID: 1234, MainGID: 3456, UserEnvironNames: []string{"BASH_ENV"}}
	env := rootEnviron([]string{"IMAGE_ENV=yes", "BASH_ENV=/user"}, cfg)
	b := imageBootstrap{self: self, script: script, sup: running(t)}
	added, err := b.run(t.Context(), env)
	if err == nil {
		t.Error("a failed script gives no error")
	}
	if want := []string{"ADDED=yes//1234/3456"}; !slices.Equal(added, want) {
		t.Errorf("added = %q, want %q", added, want)
	}
	if err := os.Chmod(script, 0o644); err != nil {
		t.Fatal(err)
	}
	if added, err := b.run(t.Context(), env); err != nil || added != nil {
		t.Errorf("a script that is not executable ran: %q, %v", added, err)
	}
}

func TestStopSignalsTheRunningChild(t *testing.T) {
	sup := running(t)
	started := fifo(t)
	// A loop of builtins: a child forked while the signal arrives could miss it.
	script := `trap 'exit 7' TERM; : > "$0"; while :; do :; done`
	ended, err := sup.start(command{argv: []string{"/bin/sh", "-c", script, started}})
	if err != nil {
		t.Fatal(err)
	}
	// The script has set its trap once it opens the pipe.
	if _, err := os.ReadFile(started); err != nil {
		t.Fatal(err)
	}
	sup.stop(syscall.SIGTERM)
	if status := <-ended; status.ExitStatus() != 7 {
		t.Errorf("status = %v, want the exit of the trap", status)
	}
	<-sup.drained
	if _, err := sup.start(command{argv: []string{"/bin/sh", "-c", "true"}}); err == nil {
		t.Error("a child starts after the end signal")
	}
}

// freeAddr is a loopback address nothing listens on.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func dial(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return nil
}

func TestReadinessPortOpensAfterTheScript(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the resident stage does not run as root")
	}
	dir, release, addr := t.TempDir(), fifo(t), freeAddr(t)
	writeFile(t, filepath.Join(dir, "bootstrap.sh"), "read line < "+release+"\nexit 3\n", 0o644)
	ready := make(chan net.Addr, 1)
	supervisors := make(chan *supervisor, 1)
	code := make(chan int, 1)
	go func() {
		code <- supervise(context.Background(), func(ctx context.Context, g *routine.Group, sup *supervisor) int {
			supervisors <- sup
			r := resident{cfg: kernelentrypoint.Config{BootstrapDir: dir}, sup: sup, home: dir, addr: addr, ready: ready}
			return r.run(ctx, g)
		})
	}()
	sup := <-supervisors
	// Opening the pipe returns once the script reads it.
	w, err := os.OpenFile(release, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if dial(addr) == nil {
		t.Error("the port is open before the script ends")
	}
	if _, err := w.WriteString("go\n"); err != nil {
		t.Fatal(err)
	}
	<-ready
	for range 3 {
		if err := dial(addr); err != nil {
			t.Errorf("after the failed script: %v", err)
		}
	}
	sup.stop(syscall.SIGTERM)
	if got := <-code; got != kernelentrypoint.ExitSignalBase+int(syscall.SIGTERM) {
		t.Errorf("exit code = %d", got)
	}
}

func TestPrivilegesThatCannotDrop(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can change its ids")
	}
	cfg := kernelentrypoint.Config{UID: uint32(os.Getuid()) + 1, MainGID: uint32(os.Getgid()) + 1}
	if err := dropPrivileges(cfg); err == nil {
		t.Error("no error without the right to change the ids")
	}
	if code := setup(t.Context(), cfg, nil, nil); code != kernelentrypoint.ExitFailure {
		t.Errorf("setup of a non-root process = %d", code)
	}
}
