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
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/store/common/secretcol/secretfile"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// Main runs the worker for cmd/worker and returns the exit code. It reads the flags
// in args (each falls back to an environment variable), runs until SIGINT or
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

// run works until ctx ends. It is Main without the signal and the process globals.
func run(ctx context.Context, args []string, p process) int {
	log := p.log
	opts, err := parseOptions(args, p.getenv, p.stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		log.Error("worker: invalid options", "error", err)
		return 2
	}
	c, err := opts.Complete()
	if err != nil {
		log.Error("worker: invalid options", "error", err)
		return 2
	}
	log.Info("worker: secret encryption", "secret-encryption", opts.SecretEncryption)
	log.Info("worker: storage proxies", "storage-proxies", opts.StorageProxies, "key-encryption", opts.StorageProxyKeyEncryption)
	w, err := New(ctx, c)
	if err != nil {
		log.Error("worker: start failed", "error", err)
		return 1
	}
	if err := w.Start(ctx); err != nil {
		log.Error("worker: start failed", "error", err)
		_ = w.Stop(context.WithoutCancel(ctx))
		return 1
	}
	log.Info("worker started")

	select {
	case <-ctx.Done():
	case <-w.Done():
		log.Error("worker: a loop ended before the stop")
		_ = w.Stop(context.WithoutCancel(ctx))
		return 1
	}

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.shutdownTimeout)
	defer cancel()
	if err := w.Stop(stopCtx); err != nil {
		log.Error("worker: stop failed", "error", err)
		return 1
	}
	log.Info("worker stopped")
	return 0
}

