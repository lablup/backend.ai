package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	listenstore "github.com/lablup/backend.ai/internal/store/worker/listen"
	"github.com/lablup/backend.ai/internal/worker/appwrite"
	"github.com/lablup/backend.ai/internal/worker/environment"
	"github.com/lablup/backend.ai/internal/worker/historyimport"
	identityrecheckjob "github.com/lablup/backend.ai/internal/worker/identityrecheck"
	fairsharemachine "github.com/lablup/backend.ai/internal/worker/machines/fairshare"
	notificationjob "github.com/lablup/backend.ai/internal/worker/notification"
	accessloginjob "github.com/lablup/backend.ai/internal/worker/periodic/accesslogin"
	gatewayauthjob "github.com/lablup/backend.ai/internal/worker/periodic/gatewayauth"
	metricroutesjob "github.com/lablup/backend.ai/internal/worker/periodic/metricroutes"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
	revisioncontentjob "github.com/lablup/backend.ai/internal/worker/periodic/revisioncontent"
	sessionappjob "github.com/lablup/backend.ai/internal/worker/periodic/sessionapp"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
	revisionportsjob "github.com/lablup/backend.ai/internal/worker/revisionports"
	"github.com/lablup/backend.ai/internal/worker/routines/agentdevicepurge"
	"github.com/lablup/backend.ai/internal/worker/routines/agentimagepurge"
	"github.com/lablup/backend.ai/internal/worker/routines/agentlost"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
	volumeusagejob "github.com/lablup/backend.ai/internal/worker/volumeusage"
)

const (
	defaultShutdownTimeout = 30 * time.Second
	defaultLeaseTTL        = 30 * time.Second
	defaultAcquireDelay    = time.Second
	defaultWorkers         = 4
	defaultBatch           = 64
	defaultBackoffBase     = time.Second
	defaultBackoffMax      = 5 * time.Minute
	defaultPollInterval    = time.Minute
	defaultScanGap         = 100 * time.Millisecond
	// pollSlackShare is the part of the poll interval that is the default poll slack.
	pollSlackShare         = 10
	defaultDataSourceRetry = 30 * time.Second
	defaultReleaseGrace    = time.Minute

	defaultAgentHeartbeatTimeout = time.Minute
	defaultAgentCheckInterval    = 10 * time.Second
	defaultAgentLostBatch        = 100

	// A device that has been gone this long and that no kernel record refers to is deleted.
	defaultGoneDeviceRetention     = 7 * 24 * time.Hour
	defaultGoneDevicePurgeInterval = time.Hour
	defaultGoneDevicePurgeBatch    = 100

	// metricQueryTimeout limits one query of an auto scaling metric: a pass reads many
	// deployments one after the other.
	metricQueryTimeout = 5 * time.Second

	defaultAgentImagePurgeInterval = 5 * time.Second
	defaultAgentImagePurgeBatch    = 20
	defaultAgentImagePurgeTimeout  = 30 * time.Second
	defaultAgentImagePurgeExpiry   = 10 * time.Minute
)

