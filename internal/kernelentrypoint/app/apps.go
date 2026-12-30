package app

import (
	"errors"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
)

// The refusals and failures of the app requests. They hold no value of a request.
var (
	ErrUnknownApp  = errors.New("the kernel has no app of this name")
	ErrAppStopped  = errors.New("the app was stopped while it started")
	ErrAppExited   = errors.New("the process of the app ended before its port opened")
	ErrAppTimeout  = errors.New("the port of the app did not open in time")
	ErrAppRemains  = errors.New("processes of the app did not end")
	ErrUnsupported = errors.New("the app cannot be started")
	// ErrServedByUser tells that the port of an app without a process of ours is open already. It
	// is no failure of a start.
	ErrServedByUser = errors.New("the port of the app is open already")
)

const (
	// appMarker is set for the process of an app and inherited by the processes it starts.
	appMarker = "BACKENDAI_APP_PROCESS"
)

// appSpec is one start of an app.
type appSpec struct {
	name  string
	ports []int // never empty
	req   kernelentrypoint.StartAppRequest
}

// appCommands makes the process of an app, after the prepare actions it runs through run.
type appCommands interface {
	command(spec appSpec, run servicedef.Runner) (command, error)
}

// appWaits are the times of the app requests.
type appWaits struct {
	launch func() <-chan time.Time // ends the wait for the port
	grace  func() <-chan time.Time // ends the wait after SIGTERM, then after SIGKILL
	poll   time.Duration
}

func defaultWaits() appWaits {
	return appWaits{
		launch: func() <-chan time.Time { return time.After(30 * time.Second) },
		grace:  func() <-chan time.Time { return time.After(10 * time.Second) },
		poll:   100 * time.Millisecond,
	}
}

// app is an app from its start until its processes ended.
type app struct {
	name    string
	ports   []int
	abort   chan struct{} // closed by the one that stops the app
	settled chan struct{} // closed once err tells how the start went
	gone    chan struct{} // set by the one that stops the app, closed once it is removed
	removed error         // how the removal went, set before gone is closed
	err     error
	process child // the zero value until started
	exited  bool
}

// apps are the apps of the kernel.
type apps struct {
	mu       sync.Mutex
	byName   map[string]*app
	known    []kernelentrypoint.App
	preopen  []uint16
	sup      *supervisor
	commands appCommands
	home     string  // where the prepare actions run
	outputs  outputs // reads the outputs of the commands of the prepare actions
	waits    appWaits
}

func newApps(cfg kernelentrypoint.Config, sup *supervisor, commands appCommands) *apps {
	return &apps{
		byName: map[string]*app{}, known: cfg.Apps, preopen: cfg.PreopenPorts,
		sup: sup, commands: commands, waits: defaultWaits(), outputs: outputs{captures: make(chan capture)},
	}
}

// The port of ttyd in a kernel whose list of apps is empty: the list of a main kernel always
// holds it, and only the other kernels of a session have no list.
const ttydPort = 7681

// lookup returns the ports of an app.
func (m *apps) lookup(name string) []int {
	var ports []int
	for _, a := range m.known {
		if a.Name == name {
			ports = append(ports, a.Ports...)
		}
	}
	if len(ports) == 0 && name == ttydName {
		ports = []int{ttydPort}
	}
	return ports
}

// isPreopen reports whether name is the app of a preopen port, which is named by its number. The
// protocol of the list does not tell: it says http.
func (m *apps) isPreopen(name string) bool {
	return slices.ContainsFunc(m.preopen, func(p uint16) bool { return strconv.Itoa(int(p)) == name })
}

// step is what a start does with the app it finds.
type step int

const (
	stepLaunch step = iota // a new app, the caller starts it
	stepJoin               // another request is starting it
	stepRunning
	stepSweep // its process ended: the caller removes what is left
	stepWait  // another request is stopping it
)

// start starts the app unless it is running. A request for one that is starting gets the result
// of that start.
func (m *apps) start(name string, req kernelentrypoint.StartAppRequest) error {
	if m.isPreopen(name) {
		return nil // the user runs the server of a preopen port
	}
	ports := m.lookup(name)
	if len(ports) == 0 {
		return ErrUnknownApp
	}
	for {
		a, next := m.claim(name, ports)
		switch next {
		case stepRunning:
			return nil
		case stepJoin:
			<-a.settled
			return startResult(a.err)
		case stepWait:
			<-a.gone
		case stepSweep:
			if err := m.remove(a); err != nil {
				return err
			}
		case stepLaunch:
			err := m.launch(a, req)
			m.settle(a, err)
			return startResult(err)
		}
	}
}

// startResult is what the requester of a start gets.
func startResult(err error) error {
	if err == ErrServedByUser {
		return nil
	}
	return err
}

func (m *apps) claim(name string, ports []int) (*app, step) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.byName[name]
	switch {
	case !ok:
		a = &app{name: name, ports: ports, abort: make(chan struct{}), settled: make(chan struct{})}
		m.byName[name] = a
		return a, stepLaunch
	case a.gone != nil:
		return a, stepWait
	case !closed(a.settled):
		return a, stepJoin
	case a.running():
		return a, stepRunning
	}
	a.gone = make(chan struct{})
	return a, stepSweep
}

