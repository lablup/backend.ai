package app

import (
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// scripts runs a shell script as the process of every app. The processes of the apps inherit
// hold, so that the end of its pipe tells that all of them ended.
type scripts struct {
	script string
	hold   *os.File
	made   chan struct{} // one value for each process made
}

func (s scripts) command(string, int, kernelentrypoint.StartAppRequest) (command, error) {
	s.made <- struct{}{}
	return command{argv: []string{"/bin/sh", "-c", s.script}, dir: "/", dump: s.hold}, nil
}

// appTest is the apps of one app `web` on a port that is closed, and whose times never pass.
type appTest struct {
	*apps
	commands scripts
	port     int
	read     *os.File
}

func newAppTest(t *testing.T, script string) appTest {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = write.Close()
		_ = read.Close()
	})
	port := freePort(t)
	commands := scripts{script: script, hold: write, made: make(chan struct{}, 10)}
	// The list as the runtime writes it from the apps of a session: a preopen port is http.
	var known []kernelentrypoint.App
	image := []session.App{session.ImageApp("web", "http", int32(port)), session.ImageApp("viewer", "preopen", 1)}
	for _, a := range session.Apps([]int32{8000}, image) {
		known = append(known, kernelentrypoint.App{Name: a.Name, Protocol: string(a.Protocol), Ports: []int{int(a.Port)}})
	}
	cfg := kernelentrypoint.Config{Apps: known, PreopenPorts: []uint16{8000}}
	m := newApps(cfg, running(t), commands)
	m.waits = appWaits{launch: never, grace: never, poll: time.Millisecond}
	t.Cleanup(func() {
		if err := m.stop("web"); err != nil {
			t.Error(err)
		}
	})
	return appTest{apps: m, commands: commands, port: port, read: read}
}

func never() <-chan time.Time { return nil }