// Options is the input of the worker. Complete fills the defaults and checks it.
type Options struct {
	Postgres db.Options
	// ShutdownTimeout is how long Main waits in Stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// Holder names this server in the leases. Empty means <hostname>-<pid>.
	Holder string
	// LeaseTTL is the time a lease lasts after it is acquired or renewed. Zero means 30s.
	LeaseTTL time.Duration
	// AcquireDelay is reconcile.Config.AcquireDelay. Zero means 1s.
	AcquireDelay time.Duration
	// Machine tunes the Machine of every entity type. A zero field takes its default:
	// Workers 4, Batch 64, Backoff 1s up to 5m, PollInterval 1m, PollSlack a tenth of PollInterval, ScanGap 100ms.
	Machine reconcile.Options
	// SessionWaitTimeout is how long a session may stay in preparing or creating before it
	// fails, unless its current kernels are all in the next state. Zero means the default of the
	// session Machine (10m).
	SessionWaitTimeout time.Duration
	// ReleaseGrace is how long the Pod or Job of a kernel that ended on its own stays before its
	// release while a log data source is registered. Nil means 60s, and zero no wait.
	ReleaseGrace *time.Duration
	// NetworkCreateTimeout is how long a network may stay in creating before it fails with the
	// code create_timeout. Zero means the default of the network Machine (10m).
	NetworkCreateTimeout time.Duration
	// AgentHeartbeatTimeout is how long an agent may stay silent before it is LOST. Zero means 1m.
	AgentHeartbeatTimeout time.Duration
	// AgentCheckInterval is the time between two checks of the agent heartbeats. Zero means 10s.
	AgentCheckInterval time.Duration
	// AgentRuntime deletes images from the disk of an agent. Without it the worker ends every
	// image purge request as failed.
	AgentRuntime agentimagepurge.Runtime
	// AgentImagePurgeInterval is the time between two reads of the image purge requests. Zero
	// means 5s.
	AgentImagePurgeInterval time.Duration
	// Listen tunes the wake-up listener; a zero field takes the default of listenstore.
	Listen listenstore.Options
	// SecretEncryption configures the encryption of the secret columns, in the format of the
	// manager. The zero value stores plaintext.
	SecretEncryption secretcol.Config
	// Retention tunes the retention sweep (period, batch, rows per pass); a zero field takes the
	// default of retentionjob.
	Retention retentionjob.Options
	// RevisionPorts tunes the fill of the ports and the health check of the model revisions that
	// have none (period, batch); a zero field takes the default of revisionportsjob.
	RevisionPorts revisionportsjob.Options
	// RevisionContent tunes the completion of the content of the deployment revisions (period,
	// batch); a zero field takes the default of revisioncontentjob.
	RevisionContent revisioncontentjob.Options
	// VolumeUsage tunes the computation of the usage of the volumes of the Storage Proxies (the time
	// between two requests of a volume and between two asks about one); a zero field takes the
	// default of volumeusagejob.
	VolumeUsage volumeusagejob.Options
	// Notification tunes the notification sender; a zero field takes the default of notificationjob.
	Notification notificationjob.Options
	// IdentityRecheck tunes the recheck of the external identities (the time between two passes, the
	// time between two rechecks of an identity, the batch, the unavailable answers in a row that
	// revoke); a zero field takes the default of identityrecheckjob.
	IdentityRecheck identityrecheckjob.Options
	// FairShareObserve tunes the fair share observation and FairShareCalculate the calculation (the
	// time between two passes); a zero Interval takes the default of fairsharemachine. The batch
	// is a constant of the package.
	FairShareObserve, FairShareCalculate fairsharemachine.Options
	// HistoryImport tunes the copy of the old scheduling histories at start-up: Off turns it
	// off, Period (zero 180 days) is how far back it copies, Batch (zero 10000) the rows
	// committed at a time.
	HistoryImport historyimport.Options
	// StorageProxies are the Storage Proxies the vfolder Machine asks for the folders of the volumes
	// they serve. With none configured the Machine uses the fake one; with one or more, a volume no
	// Storage Proxy serves is an error.
	StorageProxies StorageProxies
	// StorageProxyClient tunes the client of the Storage Proxies (the timeout of a call, the time a
	// request lives, how long the worker keys are used before they are read again).
	StorageProxyClient storageproxyclient.Options
	// StorageProxyKeyEncryption holds the key encryption keys of the worker keys of the Storage
	// Proxies, in the format of SecretEncryption. Only the config of the worker has them, so the API
	// server cannot decrypt the keys. It is required with StorageProxies.
	StorageProxyKeyEncryption secretcol.Config
	// MetricStoreURL is the address of the Prometheus query API of the default metric data source,
	// such as http://prometheus:9090: Start creates that data source when the metrics have no
	// default one and does not read it otherwise. The auto scaling rules of the deployments query
	// the default data source, and every read fails as not configured while there is none.
	MetricStoreURL string
	// DataSourceRetry is the gap between two attempts to create the data source of
	// MetricStoreURL after one failed. Zero is 30s.
	DataSourceRetry time.Duration
	// GatewayAuth tunes the job that keeps the settings of the authenticated Gateways (the time
	// between two passes, the age a token is rotated at, the grace before a deletion); a zero field
	// takes the default of gatewayauthjob. It runs only with Environments.
	GatewayAuth gatewayauthjob.Options
	// GatewayAuthConfig is what the settings of the authenticated Gateways name. With none an
	// authenticated ingress gateway is left not applied, with the reason.
	GatewayAuthConfig GatewayAuthConfig
	// MetricRoutes tunes the job that keeps the routes of the node metrics in the Collectors of
	// the Kubernetes clusters (the time between two passes, the names of the Collector); a zero
	// field takes the default of metricroutesjob. It runs only with Environments.
	MetricRoutes metricroutesjob.Options
	// AppRequests tunes the routine that passes the app requests of the sessions to their kernels
	// (the requests at a time, how long one is tried); a zero field takes the default of
	// sessionappjob. It runs only with Environments.
	AppRequests sessionappjob.Options
	// ReleasedFrontends tunes the routine that closes the addresses of released ingress
	// frontends; zero takes the default of releasedfrontendjob. It runs only with Environments.
	ReleasedFrontends releasedfrontendjob.Options
	// AccessLogins tunes the routine that deletes the access logins of the apps that can no longer
	// be used; a zero field takes the default of accessloginjob.
	AccessLogins accessloginjob.Options
	// Environments configures the runtimes of the sessions and the networks. Nil leaves the
	// Machines of the sessions and networks with no Actions.
	Environments *EnvironmentsOptions
}

