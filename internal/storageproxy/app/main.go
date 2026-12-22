package app

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
)

// ConfigEnv is the environment variable that names the config file when `-config` is not given.
const ConfigEnv = "BACKEND_AI_STORAGE_PROXY_CONFIG"

// process is what a Main takes from the operating system.
type process struct {
	getenv func(string) string
	stderr io.Writer
	log    *slog.Logger
}

func setupLogger(w io.Writer) *slog.Logger {
	log := slog.New(slog.NewTextHandler(w, nil))
	slog.SetDefault(log)
	return log
}

func notifyContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// MainAPI runs the Storage Proxy api for cmd/storage-proxy-api and returns the exit code. It
// runs until SIGINT or SIGTERM.
func MainAPI(args []string) int {
	ctx, stop := notifyContext()
	defer stop()
	return runAPI(ctx, args, process{getenv: os.Getenv, stderr: os.Stderr, log: setupLogger(os.Stderr)})
}

// MainWorker runs the Storage Proxy worker for cmd/storage-proxy-worker and returns the exit
// code. It runs until SIGINT or SIGTERM.
func MainWorker(args []string) int {
	ctx, stop := notifyContext()
	defer stop()
	return runWorker(ctx, args, process{getenv: os.Getenv, stderr: os.Stderr, log: setupLogger(os.Stderr)})
}

// readConfig reads the config file named by `-config` or the environment.
func readConfig(name string, args []string, p process) (File, int) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(p.stderr)
	path := fs.String("config", p.getenv(ConfigEnv), "config file (env "+ConfigEnv+")")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return File{}, 0
		}
		return File{}, 2
	}
	if *path == "" {
		p.log.Error(name + ": no config file")
		return File{}, 2
	}
	f, err := ReadFile(*path)
	if err != nil {
		p.log.Error(name+": invalid config", "error", err)
		return File{}, 2
	}
	return f, -1
}

func runAPI(ctx context.Context, args []string, p process) int {
	f, code := readConfig("storage-proxy-api", args, p)
	if code >= 0 {
		return code
	}
	o, err := f.APIOptions()
	if err != nil {
		p.log.Error("storage-proxy-api: invalid options", "error", err)
		return 2
	}
	a, err := NewAPI(o)
	if err != nil {
		p.log.Error("storage-proxy-api: invalid options", "error", err)
		return 2
	}
	ln, err := net.Listen("tcp", a.ListenAddr())
	if err != nil {
		p.log.Error("storage-proxy-api: listen failed", "error", err)
		return 1
	}
	// Serve closes the listeners; this covers the return before it.
	defer func() { _ = ln.Close() }()
	clientLn, err := net.Listen("tcp", a.ClientListenAddr())
	if err != nil {
		p.log.Error("storage-proxy-api: listen failed", "error", err)
		return 1
	}
	p.log.Info("storage proxy api started", "addr", ln.Addr().String(), "client_addr", clientLn.Addr().String())
	if err := a.Serve(ctx, Listeners{Worker: ln, Client: clientLn}); err != nil {
		p.log.Error("storage-proxy-api: stopped with an error", "error", err)
		return 1
	}
	p.log.Info("storage proxy api stopped")
	return 0
}

func runWorker(ctx context.Context, args []string, p process) int {
	f, code := readConfig("storage-proxy-worker", args, p)
	if code >= 0 {
		return code
	}
	o, err := f.WorkerOptions()
	if err != nil {
		p.log.Error("storage-proxy-worker: invalid options", "error", err)
		return 2
	}
	o.Log = p.log
	w, err := NewWorker(o)
	if err != nil {
		p.log.Error("storage-proxy-worker: start failed", "error", err)
		return 1
	}
	p.log.Info("storage proxy worker started")
	if err := w.Run(ctx); err != nil {
		p.log.Error("storage-proxy-worker: stopped with an error", "error", err)
		return 1
	}
	p.log.Info("storage proxy worker stopped")
	return 0
}
