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
		return dumpEnv(os.Stdout)
	}
	if (stage != "" && stage != stageResident) || (len(args) > 0 && args[0] != "--") {
		slog.Error("usage: kernel-entrypoint [-- <command of the image>...]")
		return kernelentrypoint.ExitUsage
	}
	cfg, err := kernelentrypoint.Parse(os.LookupEnv)
	if err != nil {
		slog.Error("invalid environment", "error", err)
		return kernelentrypoint.ExitUsage
	}
	return supervise(context.Background(), func(ctx context.Context, g *routine.Group, sup *supervisor) int {
		if stage == stageResident {
			r := resident{cfg: cfg, sup: sup, home: homeDir, addr: fmt.Sprintf(":%d", cfg.ReadinessPort)}
			return r.run(ctx, g)
		}
		return setup(ctx, cfg, sup, args)
	})
}

// supervise runs one stage next to the supervisor of its children.
func supervise(ctx context.Context, stage func(context.Context, *routine.Group, *supervisor) int) int {
	sup, release := newSupervisor()
	defer release()
	g, ctx := routine.NewGroup(ctx)
	g.Go(sup)
	code := stage(ctx, g, sup)
	// A stopped process leaves once its children ended.
	if sig := sup.signal(); sig != 0 {
		<-sup.drained
		code = kernelentrypoint.ExitSignalBase + int(sig)
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.Error("kernel entrypoint failed", "error", err)
		return kernelentrypoint.ExitFailure
	}
	return code
}

// setup is the root stage. It returns only when it fails or is stopped.
func setup(ctx context.Context, cfg kernelentrypoint.Config, sup *supervisor, args []string) int {
	if os.Getuid() != 0 {
		slog.Error("the kernel entrypoint has to start as root")
		return kernelentrypoint.ExitFailure
	}
	self, err := os.Executable()
	if err != nil {
		slog.Error("find the entrypoint", "error", err)
		return kernelentrypoint.ExitFailure
	}
	if err := prepareAccount("/", cfg); err != nil {
		slog.Error("prepare the user", "error", err)
		return kernelentrypoint.ExitFailure
	}
	bootstrap := imageBootstrap{self: self, script: imageScript, sup: sup}
	added, err := bootstrap.run(ctx, rootEnviron(os.Environ(), cfg))
	if err != nil {
		slog.Error("the bootstrap script of the image failed", "error", err)
	}
	if sup.signal() != 0 {
		return kernelentrypoint.ExitFailure
	}
	if err := dropPrivileges(cfg); err != nil {
		slog.Error("drop to the user", "error", err)
		return kernelentrypoint.ExitFailure
	}
	// Later entries win in mergeEnviron.
	env := mergeEnviron(os.Environ(), added, []string{"HOME=" + homeDir, "USER=" + userName, "LOGNAME=" + userName})
	err = syscall.Exec(self, slices.Concat([]string{self, stageResident}, args), env)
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
	// ready receives the address of the readiness port; nil in production.
	ready chan<- net.Addr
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
	ln, err := listenTCP(r.addr)
	if err != nil {
		slog.Error("open the readiness port", "error", err)
		return kernelentrypoint.ExitFailure
	}
	g.Go(readiness{ln: ln})
	slog.Info("the kernel is ready", "addr", ln.Addr().String())
	if r.ready != nil {
		r.ready <- ln.Addr()
	}
	<-r.sup.stopped
	return kernelentrypoint.ExitOK
}

func listenTCP(addr string) (*net.TCPListener, error) {
	at, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", addr, err)
	}
	return net.ListenTCP("tcp", at)
}

// readiness accepts and closes the connections of the probe, so that they do not fill the
// backlog.
type readiness struct{ ln *net.TCPListener }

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
			return fmt.Errorf("accept on the readiness port: %w", err)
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