// running reports whether the process of a started app has not ended. The caller holds the lock.
func (a *app) running() bool {
	select {
	case <-a.process.ended:
		a.exited = true
	default:
	}
	return !a.exited
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func (m *apps) settle(a *app, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.err = err
	close(a.settled)
	if err != nil && a.gone == nil {
		delete(m.byName, a.name)
	}
}

// launch prepares the app, starts its process and waits for its port, all within the one wait
// for the port. It leaves no process of an app that failed, unless the app is being stopped,
// which ends them.
func (m *apps) launch(a *app, req kernelentrypoint.StartAppRequest) error {
	err := m.run(a, req)
	if err == nil || err == ErrServedByUser || err == ErrAppStopped {
		return err
	}
	slog.Warn("the app did not start", "app", a.name, "reason", err)
	if remains := m.terminate(a); remains != nil {
		return remains
	}
	return err
}

func (m *apps) run(a *app, req kernelentrypoint.StartAppRequest) error {
	prepare := &actionRunner{apps: m, app: a, deadline: m.waits.launch()}
	c, err := m.commands.command(appSpec{name: a.name, ports: a.ports, req: req}, prepare)
	// The error of an action that was given up wraps the reason, which is the result.
	if prepare.cause != nil {
		return prepare.cause
	}
	// Such as a preopen app of the image, which comes as an http app: the user runs its server.
	if err == ErrUnsupported && portOpen(a.ports[0]) {
		return ErrServedByUser
	}
	if err != nil {
		return err
	}
	c.env = appEnviron(c.env, a.name)
	started, err := m.sup.start(c)
	if err == ErrStopped {
		return err
	}
	if err != nil {
		// The error of a path names the command, which may hold a value of the request.
		slog.Error("start the app", "app", a.name, "error", errorCause(err))
		return ErrUnsupported
	}
	m.attach(a, started)
	return m.waitPort(a, prepare.deadline)
}

func errorCause(err error) error {
	if p, ok := err.(*os.PathError); ok {
		return p.Err
	}
	return err
}

func (m *apps) attach(a *app, started child) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.process = started
}

// appEnviron is the environment of an app: the one of the kernel, then the one of the app, and
// the marker. The libraries of the kernel runner of main are taken out, as main does.
func appEnviron(added []string, name string) []string {
	env := mergeEnviron(os.Environ(), added, []string{appMarker + "=" + name})
	for i, entry := range env {
		if strings.HasPrefix(entry, "LD_LIBRARY_PATH=") {
			env[i] = strings.ReplaceAll(entry, "/opt/backend.ai/lib:", "")
		}
	}
	return env
}

func (m *apps) waitPort(a *app, deadline <-chan time.Time) error {
	tick := time.NewTicker(m.waits.poll)
	defer tick.Stop()
	for {
		if !m.alive(a) {
			return ErrAppExited
		}
		if portOpen(a.ports[0]) {
			slog.Info("the app started", "app", a.name, "pid", a.process.pid, "port", a.ports[0])
			return nil
		}
		select {
		case <-a.abort:
			return ErrAppStopped
		case <-m.sup.stopped:
			return ErrStopped
		case <-deadline:
			return ErrAppTimeout
		case <-tick.C:
		}
	}
}

func (m *apps) alive(a *app) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return a.running()
}

func portOpen(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	return true
}

// stop ends the processes of the app. An app that is not running is stopped too: a process its
// earlier run left ends.
func (m *apps) stop(name string) error {
	if m.isPreopen(name) {
		return nil
	}
	a, mine := m.claimStop(name)
	if !mine {
		return a.removal()
	}
	return m.remove(a)
}

// claimStop returns the app and whether the caller is the one that removes it.
func (m *apps) claimStop(name string) (*app, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.byName[name]
	if !ok {
		a = &app{name: name, abort: make(chan struct{}), settled: make(chan struct{})}
		close(a.settled)
		m.byName[name] = a
	}
	if a.gone != nil {
		return a, false
	}
	a.gone = make(chan struct{})
	return a, true
}

// removal waits for the one that removes the app and returns its result.
func (a *app) removal() error {
	<-a.gone
	return a.removed
}

// remove ends the processes of an app the caller claimed and forgets it.
func (m *apps) remove(a *app) error {
	defer m.forget(a)
	close(a.abort)
	<-a.settled
	a.removed = m.terminate(a)
	return a.removed
}

func (m *apps) forget(a *app) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byName, a.name)
	close(a.gone)
}

// terminate ends the process group of the app and the processes with its marker.
func (m *apps) terminate(a *app) error {
	// The group of a process that was waited for may be of another by now.
	t := appProcesses{name: a.name}
	if a.process.pid != 0 && m.alive(a) {
		t.group = a.process.pid
	}
	return m.end(t)
}

// end ends the processes by SIGTERM, then by SIGKILL.
func (m *apps) end(t appProcesses) error {
	t.signal(syscall.SIGTERM)
	if m.ended(t, m.waits.grace(), 0) {
		return nil
	}
	if m.ended(t, m.waits.grace(), syscall.SIGKILL) {
		return nil
	}
	slog.Error("processes of the app did not end", "app", t.name)
	return ErrAppRemains
}

// ended waits until none of the processes is left, sending again to the ones there are.
func (m *apps) ended(t appProcesses, deadline <-chan time.Time, again syscall.Signal) bool {
	tick := time.NewTicker(m.waits.poll / 5)
	defer tick.Stop()
	for t.left() {
		if again != 0 {
			t.signal(again)
		}
		select {
		case <-deadline:
			return false
		case <-tick.C:
		}
	}
	return true
}

// list returns the apps with a running process, by name.
func (m *apps) list() []kernelentrypoint.RunningApp {
	var out []kernelentrypoint.RunningApp
	for _, name := range m.runningNames() {
		out = append(out, kernelentrypoint.RunningApp{Name: name, Ports: m.lookup(name)})
	}
	return out
}

func (m *apps) runningNames() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.DeleteFunc(slices.Sorted(maps.Keys(m.byName)), func(name string) bool {
		a := m.byName[name]
		return a.gone != nil || !closed(a.settled) || !a.running()
	})
}
