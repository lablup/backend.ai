package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// ErrStopped refuses a child after an end signal.
var ErrStopped = errors.New("the kernel entrypoint is stopping")

// command is one child to start.
type command struct {
	path string // the executable; argv[0] when empty
	argv []string
	env  []string
	dir  string
	dump *os.File // file descriptor dumpFD of the child; nil without one
	// stdout and stderr replace the output of the container; nil for that output.
	stdout, stderr *os.File
}

// child is a started child: its pid, which is its process group too, and the channel its status
// comes on once.
type child struct {
	pid   int
	ended <-chan syscall.WaitStatus
}

// supervisor starts the children, is the one place that waits for them and passes end signals
// to them.
type supervisor struct {
	mu       sync.Mutex
	waiting  map[int]chan syscall.WaitStatus
	groups   []int // the process groups of the started children
	received syscall.Signal
	ends     chan os.Signal
	children chan os.Signal
	stopped  chan struct{} // closed by the first end signal
	drained  chan struct{} // closed once stopped with no child left
	expired  chan struct{} // closed the timeout after the first end signal
	// timeout is how long the children have to end. Set it before Run.
	timeout time.Duration
}

// newSupervisor takes the signals; the function returned gives them back.
func newSupervisor() (*supervisor, func()) {
	s := &supervisor{
		waiting:  map[int]chan syscall.WaitStatus{},
		ends:     make(chan os.Signal, 1),
		children: make(chan os.Signal, 1),
		stopped:  make(chan struct{}),
		drained:  make(chan struct{}),
		expired:  make(chan struct{}),
		timeout:  kernelentrypoint.DefaultStopTimeout,
	}
	signal.Notify(s.ends, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT)
	signal.Notify(s.children, syscall.SIGCHLD)
	return s, func() {
		signal.Stop(s.ends)
		signal.Stop(s.children)
	}
}

func (*supervisor) Name() string { return "supervisor" }

func (s *supervisor) Run(ctx context.Context) error {
	// A child may have ended before the signals were taken, such as before an exec.
	s.reap()
	for {
		select {
		case <-ctx.Done():
			return nil
		case sig := <-s.ends:
			s.stop(sig)
		case <-s.children:
			s.reap()
		}
	}
}

// signal returns the end signal received, 0 without one.
func (s *supervisor) signal() syscall.Signal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.received
}

// handover gives the end signals up before an exec and returns the one received, after which
// there is no exec: it then waits until no child is left or the timeout passed. Run has
// returned.
func (s *supervisor) handover() syscall.Signal {
	signal.Stop(s.ends)
	select {
	case sig := <-s.ends:
		s.stop(sig)
	default:
	}
	if s.signal() != 0 {
		s.await()
	}
	return s.signal()
}

// await reaps in place of Run until no child is left or the timeout passed.
func (s *supervisor) await() {
	// A child may have ended with its signal already taken by Run.
	s.reap()
	for {
		select {
		case <-s.drained:
			return
		case <-s.expired:
			return
		case <-s.children:
			s.reap()
		}
	}
}

// run starts a child and waits for it to end, after an end signal for no longer than the timeout.
func (s *supervisor) run(ctx context.Context, c command) (syscall.WaitStatus, error) {
	started, err := s.start(c)
	if err != nil {
		return 0, err
	}
	status, err := s.wait(ctx, started.ended)
	if err != nil {
		return 0, fmt.Errorf("wait for %s: %w", c.argv[0], err)
	}
	return status, nil
}

// wait waits for a started child, after an end signal for no longer than the timeout.
func (s *supervisor) wait(ctx context.Context, ended <-chan syscall.WaitStatus) (syscall.WaitStatus, error) {
	select {
	case status := <-ended:
		return status, nil
	case <-s.expired:
		return 0, ErrStopped
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (s *supervisor) start(c command) (child, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.received != 0 {
		return child{}, ErrStopped
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		return child{}, fmt.Errorf("open the null device: %w", err)
	}
	defer func() { _ = null.Close() }()
	files := []*os.File{null, cmp.Or(c.stdout, os.Stdout), cmp.Or(c.stderr, os.Stderr)}
	if c.dump != nil {
		files = append(files, make([]*os.File, dumpFD-len(files))...)
		files = append(files, c.dump)
	}
	path := c.path
	if path == "" {
		path = c.argv[0]
	}
	p, err := os.StartProcess(path, c.argv, &os.ProcAttr{
		Dir:   c.dir,
		Env:   c.env,
		Files: files,
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		// An *os.PathError, which names the path and the cause.
		return child{}, err
	}
	// reap waits for the pid, not the Process.
	defer func() { _ = p.Release() }()
	ended := make(chan syscall.WaitStatus, 1)
	s.waiting[p.Pid] = ended
	s.groups = append(s.groups, p.Pid)
	return child{pid: p.Pid, ended: ended}, nil
}

// stop passes the signal to every process: all of the container as pid 1, else the groups of
// the children.
func (s *supervisor) stop(sig os.Signal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	number, ok := sig.(syscall.Signal)
	if !ok {
		return
	}
	targets := s.groups
	if os.Getpid() == 1 {
		targets = []int{1}
	}
	for _, pid := range targets {
		// A group that already ended is no error.
		_ = syscall.Kill(-pid, number)
	}
	if s.received == 0 {
		s.received = number
		close(s.stopped)
		time.AfterFunc(s.timeout, func() { close(s.expired) })
	}
	s.collect()
}

// reap collects every ended child, the orphans of the container included.
func (s *supervisor) reap() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.collect()
}

func (s *supervisor) collect() {
	for {
		var status syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
		if err == syscall.EINTR {
			continue
		}
		if err == syscall.ECHILD {
			s.drain()
		}
		if err != nil || pid <= 0 {
			break
		}
		if ended, ok := s.waiting[pid]; ok {
			ended <- status
			delete(s.waiting, pid)
		}
	}
}

// drain closes drained once stopped. The caller holds the lock.
func (s *supervisor) drain() {
	if s.received == 0 {
		return
	}
	select {
	case <-s.drained:
	default:
		close(s.drained)
	}
}