// Completed is the validated form of Options. Build it with Options.Complete.
type Completed struct {
	postgres        db.Config
	shutdownTimeout time.Duration
	reconcile       reconcile.Config
	machine         reconcile.Options
	sessionWait     time.Duration
	releaseGrace    time.Duration
	networkCreate   time.Duration
	listen          listenstore.Options
	secrets         *secret.Pool
	agentLost       agentlost.Options
	devicePurge     agentdevicepurge.Options
	agentRuntime    agentimagepurge.Runtime
	agentImagePurge agentimagepurge.Options
	retention       retentionjob.Options
	revisionPorts   revisionportsjob.Options
	revisionContent revisioncontentjob.Options
	volumeUsage     volumeusagejob.Options
	notification    notificationjob.Options
	identityRecheck identityrecheckjob.Options
	fairShare       fairShareOptions
	historyImport   historyimport.Options
	metricBootstrap *datasource.Bootstrap
	dataSourceRetry time.Duration
	storageProxies  []storageproxyclient.Config
	storageProxy    storageproxyclient.Options
	proxyKeys       *secret.Pool
	environments    *environments
	gatewayAuth     gatewayauthjob.Options
	gatewayConfig   GatewayAuthConfig
	metricRoutes    metricroutesjob.Options
	appRequests     sessionappjob.Options
	released        releasedfrontendjob.Options
	accessLogins    accessloginjob.Options
}

