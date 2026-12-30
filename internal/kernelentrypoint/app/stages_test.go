package app

import (
	"context"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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
	// The entrypoint reads no directory the user names.
	t.Setenv("TMPDIR", "/nonexistent")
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
	ready := fifo(t)
	// A loop of builtins: a child forked while the signal arrives could miss it.
	script := `trap 'exit 7' TERM; : > "$0"; while :; do :; done`
	started, err := sup.start(command{argv: []string{"/bin/sh", "-c", script, ready}})
	if err != nil {
		t.Fatal(err)
	}
	// The script has set its trap once it opens the pipe.
	if _, err := os.ReadFile(ready); err != nil {
		t.Fatal(err)
	}
	sup.stop(syscall.SIGTERM)
	if status := <-started.ended; status.ExitStatus() != 7 {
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
	sup, release2 := newSupervisor()
	defer release2()
	code := make(chan int, 1)
	go func() {
		code <- supervise(context.Background(), sup, func(ctx context.Context, g *routine.Group) int {
			r := resident{cfg: kernelentrypoint.Config{BootstrapDir: dir}, sup: sup, home: dir, addr: addr, ready: ready}
			return r.run(ctx, g)
		})
	}()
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
	if code := (rootStage{cfg: cfg}).run(t.Context(), nil); code != kernelentrypoint.ExitFailure {
		t.Errorf("the root stage of a non-root process = %d", code)
	}
}

// bootstrapOf runs a script of an image with the environment.
func bootstrapOf(t *testing.T, sup *supervisor, script string, env []string) ([]string, error) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bootstrap.sh")
	writeFile(t, path, script, 0o755)
	return imageBootstrap{self: self, script: path, sup: sup}.run(t.Context(), env)
}

func TestImageBootstrapEnvironment(t *testing.T) {
	// Linux takes 128 KiB for one variable, a pipe holds 64 KiB.
	big := strings.Repeat("x", 60<<10)
	// One supervisor: two would reap the children of each other.
	sup := running(t)
	for name, tc := range map[string]struct {
		script string
		want   []string
	}{
		"its own exit trap":      {"trap 'true' EXIT\nexport ADDED=1\n", []string{"ADDED=1"}},
		"its own descriptor 3":   {"exec 3>&1\nexport ADDED=3\n", []string{"ADDED=3"}},
		"a process left behind":  {"export ADDED=2\nsleep 5 >/dev/null 2>&1 &\n", []string{"ADDED=2"}},
		"more than a pipe holds": {"export A=$BIG B=$BIG\ntrap 'true' EXIT\n", []string{"A=" + big, "B=" + big}},
	} {
		added, err := bootstrapOf(t, sup, tc.script, []string{"BIG=" + big})
		slices.Sort(added)
		if err != nil || !slices.Equal(added, tc.want) {
			t.Errorf("%s: %d entries, %v", name, len(added), err)
		}
	}
}

func TestImageBootstrapWithoutAnEnvironment(t *testing.T) {
	added, err := bootstrapOf(t, running(t), "export ADDED=1\nexec true\n", nil)
	if err == nil || added != nil {
		t.Errorf("a script that replaced the shell: %q, %v", added, err)
	}
}

func TestEnvironmentsOfTheStages(t *testing.T) {
	cfg := kernelentrypoint.Config{UID: 1234, MainGID: 3456, UserEnvironNames: []string{"MINE", "HOME"}}
	root := rootEnviron([]string{"HOME=/user", "MINE=user", "IMAGE=1"}, cfg)
	if !slices.Contains(root, "HOME=/home/work") || slices.Contains(root, "MINE=user") {
		t.Errorf("root = %q", root)
	}
	got := residentEnviron([]string{"MINE=user", "IMAGE=1"}, []string{"MINE=image", "IMAGE=2"}, cfg)
	if !slices.Contains(got, "MINE=user") || !slices.Contains(got, "IMAGE=2") {
		t.Errorf("resident = %q", got)
	}
}

func TestRunGivesUpOnAChildThatIgnoresTheSignal(t *testing.T) {
	sup, release := newSupervisor()
	defer release()
	sup.timeout = time.Nanosecond
	g, _ := routine.NewGroup(context.Background())
	g.Go(sup)
	started := fifo(t)
	// The child ends by itself once nothing holds the test binary.
	script := `trap '' TERM; : > "$0"; i=0; while [ $i -lt 2000000 ]; do i=$((i+1)); done`
	ran := make(chan error, 1)
	go func() {
		_, err := sup.run(t.Context(), command{argv: []string{"/bin/sh", "-c", script, started}})
		ran <- err
	}()
	if _, err := os.ReadFile(started); err != nil {
		t.Fatal(err)
	}
	sup.stop(syscall.SIGTERM)
	if err := <-ran; err == nil {
		t.Error("run waited for the child")
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		t.Error(err)
	}
	// The child is left in its group.
	sup.stop(syscall.SIGKILL)
}

func TestHandoverTakesASignalNobodyRead(t *testing.T) {
	sup, release := newSupervisor()
	defer release()
	seen := make(chan os.Signal, 1)
	signal.Notify(seen, syscall.SIGHUP)
	defer signal.Stop(seen)
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	<-seen
	if got := sup.handover(); got != syscall.SIGHUP {
		t.Errorf("handover = %v", got)
	}
}

// The script leaves a child when the signal arrives between the supervisor and the exec:
// handover reaps it and does not wait for the timeout.
func TestHandoverReapsTheChildrenLeft(t *testing.T) {
	sup, release := newSupervisor()
	defer release()
	sup.timeout = time.Minute
	// The child waits for a writer that never comes, until the signal ends it.
	started, err := sup.start(command{argv: []string{"/bin/cat", fifo(t)}})
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan os.Signal, 1)
	signal.Notify(seen, syscall.SIGTERM)
	defer signal.Stop(seen)
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	<-seen
	if got := sup.handover(); got != syscall.SIGTERM {
		t.Errorf("handover = %v", got)
	}
	select {
	case <-sup.drained:
	default:
		t.Error("handover left a child")
	}
	if status := <-started.ended; status.Signal() != syscall.SIGTERM {
		t.Errorf("status = %v", status)
	}
}

// flakyListener fails its first Accept.
type flakyListener struct {
	*net.TCPListener
	failed chan struct{}
}

func (f flakyListener) Accept() (net.Conn, error) {
	select {
	case f.failed <- struct{}{}:
		return nil, syscall.EMFILE
	default:
		return f.TCPListener.Accept()
	}
}

func TestReadinessGoesOnAfterAFailedAccept(t *testing.T) {
	ln, err := listenTCP("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	failed := make(chan struct{}, 1)
	g, ctx := routine.NewGroup(t.Context())
	g.Go(readiness{ln: flakyListener{TCPListener: ln, failed: failed}})
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// The end of the connection shows that it was accepted after the failure.
	if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("read = %v", err)
	}
	if ctx.Err() != nil {
		t.Error("the failure ended the group")
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		t.Error(err)
	}
}
