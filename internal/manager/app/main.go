package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/secretcol/secretfile"
)

// Main runs the manager for cmd/manager and returns the exit code. It reads the
// flags in args (each falls back to an environment variable), serves until SIGINT or
// SIGTERM, then stops.
func Main(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args, process{getenv: os.Getenv, stderr: os.Stderr, log: setupLogger(os.Stderr)})
}

// setupLogger returns the logger of the process and makes it the default logger, which
// the packages log through (the request and error logs of the api layer). Main calls it,
// not run, so a test that calls run leaves the global alone.
func setupLogger(w io.Writer) *slog.Logger {
	log := slog.New(slog.NewTextHandler(w, nil))
	slog.SetDefault(log)
	return log
}

// process is what run takes from the operating system.
type process struct {
	getenv func(string) string
	stderr io.Writer
	log    *slog.Logger
}

// run serves until ctx ends. It is Main without the signal and the process globals.
func run(ctx context.Context, args []string, p process) int {
	log := p.log
	opts, err := parseOptions(args, p.getenv, p.stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		log.Error("manager: invalid options", "error", err)
		return 2
	}
	c, err := opts.Complete()
	if err != nil {
		log.Error("manager: invalid options", "error", err)
		return 2
	}
	log.Info("manager: secret encryption", "secret-encryption", opts.SecretEncryption)
	if c.publicURL == "" {
		log.Info("manager: no public url, so a login method instance shows no callback address and a browser cannot open an app of an authenticated group", "flag", "public-url")
	}
	s, err := New(ctx, c)
	if err != nil {
		log.Error("manager: start failed", "error", err)
		return 1
	}
	if err := s.Start(ctx); err != nil {
		log.Error("manager: start failed", "error", err)
		_ = s.Stop(context.WithoutCancel(ctx))
		return 1
	}
	log.Info("manager started", "addr", s.Addr().String())

	<-ctx.Done()

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.shutdownTimeout)
	defer cancel()
	if err := s.Stop(stopCtx); err != nil {
		log.Error("manager: stop failed", "error", err)
		return 1
	}
	log.Info("manager stopped")
	return 0
}

// parseOptions reads Options from args. A flag that is not given takes the value of its
// environment variable.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (Options, error) {
	r, err := parseOptionsRest(args, getenv, stderr, "")
	return r.options, err
}

// parsedOptions are the Options and the arguments after the flags.
type parsedOptions struct {
	options Options
	rest    []string
}

// parseOptionsRest is parseOptions that also returns the arguments after the flags, and prints
// usage before the flags on -h when it is not empty.
func parseOptionsRest(args []string, getenv func(string) string, stderr io.Writer, usage string) (parsedOptions, error) {
	return parseOptionsWith(args, getenv, stderr, commandFlags{usage: usage})
}

// commandFlags is what a command adds to the flags of the server: the usage line printed before
// the flags on -h when it is not empty, and extra, which adds the flags of the command to the
// flag set before the arguments are parsed.
type commandFlags struct {
	usage string
	extra func(*flag.FlagSet)
}