// Complete fills the defaults and validates the options.
func (o Options) Complete() (Completed, error) {
	if o.ShutdownTimeout < 0 {
		return Completed{}, fmt.Errorf("shutdown timeout must not be negative: %s", o.ShutdownTimeout)
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	if o.NetworkCreateTimeout < 0 {
		return Completed{}, fmt.Errorf("network create timeout must not be negative: %s", o.NetworkCreateTimeout)
	}
	if o.SessionWaitTimeout < 0 {
		return Completed{}, fmt.Errorf("session wait timeout must not be negative: %s", o.SessionWaitTimeout)
	}
	releaseGrace := defaultReleaseGrace
	if o.ReleaseGrace != nil {
		releaseGrace = *o.ReleaseGrace
	}
	if releaseGrace < 0 {
		return Completed{}, fmt.Errorf("release grace must not be negative: %s", releaseGrace)
	}
	if o.LeaseTTL < 0 || o.AcquireDelay < 0 {
		return Completed{}, fmt.Errorf("lease ttl and acquire delay must not be negative: %s, %s", o.LeaseTTL, o.AcquireDelay)
	}
	if o.Holder == "" {
		host, err := os.Hostname()
		if err != nil {
			return Completed{}, fmt.Errorf("name the lease holder: %w", err)
		}
		o.Holder = fmt.Sprintf("%s-%d", host, os.Getpid())
	}
	if err := o.Listen.Validate(); err != nil {
		return Completed{}, err
	}
	pg, err := o.Postgres.Complete()
	if err != nil {
		return Completed{}, err
	}
	if err := o.HistoryImport.Validate(); err != nil {
		return Completed{}, err
	}
	secrets, err := o.SecretEncryption.Pool()
	if err != nil {
		return Completed{}, err
	}
	proxyKeys, err := o.StorageProxyKeyEncryption.Pool()
	if err != nil {
		return Completed{}, fmt.Errorf("storage proxy key encryption: %w", err)
	}
	if len(o.StorageProxies.Proxies) > 0 && o.StorageProxyKeyEncryption.ConfigProvider == nil {
		return Completed{}, errors.New("storage proxies need the key encryption keys of the worker keys (storage proxy key encryption)")
	}
	for _, c := range o.StorageProxies.configs() {
		if err := c.Validate(); err != nil {
			return Completed{}, err
		}
	}
	storageProxy, err := o.StorageProxyClient.Complete()
	if err != nil {
		return Completed{}, err
	}
	retention, err := o.Retention.Complete()
	if err != nil {
		return Completed{}, err
	}
	revisionPorts, err := o.RevisionPorts.Complete()
	if err != nil {
		return Completed{}, err
	}
	revisionContent, err := o.RevisionContent.Complete()
	if err != nil {
		return Completed{}, err
	}
	volumeUsage, err := o.VolumeUsage.Complete()
	if err != nil {
		return Completed{}, fmt.Errorf("-volume-usage-interval: %w", err)
	}
	notification, err := o.Notification.Complete()
	if err != nil {
		return Completed{}, err
	}
	identityRecheck, err := o.IdentityRecheck.Complete()
	if err != nil {
		return Completed{}, err
	}
	fairShareObserve, err := o.FairShareObserve.CompleteObserve()
	if err != nil {
		return Completed{}, fmt.Errorf("-fair-share-observe-interval: %w", err)
	}
	fairShareCalculate, err := o.FairShareCalculate.CompleteCalculate()
	if err != nil {
		return Completed{}, fmt.Errorf("-fair-share-calculate-interval: %w", err)
	}
	if o.DataSourceRetry < 0 {
		return Completed{}, fmt.Errorf("data source retry must not be negative: %s", o.DataSourceRetry)
	}
	if o.DataSourceRetry == 0 {
		o.DataSourceRetry = defaultDataSourceRetry
	}
	var metricBootstrap *datasource.Bootstrap
	if o.MetricStoreURL != "" {
		b, err := datasourceprometheus.Bootstrap(o.MetricStoreURL)
		if err != nil {
			return Completed{}, err
		}
		metricBootstrap = &b
	}
	gatewayAuth, err := o.GatewayAuth.Complete()
	if err != nil {
		return Completed{}, err
	}
	if err := o.GatewayAuthConfig.validate(); err != nil {
		return Completed{}, err
	}
	metricRoutes, err := o.MetricRoutes.Complete()
	if err != nil {
		return Completed{}, err
	}
	appRequests, err := o.AppRequests.Complete()
	if err != nil {
		return Completed{}, err
	}
	released, err := o.ReleasedFrontends.Complete()
	if err != nil {
		return Completed{}, err
	}
	accessLogins, err := o.AccessLogins.Complete()
	if err != nil {
		return Completed{}, err
	}
	envs, err := o.Environments.complete()
	if err != nil {
		return Completed{}, err
	}
	c := Completed{
		environments:    envs,
		gatewayAuth:     gatewayAuth,
		gatewayConfig:   o.GatewayAuthConfig,
		appRequests:     appRequests,
		metricRoutes:    metricRoutes,
		released:        released,
		accessLogins:    accessLogins,
		metricBootstrap: metricBootstrap,
		dataSourceRetry: o.DataSourceRetry,
		secrets:         secrets,
		storageProxies:  o.StorageProxies.configs(),
		storageProxy:    storageProxy,
		proxyKeys:       proxyKeys,
		retention:       retention,
		revisionPorts:   revisionPorts,
		revisionContent: revisionContent,
		volumeUsage:     volumeUsage,
		notification:    notification,
		identityRecheck: identityRecheck,
		fairShare:       fairShareOptions{observe: fairShareObserve, calculate: fairShareCalculate},
		historyImport:   o.HistoryImport,
		postgres:        pg,
		shutdownTimeout: o.ShutdownTimeout,
		reconcile: reconcile.Config{
			Holder:       o.Holder,
			LeaseTTL:     cmp.Or(o.LeaseTTL, defaultLeaseTTL),
			AcquireDelay: cmp.Or(o.AcquireDelay, defaultAcquireDelay),
		},
		machine: reconcile.Options{
			Workers: cmp.Or(o.Machine.Workers, defaultWorkers),
			Batch:   cmp.Or(o.Machine.Batch, defaultBatch),
			Backoff: reconcile.Backoff{
				Base: cmp.Or(o.Machine.Backoff.Base, defaultBackoffBase),
				Max:  cmp.Or(o.Machine.Backoff.Max, defaultBackoffMax),
			},
			PollInterval: cmp.Or(o.Machine.PollInterval, defaultPollInterval),
			PollSlack:    cmp.Or(o.Machine.PollSlack, cmp.Or(o.Machine.PollInterval, defaultPollInterval)/pollSlackShare),
			ScanGap:      cmp.Or(o.Machine.ScanGap, defaultScanGap),
		},
		sessionWait:   o.SessionWaitTimeout,
		releaseGrace:  releaseGrace,
		networkCreate: o.NetworkCreateTimeout,
		listen:        o.Listen,
		agentLost: agentlost.Options{
			HeartbeatTimeout: cmp.Or(o.AgentHeartbeatTimeout, defaultAgentHeartbeatTimeout),
			CheckInterval:    cmp.Or(o.AgentCheckInterval, defaultAgentCheckInterval),
			Batch:            defaultAgentLostBatch,
		},
		devicePurge: agentdevicepurge.Options{
			Retention:     defaultGoneDeviceRetention,
			CheckInterval: defaultGoneDevicePurgeInterval,
			Batch:         defaultGoneDevicePurgeBatch,
		},
		agentRuntime: o.AgentRuntime,
		agentImagePurge: agentimagepurge.Options{
			CheckInterval: cmp.Or(o.AgentImagePurgeInterval, defaultAgentImagePurgeInterval),
			Batch:         defaultAgentImagePurgeBatch,
			CallTimeout:   defaultAgentImagePurgeTimeout,
			Expiry:        defaultAgentImagePurgeExpiry,
		},
	}
	if err := c.machine.Validate(); err != nil {
		return Completed{}, fmt.Errorf("machine options: %w", err)
	}
	return c, nil
}

// Worker is the worker: a connection pool and the loops of its reconcilers and runtimes.
type Worker struct {
	pool         *pgxpool.Pool
	reconcilers  []routine.Routine
	runtimes     []routine.Routine
	rec          *reconcile.Worker
	environments *environment.Registry

	mu      sync.Mutex
	group   *routine.Group
	started bool
	stopped bool
}

// New opens the connection pool and builds the reconcilers: the wake-up listener, the
// Reconciler with the Machine of every entity that has a lifecycle (registerMachines) and the
// wake-up sender.
func New(ctx context.Context, c Completed) (_ *Worker, err error) {
	pool, err := db.Open(ctx, c.postgres)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			pool.Close()
		}
	}()
	listener, err := listenstore.New(c.postgres, c.listen)
	if err != nil {
		return nil, err
	}
	leases, err := leasestore.New(pool)
	if err != nil {
		return nil, err
	}
	failures, err := workerhistory.New(pool)
	if err != nil {
		return nil, err
	}
	rec, err := reconcile.NewWorker(c.reconcile, reconcile.Deps{
		Leases:        leases,
		Notifications: listener.Notifications(),
		Failures:      failures,
		Clock:         reconcile.SystemClock{},
	})
	if err != nil {
		return nil, err
	}
	wake, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		return nil, err
	}
	registry := containerregistryservice.New(containerregistryservice.Options{})
	proxies, err := newStorageProxy(pool, c)
	if err != nil {
		return nil, err
	}
	sources, err := newDataSources(dataSourceDeps{pool: pool, secrets: c.secrets, bootstrap: c.metricBootstrap, retry: c.dataSourceRetry})
	if err != nil {
		return nil, err
	}
	deps := machineDeps{
		pool:          pool,
		wake:          wake,
		opts:          c.machine,
		holder:        c.reconcile.Holder,
		sessionWait:   c.sessionWait,
		releaseGrace:  c.releaseGrace,
		networkCreate: c.networkCreate,
		secrets:       c.secrets,
		metricStore:   sources.metrics,
		registry:      registry,
	}
	// A nil client must stay a nil interface.
	var modelFiles revisionportsjob.Files
	var usageProxy volumeusagejob.Proxy
	if proxies != nil {
		deps.storageProxy, modelFiles, usageProxy = proxies, proxies, proxies
	}
	runtimes := []routine.Routine{sources}
	var envRegistry *environment.Registry
	if c.environments != nil {
		c.environments.sync.FirstRead = func() { wake.Notify(deployment.ReplicaGroupKind{}.Type()) }
		environmentRoutines, err := c.environments.register(rec, pool, c.secrets)
		if err != nil {
			return nil, err
		}
		router := environment.NewSessionRouter(c.environments.registry)
		deps.kernels, deps.health = router, router
		deps.networks = environment.NewNetworkRouter(c.environments.registry)
		addresses := environment.NewAppAddressRouter(c.environments.registry)
		writer, err := appwrite.New(appwrite.Options{Addresses: addresses, WebUIOrigins: c.gatewayConfig.WebUIOrigins})
		if err != nil {
			return nil, err
		}
		deps.labels, deps.addresses = addresses, writer
		runtimes = append(runtimes, environmentRoutines...)
		envRegistry = c.environments.registry
		deps.environments = envRegistry
		if err := registerReleasedFrontends(rec, releasedFrontendDeps{pool: pool, runtimes: envRegistry, wake: wake, opts: c.released}); err != nil {
			return nil, err
		}
		if err := registerSessionApps(rec, pool, environment.NewAppRouter(envRegistry), c.appRequests); err != nil {
			return nil, err
		}
		err = registerGatewayAuth(rec, gatewayAuthDeps{pool: pool, leases: leases, runtimes: envRegistry, config: c.gatewayConfig, opts: c.gatewayAuth, holder: c.reconcile.Holder})
		if err != nil {
			return nil, err
		}
		if err := registerMetricRoutes(rec, metricRoutesDeps{pool: pool, secrets: c.secrets, runtimes: envRegistry, opts: c.metricRoutes}); err != nil {
			return nil, err
		}
	}
	if err := registerAccessLogins(rec, pool, c.accessLogins); err != nil {
		return nil, err
	}
	if err := registerMachines(rec, deps); err != nil {
		return nil, err
	}
	if err := registerAgentLost(rec, pool, c.agentLost); err != nil {
		return nil, err
	}
	if err := registerAgentDevicePurge(rec, pool, c.devicePurge); err != nil {
		return nil, err
	}
	if err := registerAgentImagePurge(rec, pool, c.agentRuntime, c.agentImagePurge); err != nil {
		return nil, err
	}
	if err := registerJobs(rec, jobDeps{pool: pool, secrets: c.secrets, retention: c.retention, revisionPorts: c.revisionPorts, revisionContent: c.revisionContent, modelFiles: modelFiles, volumeUsage: c.volumeUsage, usageProxy: usageProxy, notification: c.notification, identityRecheck: c.identityRecheck, fairShare: c.fairShare}); err != nil {
		return nil, err
	}
	imports, err := newHistoryImport(pool, c.historyImport)
	if err != nil {
		return nil, err
	}
	return &Worker{pool: pool, runtimes: append(runtimes, imports), reconcilers: []routine.Routine{listener, rec, wakeupSender{notifier: wake}}, rec: rec, environments: envRegistry}, nil
}