// parseOptions reads Options from args. A flag that is not given takes the value of its
// environment variable.
func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (Options, error) {
	var o Options
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
	fs.DurationVar(&o.ShutdownTimeout, "shutdown-timeout", 0, "time to wait for the loops on stop")
	fs.Func("release-grace", "how long the Pod or Job of a kernel that ended on its own stays before it is deleted, while a log data source is registered; 0 deletes it at once (default 1m0s)", func(s string) error {
		d, err := time.ParseDuration(s)
		if err != nil {
			return err
		}
		o.ReleaseGrace = &d
		return nil
	})
	fs.DurationVar(&o.AcquireDelay, "acquire-delay", 0, "time between the leases the worker takes at start-up (default 1s)")
	fs.DurationVar(&o.Machine.PollInterval, "poll-interval", 0, "how often a Machine asks again for a target it waits for, such as a folder of a Storage Proxy or a kernel (default 1m)")
	fs.BoolVar(&o.HistoryImport.Off, "history-import-off", false, "do not copy the old scheduling histories into transition_history at start-up")
	fs.DurationVar(&o.HistoryImport.Period, "history-import-period", 0, "how far back the old scheduling histories are copied (default 4320h)")
	fs.DurationVar(&o.FairShareObserve.Interval, "fair-share-observe-interval", 0, "time between two passes of the fair share observation of the usage of the kernels (default 1m)")
	fs.DurationVar(&o.FairShareCalculate.Interval, "fair-share-calculate-interval", 0, "time between two rounds of the fair share calculation (default 5m)")
	fs.DurationVar(&o.VolumeUsage.Interval, "volume-usage-interval", 0, "time between two computations of the usage of a volume of a Storage Proxy (default 5m)")
	fs.StringVar(&o.MetricStoreURL, "metric-store-url", getenv("BACKEND_AI_METRIC_STORE_URL"), "Prometheus query API address the default metric data source is created with when there is none (env BACKEND_AI_METRIC_STORE_URL)")
	envOn, err := boolEnv(getenv, "BACKEND_AI_ENVIRONMENTS")
	if err != nil {
		return Options{}, err
	}
	envFake, err := boolEnv(getenv, "BACKEND_AI_ENVIRONMENTS_ALLOW_FAKE")
	if err != nil {
		return Options{}, err
	}
	environments := fs.Bool("environments", envOn, "run the sessions and the networks on the registered execution environments (env BACKEND_AI_ENVIRONMENTS)")
	envSync := fs.Duration("environments-sync-interval", 0, "with -environments, the time between two reads of the registered environments (default 30s)")
	envNode := fs.Duration("environments-node-interval", 0, "with -environments, the time between two node reports of an environment (default 15s)")
	allowFake := fs.Bool("environments-allow-fake", envFake, "with -environments, build the environments of the fake kind and give the kernels of no environment a fake one, which keep their kernels in memory (env BACKEND_AI_ENVIRONMENTS_ALLOW_FAKE)")
	secretFile := fs.String("secret-encryption-file", getenv("BACKEND_AI_SECRET_ENCRYPTION_FILE"), "JSON file of the secret-encryption section (env BACKEND_AI_SECRET_ENCRYPTION_FILE)")
	proxiesFile := fs.String("storage-proxies-file", getenv("BACKEND_AI_STORAGE_PROXIES_FILE"), "JSON file of the Storage Proxies the vfolder Machine asks (env BACKEND_AI_STORAGE_PROXIES_FILE)")
	gatewayFile := fs.String("gateway-auth-file", getenv("BACKEND_AI_GATEWAY_AUTH_FILE"), "with -environments, JSON file of the Manager api and the WebUI origins the settings of the authenticated Gateways name (env BACKEND_AI_GATEWAY_AUTH_FILE)")
	proxyKeyFile := fs.String("storage-proxy-key-encryption-file", getenv("BACKEND_AI_STORAGE_PROXY_KEY_ENCRYPTION_FILE"), "JSON file of the key encryption keys of the worker keys, in the format of the secret-encryption section (env BACKEND_AI_STORAGE_PROXY_KEY_ENCRYPTION_FILE)")
	fs.DurationVar(&o.StorageProxyClient.Timeout, "storage-proxy-timeout", 0, "time limit of a call to a Storage Proxy (default 10s)")
	fs.DurationVar(&o.StorageProxyClient.RequestTTL, "storage-proxy-request-ttl", 0, "how long a request to a Storage Proxy lives (default 30m)")
	fs.DurationVar(&o.StorageProxyClient.KeyRefresh, "storage-proxy-key-refresh", 0, "how long the worker keys are used before they are read again (default 1m)")
	fs.DurationVar(&o.StorageProxyClient.HeartbeatInterval, "storage-proxy-heartbeat-interval", 0, "how often a Storage Proxy worker updates its heartbeat (default 30s)")
	fs.DurationVar(&o.StorageProxyClient.HeartbeatMargin, "storage-proxy-heartbeat-margin", 0, "how far past the expiry of an unrun request the heartbeat must be before the request is requested again (default two heartbeat intervals)")
	fs.DurationVar(&o.StorageProxyClient.RetryBase, "storage-proxy-retry-base", 0, "the wait before the next attempt after a failed state the next attempt fixes, doubled for each failure in a row (default 30s)")
	fs.DurationVar(&o.StorageProxyClient.RetryMax, "storage-proxy-retry-max", 0, "the longest wait before the next attempt (default 10m)")
	if err := fs.Parse(args); err != nil {
		return Options{}, err
	}
	if *proxiesFile != "" {
		c, err := ReadStorageProxies(*proxiesFile)
		if err != nil {
			return Options{}, err
		}
		o.StorageProxies = c
	}
	if *gatewayFile != "" {
		c, err := ReadGatewayAuthConfig(*gatewayFile)
		if err != nil {
			return Options{}, err
		}
		o.GatewayAuthConfig = c
	}
	if *proxyKeyFile != "" {
		c, err := secretfile.Read(*proxyKeyFile)
		if err != nil {
			return Options{}, err
		}
		o.StorageProxyKeyEncryption = c
	}
	if *allowFake && !*environments {
		return Options{}, errors.New("-environments-allow-fake needs -environments")
	}
	if (*envSync != 0 || *envNode != 0) && !*environments {
		return Options{}, errors.New("-environments-sync-interval and -environments-node-interval need -environments")
	}
	if *environments {
		o.Environments = &EnvironmentsOptions{AllowFake: *allowFake, SyncInterval: *envSync, NodeInterval: *envNode}
		if *allowFake {
			o.Environments.Default = environment.NewFakeEnvironment("default")
		}
	}
	if *secretFile != "" {
		c, err := secretfile.Read(*secretFile)
		if err != nil {
			return Options{}, err
		}
		o.SecretEncryption = c
	}
	return o, nil
}

// boolEnv reads the boolean environment variable name; an unset one is false.
func boolEnv(getenv func(string) string, name string) (bool, error) {
	v := getenv(name)
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return b, nil
}
