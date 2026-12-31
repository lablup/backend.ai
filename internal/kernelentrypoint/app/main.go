package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/routine"
)

// The stages the entrypoint starts itself with.
const (
	stageResident = "resident"
	stageDumpEnv  = "dump-env"
	// stageApp is the command that asks the running entrypoint about its apps.
	stageApp = "app"
)

const (
	homeDir     = "/home/work"
	imageScript = "/opt/container/bootstrap.sh"
)

// Main runs the kernel entrypoint and returns the exit code.
func Main(args []string) int {
	stage := ""
	if len(args) > 0 && args[0] != "--" {
		stage, args = args[0], args[1:]
	}
	if stage == stageDumpEnv {
		return dumpEnv(os.NewFile(dumpFD, "environment"))
	}
	if stage == stageApp {
		return appCommand{socket: kernelentrypoint.SocketPath, in: os.Stdin, out: os.Stdout}.run(context.Background(), args)
	}
	// The signals are taken first, so that one that arrives around the exec is not lost.
	sup, release := newSupervisor()
	defer release()
	if (stage != "" && stage != stageResident) || (len(args) > 0 && args[0] != "--") {
		slog.Error("usage: kernel-entrypoint [-- <command of the image>...]")
		return kernelentrypoint.ExitUsage
	}
	cfg, err := kernelentrypoint.Parse(os.LookupEnv)
	if err != nil {
		slog.Error("invalid environment", "error", err)
		return kernelentrypoint.ExitUsage
	}
	sup.timeout = cfg.StopTimeout
	return supervise(context.Background(), sup, func(ctx context.Context, g *routine.Group) int {
		if stage == stageResident {
			r := resident{
				cfg: cfg, sup: sup, home: homeDir,
				addr:   fmt.Sprintf(":%d", cfg.ReadinessPort),
				socket: kernelentrypoint.SocketPath,
			}
			if len(args) > 0 {
				r.image = args[1:] // after `--`
			}
			return r.run(ctx, g)
		}
		return rootStage{cfg: cfg, sup: sup, args: args}.run(ctx, g)
	})
}

// supervise runs one stage next to the supervisor of its children.
func supervise(ctx context.Context, sup *supervisor, stage func(context.Context, *routine.Group) int) int {
	g, ctx := routine.NewGroup(ctx)
	g.Go(sup)
	code := stage(ctx, g)
	// A stopped process leaves once its children ended, or the timeout passed.
	if sig := sup.signal(); sig != 0 {
		select {
		case <-sup.drained:
		case <-sup.expired:
		}
		code = kernelentrypoint.ExitSignalBase + int(sig)
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.Error("kernel entrypoint failed", "error", err)
		return kernelentrypoint.ExitFailure
	}
	return code
}

// rootStage is the stage that runs as root.
type rootStage struct {
	cfg  kernelentrypoint.Config
	sup  *supervisor
	args []string
}

// run returns only when it fails or is stopped.
func (s rootStage) run(ctx context.Context, g *routine.Group) int {
	if os.Getuid() != 0 {
		slog.Error("the kernel entrypoint has to start as root")
		return kernelentrypoint.ExitFailure
	}
	// From here the process reads nothing the user set: the environment of the container is a
	// value handed to the resident stage.
	container := os.Environ()
	if err := replaceEnviron(rootEnviron(container, s.cfg)); err != nil {
		slog.Error("set the environment of root", "error", err)
		return kernelentrypoint.ExitFailure
	}
	self, err := os.Executable()
	if err != nil {
		slog.Error("find the entrypoint", "error", err)
		return kernelentrypoint.ExitFailure
	}
	// Before anything is written under a mount or a script runs.
	if err := (mountCheck{cfg: s.cfg, message: kernelentrypoint.TerminationLog}).run(); err != nil {
		slog.Error("check the mounted directories", "error", err)
		return kernelentrypoint.ExitFailure
	}
	if err := prepareAccount("/", s.cfg); err != nil {
		slog.Error("prepare the user", "error", err)
		return kernelentrypoint.ExitFailure
	}
	bootstrap := imageBootstrap{self: self, script: imageScript, sup: s.sup}
	added, err := bootstrap.run(ctx, os.Environ())
	if err != nil {
		slog.Error("the bootstrap script of the image failed", "error", err)
	}
	if s.sup.signal() != 0 {
		return kernelentrypoint.ExitFailure
	}
	if err := ownStdio(int(s.cfg.UID), os.Stdin, os.Stdout, os.Stderr); err != nil {
		slog.Error("give the standard streams to the user", "error", err)
		return kernelentrypoint.ExitFailure
	}
	if err := dropPrivileges(s.cfg); err != nil {
		slog.Error("drop to the user", "error", err)
		return kernelentrypoint.ExitFailure
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.Error("stop the supervisor", "error", err)
		return kernelentrypoint.ExitFailure
	}
	if s.sup.handover() != 0 {
		return kernelentrypoint.ExitFailure
	}
	argv := slices.Concat([]string{self, stageResident}, s.args)
	err = syscall.Exec(self, argv, residentEnviron(container, added, s.cfg))
	slog.Error("execute the resident stage", "error", err)
	return kernelentrypoint.ExitFailure
}