// parseOptionsWith is parseOptionsRest for a command with flags of its own.
func parseOptionsWith(args []string, getenv func(string) string, stderr io.Writer, cmd commandFlags) (parsedOptions, error) {
	usage, extra := cmd.usage, cmd.extra
	var o Options
	fs := flag.NewFlagSet("manager", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if usage != "" {
		fs.Usage = func() {
			_, _ = fmt.Fprintln(stderr, usage)
			fs.PrintDefaults()
		}
	}
	fs.StringVar(&o.ListenAddr, "listen", getenv("BACKEND_AI_MANAGER_LISTEN_ADDR"), "HTTP listen address (env BACKEND_AI_MANAGER_LISTEN_ADDR)")
	fs.StringVar(&o.Postgres.URL, "postgres-url", getenv("BACKEND_AI_POSTGRES_URL"), "PostgreSQL URL (env BACKEND_AI_POSTGRES_URL)")
	fs.StringVar(&o.Postgres.ListenURL, "postgres-listen-url", getenv("BACKEND_AI_POSTGRES_LISTEN_URL"), "PostgreSQL URL for LISTEN (env BACKEND_AI_POSTGRES_LISTEN_URL)")
	fs.Func("postgres-max-conns", "connection pool limit", func(s string) error {
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return err
		}
		o.Postgres.MaxConns = int32(n)
		return nil
	})
	fs.DurationVar(&o.ShutdownTimeout, "shutdown-timeout", 0, "time to wait for requests on stop")
	fs.DurationVar(&o.NodeWait, "node-wait", 0, "time a GraphQL node loader waits for more ids (default 2ms)")
	fs.StringVar(&o.MetricStoreURL, "metric-store-url", getenv("BACKEND_AI_METRIC_STORE_URL"), "Prometheus query API address the default metric data source is created with when there is none (env BACKEND_AI_METRIC_STORE_URL)")
	fs.StringVar(&o.MetricTargetTokenFile, "metric-target-token-file", getenv("BACKEND_AI_METRIC_TARGET_TOKEN_FILE"), "file of the component token a Prometheus agent reads the metric targets of bare-metal agents with, at least 16 characters; without it they answer 401 (env BACKEND_AI_METRIC_TARGET_TOKEN_FILE)")
	fs.IntVar(&o.AgentMetricPort, "agent-metric-port", 0, "port the agents serve their metrics on, at the host of their address (default 6003)")
	fs.IntVar(&o.SessionMetricMaxSessions, "session-metric-max-sessions", 0, "most session ids a metric query of a user that reads only some sessions of a scope holds (default 200); raise -session-metric-max-rewritten-bytes with it")
	fs.IntVar(&o.SessionMetricMaxRewrittenBytes, "session-metric-max-rewritten-bytes", 0, "longest metric query sent to the metric store with the conditions of the server (default 16384); a query by session ids takes about 37 bytes per session for each series selector, and the store has to take this length (-search.maxQueryLen of VictoriaMetrics)")
	fs.DurationVar(&o.LogIngestDelay, "log-ingest-delay", 0, "how long a line takes to reach a log store; a session log query reads no line more recent (default 10s)")
	fs.StringVar(&o.PublicURL, "public-url", getenv("BACKEND_AI_PUBLIC_URL"), "origin of the API server (scheme and host, no path; the server adds /api), from which the callback addresses of the login methods and the login check address of the apps are made; without it a browser cannot open an app of an authenticated group (env BACKEND_AI_PUBLIC_URL)")
	trusted := fs.String("trusted-origin", getenv("BACKEND_AI_TRUSTED_ORIGIN"), "origins (scheme://host[:port], comma separated) of the WebUIs served from another host whose write requests are accepted (env BACKEND_AI_TRUSTED_ORIGIN)")
	proxiesFile := fs.String("storage-proxies-file", getenv("BACKEND_AI_STORAGE_PROXIES_FILE"), "JSON file of the Storage Proxies and their file token keys (env BACKEND_AI_STORAGE_PROXIES_FILE)")
	secretFile := fs.String("secret-encryption-file", getenv("BACKEND_AI_SECRET_ENCRYPTION_FILE"), "JSON file of the secret-encryption section (env BACKEND_AI_SECRET_ENCRYPTION_FILE)")
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		return parsedOptions{}, err
	}
	o.TrustedOrigins = splitList(*trusted)
	if *secretFile != "" {
		c, err := secretfile.Read(*secretFile)
		if err != nil {
			return parsedOptions{}, err
		}
		o.SecretEncryption = c
	}
	if *proxiesFile != "" {
		c, err := vfolderservice.ReadConfig(*proxiesFile)
		if err != nil {
			return parsedOptions{}, err
		}
		o.StorageProxies = c
	}
	return parsedOptions{options: o, rest: fs.Args()}, nil
}

// splitList splits a comma separated list and drops the empty items.
func splitList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