func passed() <-chan time.Time {
	c := make(chan time.Time)
	close(c)
	return c
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

// open opens the port of the app, as the app would.
func (a appTest) open(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(a.port)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

// allEnded blocks until no process holds the pipe.
func (a appTest) allEnded(t *testing.T) {
	t.Helper()
	closeHold(t, a.commands.hold)
	if _, err := io.ReadAll(a.read); err != nil {
		t.Fatal(err)
	}
}

func closeHold(t *testing.T, hold *os.File) {
	t.Helper()
	defer func() {
		if err := hold.Close(); err != nil {
			t.Error(err)
		}
	}()
}

func (a appTest) startLater() <-chan error {
	result := make(chan error, 1)
	go func() { result <- a.start("web", kernelentrypoint.StartAppRequest{}) }()
	return result
}

func TestStartAndStopAnApp(t *testing.T) {
	a := newAppTest(t, "sleep 100 & wait")
	a.open(t)
	for range 2 {
		if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	want := []kernelentrypoint.RunningApp{{Name: "web", Ports: []int{a.port}}}
	if got := a.list(); len(a.commands.made) != 1 || !slices.EqualFunc(got, want, sameApp) {
		t.Errorf("processes = %d, list = %v", len(a.commands.made), got)
	}
	for range 2 {
		if err := a.stop("web"); err != nil {
			t.Fatal(err)
		}
	}
	if got := a.list(); len(got) != 0 {
		t.Errorf("list after the stop = %v", got)
	}
	a.allEnded(t)
}

func sameApp(x, y kernelentrypoint.RunningApp) bool {
	return x.Name == y.Name && slices.Equal(x.Ports, y.Ports)
}

func TestStartsOfAStartingAppShareOneProcess(t *testing.T) {
	a := newAppTest(t, "exec sleep 100")
	first := a.startLater()
	<-a.commands.made
	second := a.startLater()
	a.open(t)
	if err1, err2 := <-first, <-second; err1 != nil || err2 != nil || len(a.commands.made) != 0 {
		t.Errorf("errors = %v, %v, more processes = %d", err1, err2, len(a.commands.made))
	}
}

func TestStartOfADeadAppMakesANewProcess(t *testing.T) {
	a := newAppTest(t, "exec sleep 100")
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(-a.byName["web"].process.pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for len(a.list()) > 0 {
		runtime.Gosched()
	}
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil || len(a.commands.made) != 2 {
		t.Errorf("error = %v, processes = %d", err, len(a.commands.made))
	}
}

func TestAppsThatDoNotStart(t *testing.T) {
	for name, tc := range map[string]struct {
		script  string
		timeout bool
		want    error
	}{
		"the process ends first":     {"exit 1", false, ErrAppExited},
		"the port does not open":     {"sleep 100 & wait", true, ErrAppTimeout},
		"the process ignores a TERM": {"trap '' TERM; sleep 100 & wait", true, ErrAppTimeout},
	} {
		// A subtest ends its supervisor before the next one: two would take each other's children.
		t.Run(name, func(t *testing.T) {
			a := newAppTest(t, tc.script)
			if tc.timeout {
				a.waits.launch = passed
			}
			// The first grace passes at once, so that SIGKILL follows.
			calls := 0
			a.waits.grace = func() <-chan time.Time {
				calls++
				if calls == 1 {
					return passed()
				}
				return nil
			}
			if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != tc.want {
				t.Errorf("start = %v", err)
			}
			if len(a.byName) != 0 {
				t.Error("the app stays")
			}
			a.allEnded(t)
		})
	}
}

func TestStopOfAStartingApp(t *testing.T) {
	a := newAppTest(t, "sleep 100 & wait")
	result := a.startLater()
	<-a.commands.made
	if err := a.stop("web"); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != ErrAppStopped {
		t.Errorf("start = %v", err)
	}
	a.allEnded(t)
}

func TestKernelStopWhileAnAppStarts(t *testing.T) {
	a := newAppTest(t, "exec sleep 100")
	result := a.startLater()
	<-a.commands.made
	a.sup.stop(os.Interrupt)
	// The process ends by the signal, or the start sees the stop first.
	if err := <-result; err != ErrStopped && err != ErrAppExited {
		t.Errorf("start = %v", err)
	}
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err == nil {
		t.Error("an app started after the end signal")
	}
	a.allEnded(t)
}

func TestStopEndsAProcessThatLeftTheGroup(t *testing.T) {
	if _, err := os.Stat("/proc/self/environ"); err != nil {
		t.Skip("no /proc")
	}
	a := newAppTest(t, "setsid sleep 100 & wait")
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := a.stop("web"); err != nil {
		t.Fatal(err)
	}
	a.allEnded(t)
}

func TestAppsWithoutAProcess(t *testing.T) {
	a := newAppTest(t, "exit 1")
	if err := a.start("8000", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Errorf("a preopen port: %v", err)
	}
	if err := a.start("none", kernelentrypoint.StartAppRequest{}); err != ErrUnknownApp {
		t.Errorf("an unknown app: %v", err)
	}
	for _, name := range []string{"8000", "none"} {
		if err := a.stop(name); err != nil {
			t.Errorf("stop %s: %v", name, err)
		}
	}
	if len(a.commands.made) != 0 || len(a.byName) != 0 {
		t.Errorf("processes = %d, apps = %d", len(a.commands.made), len(a.byName))
	}
}

func TestAnAppTheUserServes(t *testing.T) {
	a := newAppTest(t, "exit 1")
	// The image declares viewer as preopen, which the list does not tell, and nothing starts it.
	a.apps.commands = builtinApps{}
	start := func() error { return a.start("viewer", kernelentrypoint.StartAppRequest{}) }
	a.known = []kernelentrypoint.App{{Name: "viewer", Protocol: "http", Ports: []int{a.port}}}
	if err := start(); err != ErrUnsupported {
		t.Errorf("a closed port: %v", err)
	}
	a.open(t)
	if err := start(); err != nil || len(a.list()) != 0 {
		t.Errorf("an open port: %v, list = %v", err, a.list())
	}
}

func TestEveryStopGetsTheResultOfTheRemoval(t *testing.T) {
	a := newAppTest(t, "")
	ready := fifo(t)
	a.apps.commands = scripts{script: "trap '' TERM; echo >" + ready + "; exec sleep 100", hold: a.commands.hold, made: a.commands.made}
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(ready); err != nil {
		t.Fatal(err)
	}
	// Both waits pass at once, so the removal gives up on the process.
	a.waits.grace = passed
	owner, mine := a.claimStop("web")
	waiter, second := a.claimStop("web")
	if !mine || second || owner != waiter {
		t.Fatalf("claims = %v, %v", mine, second)
	}
	if first, other := a.remove(owner), waiter.removal(); first != ErrAppRemains || other != ErrAppRemains {
		t.Errorf("results = %v, %v", first, other)
	}
	a.waits.grace = never
	a.allEnded(t)
}

func TestAppEnviron(t *testing.T) {
	t.Setenv("LD_LIBRARY_PATH", "/opt/backend.ai/lib:/usr/lib")
	env := appEnviron([]string{"SHELL=/bin/sh"}, "web")
	for _, want := range []string{"LD_LIBRARY_PATH=/usr/lib", "SHELL=/bin/sh", appMarker + "=web"} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s", want)
		}
	}
}

func TestBuiltinTtyd(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(root+"/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root+"/bin/bash", "", 0o755)
	b := builtinApps{dir: "/entrypoint", root: root, home: "/home/work"}
	c, err := b.command(ttydName, ttydPort, kernelentrypoint.StartAppRequest{})
	want := []string{"/entrypoint/ttyd", "-W", "-p", "7681", "-P", "20", "/bin/bash"}
	if err != nil || !slices.Equal(c.argv, want) || c.dir != "/home/work" {
		t.Errorf("argv = %v, dir = %s, error = %v", c.argv, c.dir, err)
	}
	if _, err := b.command("jupyter", 8080, kernelentrypoint.StartAppRequest{}); err != ErrUnsupported {
		t.Errorf("another app: %v", err)
	}
}