// dropPrivileges makes the process the user. Leaving uid 0 clears its capabilities.
func dropPrivileges(cfg kernelentrypoint.Config) error {
	groups := []int{}
	for _, g := range cfg.SupplementaryGID {
		groups = append(groups, int(g))
	}
	if err := syscall.Setgroups(groups); err != nil {
		return fmt.Errorf("set the supplementary groups: %w", err)
	}
	if err := syscall.Setgid(int(cfg.MainGID)); err != nil {
		return fmt.Errorf("set the gid: %w", err)
	}
	if err := syscall.Setuid(int(cfg.UID)); err != nil {
		return fmt.Errorf("set the uid: %w", err)
	}
	if os.Getuid() != int(cfg.UID) || os.Geteuid() != int(cfg.UID) || os.Getegid() != int(cfg.MainGID) {
		return fmt.Errorf("the ids did not change")
	}
	syscall.Umask(0o002)
	return nil
}

// resident is the stage that runs as the user until the container ends.
type resident struct {
	cfg  kernelentrypoint.Config
	sup  *supervisor
	home string
	addr string
	// socket is the path of the app socket; empty for none, as in tests.
	socket string
	// image is the command of the image, empty for none.
	image []string
	// ready receives the address of the readiness port; nil in production.
	ready chan<- net.Addr
	// stays is told that the resident goes on to wait for an end signal; nil in production.
	stays chan<- struct{}
}

func (r resident) run(ctx context.Context, g *routine.Group) int {
	if os.Getuid() == 0 {
		slog.Error("the resident stage does not run as root")
		return kernelentrypoint.ExitFailure
	}
	script := r.cfg.BootstrapDir + "/bootstrap.sh"
	if _, err := os.Stat(script); err == nil {
		status, err := r.sup.run(ctx, command{argv: []string{"/bin/sh", script}, env: os.Environ(), dir: r.home})
		if err != nil || status.ExitStatus() != 0 {
			slog.Error("the bootstrap script of the user failed", "status", status.ExitStatus(), "error", err)
		}
	}
	if r.sup.signal() != 0 {
		return kernelentrypoint.ExitFailure
	}
	cmd := userCommand{startup: r.cfg.StartupCommand, image: r.image, home: r.home}
	ends := endsWithCommand(r.cfg.SessionType)
	if ends && cmd.none() {
		slog.Error("no command to run: there is no startup command and no command of the image",
			"session_type", r.cfg.SessionType)
		return kernelentrypoint.ExitFailure
	}
	if r.socket != "" {
		server, err := r.appServer()
		if err != nil {
			slog.Error("open the app socket", "error", err)
			return kernelentrypoint.ExitFailure
		}
		g.Go(server)
		g.Go(server.outputs)
	}
	ln, err := listenTCP(r.addr)
	if err != nil {
		slog.Error("open the readiness port", "error", err)
		return kernelentrypoint.ExitFailure
	}
	g.Go(readiness{ln: ln, retry: acceptRetry})
	slog.Info("the kernel is ready", "addr", ln.Addr().String())
	if r.ready != nil {
		r.ready <- ln.Addr()
	}
	if !cmd.none() {
		if code := r.runCommand(ctx, cmd); ends {
			return code
		}
	}
	if r.stays != nil {
		r.stays <- struct{}{}
	}
	select {
	case <-r.sup.stopped:
		return kernelentrypoint.ExitOK
	case <-ctx.Done():
		// A routine failed and the supervisor ended with it.
		return kernelentrypoint.ExitFailure
	}
}

func listenTCP(addr string) (*net.TCPListener, error) {
	at, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", addr, err)
	}
	return net.ListenTCP("tcp", at)
}

// acceptRetry is the wait after an Accept that failed.
const acceptRetry = 100 * time.Millisecond

// deadlineListener is a listener whose waiting Accept a deadline ends, as *net.TCPListener.
type deadlineListener interface {
	Accept() (net.Conn, error)
	Close() error
	SetDeadline(t time.Time) error
}

// readiness accepts and closes the connections of the probe, so that they do not fill the
// backlog. retry is the wait after an Accept that failed.
type readiness struct {
	ln    deadlineListener
	retry time.Duration
}

func (readiness) Name() string { return "readiness" }

func (r readiness) Run(ctx context.Context) error {
	defer func() { _ = r.ln.Close() }()
	// A deadline in the past ends the Accept that is waiting.
	stop := context.AfterFunc(ctx, func() { _ = r.ln.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	for {
		if err := r.accept(); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			// Such as too many open files: it must not end the supervisor.
			slog.Warn("accept on the readiness port", "error", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(r.retry):
			}
		}
	}
}

func (r readiness) accept() error {
	conn, err := r.ln.Accept()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return nil
}

// mergeEnviron joins environments; of one name the last entry wins.
func mergeEnviron(lists ...[]string) []string {
	var out []string
	at := map[string]int{}
	for _, entry := range slices.Concat(lists...) {
		name, _, _ := strings.Cut(entry, "=")
		if i, ok := at[name]; ok {
			out[i] = entry
			continue
		}
		at[name] = len(out)
		out = append(out, entry)
	}
	return out
}