// Start runs every reconciler and runtime in its own routine and returns. Every change
// the worker makes has the worker as its actor.
func (w *Worker) Start(ctx context.Context) error {
	ctx = requestctx.WithActor(ctx, requestctx.WorkerActor())
	group, err := w.markStarted(ctx)
	if err != nil {
		return err
	}
	loops := slices.Concat(w.runtimes, w.reconcilers)
	for _, l := range loops {
		group.Go(l)
	}
	return nil
}

// Done returns a channel that is closed when every loop returned, which happens before
// Stop only when a loop failed and ended the others. It is nil before Start.
func (w *Worker) Done() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.group == nil {
		return nil
	}
	return w.group.Done()
}

// markStarted creates the group of the loops. Stop ends its context.
func (w *Worker) markStarted(ctx context.Context) (*routine.Group, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.stopped {
		return nil, errors.New("worker is already started or stopped")
	}
	w.started = true
	group, _ := routine.NewGroup(context.WithoutCancel(ctx))
	w.group = group
	return group, nil
}

// markStopped records the stop and returns the group of the loops, nil when Start did
// not run. already is true when Stop ran before.
func (w *Worker) markStopped() (group *routine.Group, already bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return nil, true
	}
	w.stopped = true
	return w.group, false
}

// Stop ends the loops, waits for them until ctx ends, and closes the pool.
func (w *Worker) Stop(ctx context.Context) error {
	group, already := w.markStopped()
	if already {
		return nil
	}
	defer w.pool.Close()
	if group == nil {
		return nil
	}

	group.Stop()
	err := group.WaitContext(ctx)
	if w.environments != nil {
		w.environments.Close(ctx)
	}
	return err
}

// wakeupSender sends the marks of the wake-up notifier until ctx ends.
type wakeupSender struct{ notifier *wakeup.Notifier }

func (wakeupSender) Name() string { return "wakeup" }

func (w wakeupSender) Run(ctx context.Context) error { return w.notifier.Run(ctx) }

// registerAgentLost registers the routine that marks the agents whose heartbeat stopped.
func registerAgentLost(w *reconcile.Worker, pool *pgxpool.Pool, o agentlost.Options) error {
	st, err := workeragent.New(pool)
	if err != nil {
		return err
	}
	r, err := agentlost.New(st, reconcile.SystemClock{}, o)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(agentlost.Name, r)
}

// registerAgentDevicePurge registers the routine that deletes the devices gone for long.
func registerAgentDevicePurge(w *reconcile.Worker, pool *pgxpool.Pool, o agentdevicepurge.Options) error {
	st, err := workeragent.New(pool)
	if err != nil {
		return err
	}
	r, err := agentdevicepurge.New(st, reconcile.SystemClock{}, o)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(agentdevicepurge.Name, r)
}

// registerAgentImagePurge registers the routine that sends the image purge requests of the
// agents to their runtime. Without a runtime the routine ends every request as failed.
func registerAgentImagePurge(w *reconcile.Worker, pool *pgxpool.Pool, rt agentimagepurge.Runtime, o agentimagepurge.Options) error {
	st, err := workeragent.New(pool)
	if err != nil {
		return err
	}
	r, err := agentimagepurge.New(st, rt, reconcile.SystemClock{}, o)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(agentimagepurge.Name, r)
}
