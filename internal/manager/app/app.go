package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"sync"
	"time"

	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	metrictargetsrest "github.com/lablup/backend.ai/internal/api/rest/metrictargets"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/routine"
	containerregistryservice "github.com/lablup/backend.ai/internal/service/containerregistry"
	vfolderservice "github.com/lablup/backend.ai/internal/service/vfolder"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const (
	defaultListenAddr        = "127.0.0.1:8091"
	defaultShutdownTimeout   = 30 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
	maxNodeWait              = 100 * time.Millisecond
	defaultLastUsedInterval  = time.Minute
)

// Options is the input of the manager. Complete fills the defaults and checks it.
type Options struct {
	// ListenAddr is the address of the HTTP server. Empty means 127.0.0.1:8091.
	ListenAddr string
	Postgres   db.Options
	// ShutdownTimeout is how long Main waits in Stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout limits reading a request header. Zero means 10s.
	ReadHeaderTimeout time.Duration
	// NodeWait is how long a GraphQL node loader waits for more ids before it reads. Zero
	// means resolver.DefaultNodeWait; at most 100ms.
	NodeWait time.Duration
	// WakeupInterval is the tick of the wake-up notification: each tick sends one NOTIFY for
	// each entity type marked since the last tick. Zero means 50ms.
	WakeupInterval time.Duration
	// EntityExtensionReloadInterval is the period of the reload of the entity extension
	// states that does not wait for a notification. Zero means 30s.
	EntityExtensionReloadInterval time.Duration
	// LastUsedInterval is the shortest time between two records of the last use of a user token.
	// Zero means 1 minute.
	LastUsedInterval time.Duration
	// Authenticator identifies the caller of an /api request. Nil means the tokens the server
	// issued (`manager token issue`, `Authorization: Bearer <token>`); a request with no valid
	// token is rejected with 401, except the paths the slots list as open.
	Authenticator middleware.Authenticator
	// SecretEncryption configures the encryption of the secret columns. The zero value
	// stores plaintext.
	SecretEncryption secretcol.Config
	// MetricStoreURL is the address of the Prometheus query API of the default metric data source:
	// Start creates that data source when the metrics have no default one and does not read it
	// otherwise.
	MetricStoreURL string
	// MetricTargetTokenFile is the file of the component token a Prometheus agent reads the
	// metric targets with, at least 16 characters. Empty refuses every request for them.
	MetricTargetTokenFile string
	// AgentMetricPort is the port the agents serve their metrics on, at the host of their
	// address. Zero means 6003.
	AgentMetricPort int
	// SessionMetricMaxSessions is the most session ids a metric query of a user that reads only
	// some sessions of a scope holds; a scope with more is rejected with 400. Zero means
	// metricqueryservice.DefaultMaxSessions.
	SessionMetricMaxSessions int
	// SessionMetricMaxRewrittenBytes is the longest metric query sent to the metric store, with
	// the conditions of the server. Zero means metricqueryservice.DefaultMaxRewrittenBytes. Each
	// series selector of a query by session ids holds about 37 bytes per session, so it has to
	// hold SessionMetricMaxSessions of them per selector, and the metric store has to take a
	// query of this length (-search.maxQueryLen of VictoriaMetrics).
	SessionMetricMaxRewrittenBytes int
	// LogIngestDelay is how long a line takes to reach a log store: a session log query reads no
	// line more recent. Zero means logqueryservice.DefaultIngestDelay.
	LogIngestDelay time.Duration
	// TrustedOrigins are the origins (scheme://host[:port], no `*`, no path) of a WebUI served
	// from another host whose write requests the server accepts (BEP-1093).
	TrustedOrigins []string
	// StorageProxies names the Storage Proxies and their file token keys. Empty means the
	// issue of a file token is not implemented.
	StorageProxies vfolderservice.Config
	// PublicURL is the address the browsers and the IdPs reach the API server at, such as
	// https://api.example.com: scheme and host with no path. The addresses an administrator
	// registers at an IdP and the login check address of the apps are made from it. Empty means a
	// login method instance shows none and a browser cannot open an app of an authenticated group.
	PublicURL string
	// ExportMaxRows is the number of rows a CSV export with no limit may match; an export that
	// matches more is rejected with 400 before it sends a row. Zero means exportapi.DefaultMaxRows.
	ExportMaxRows int
	// ExportMaxConcurrent is the number of CSV exports that run at once; the next one answers 429.
	// Zero means exportapi.DefaultMaxConcurrent.
	ExportMaxConcurrent int
	// ExportMaxDuration is the time one CSV export may take. Zero means exportapi.DefaultMaxDuration.
	ExportMaxDuration time.Duration
	// MaxMetricChartsPerUser is the number of metric charts a user may have. Zero means
	// metricchartstore.DefaultMaxPerUser.
	MaxMetricChartsPerUser int
}

// Completed is the validated form of Options. Build it with Options.Complete.
type Completed struct {
	listenAddr        string
	postgres          db.Config
	shutdownTimeout   time.Duration
	readHeaderTimeout time.Duration
	nodeWait          time.Duration
	wakeupInterval    time.Duration
	extReloadInterval time.Duration
	authenticator     middleware.Authenticator
	lastUsedInterval  time.Duration
	origin            *http.CrossOriginProtection
	secrets           *secret.Pool
	metricBootstrap   *datasource.Bootstrap
	metricTargets     metrictargetsrest.Options
	storageProxies    *vfolderservice.Registry
	publicURL         string
	// sessionMetricMaxSessions is Options.SessionMetricMaxSessions.
	sessionMetricMaxSessions       int
	sessionMetricMaxRewrittenBytes int
	export                         *exportapi.Exporter
	maxMetricCharts                int
	logIngestDelay                 time.Duration
	// webOrigins and webDefault are the addresses a login returns to.
	webOrigins []string
	webDefault string
}

// Complete fills the defaults and validates the options.
func (o Options) Complete() (Completed, error) {
	if o.ListenAddr == "" {
		o.ListenAddr = defaultListenAddr
	}
	if _, _, err := net.SplitHostPort(o.ListenAddr); err != nil {
		return Completed{}, fmt.Errorf("listen addr %q: %w", o.ListenAddr, err)
	}
	if o.ShutdownTimeout < 0 {
		return Completed{}, fmt.Errorf("shutdown timeout must not be negative: %s", o.ShutdownTimeout)
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	if o.ReadHeaderTimeout < 0 {
		return Completed{}, fmt.Errorf("read header timeout must not be negative: %s", o.ReadHeaderTimeout)
	}
	if o.ReadHeaderTimeout == 0 {
		o.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	if o.SessionMetricMaxSessions < 0 {
		return Completed{}, fmt.Errorf("session metric max sessions must not be negative: %d", o.SessionMetricMaxSessions)
	}
	if o.SessionMetricMaxRewrittenBytes < 0 {
		return Completed{}, fmt.Errorf("session metric max rewritten bytes must not be negative: %d", o.SessionMetricMaxRewrittenBytes)
	}
	if o.LogIngestDelay < 0 {
		return Completed{}, fmt.Errorf("log ingest delay must not be negative: %s", o.LogIngestDelay)
	}
	if o.NodeWait < 0 {
		return Completed{}, fmt.Errorf("node wait must not be negative: %s", o.NodeWait)
	}
	if o.NodeWait > maxNodeWait {
		return Completed{}, fmt.Errorf("node wait must not exceed %s: %s", maxNodeWait, o.NodeWait)
	}
	if o.WakeupInterval < 0 {
		return Completed{}, fmt.Errorf("wakeup interval must not be negative: %s", o.WakeupInterval)
	}
	if o.EntityExtensionReloadInterval < 0 {
		return Completed{}, fmt.Errorf("entity extension reload interval must not be negative: %s", o.EntityExtensionReloadInterval)
	}
	if o.LastUsedInterval < 0 {
		return Completed{}, fmt.Errorf("last used interval must not be negative: %s", o.LastUsedInterval)
	}
	if o.LastUsedInterval == 0 {
		o.LastUsedInterval = defaultLastUsedInterval
	}
	if o.NodeWait == 0 {
		o.NodeWait = resolver.DefaultNodeWait
	}
	if o.MaxMetricChartsPerUser < 0 {
		return Completed{}, fmt.Errorf("max metric charts per user must not be negative: %d", o.MaxMetricChartsPerUser)
	}
	if o.AgentMetricPort < 0 || o.AgentMetricPort > math.MaxUint16 {
		return Completed{}, fmt.Errorf("agent metric port must be a port number: %d", o.AgentMetricPort)
	}
	if o.AgentMetricPort == 0 {
		o.AgentMetricPort = defaultAgentMetricPort
	}
	metricToken, err := readMetricTargetToken(o.MetricTargetTokenFile)
	if err != nil {
		return Completed{}, err
	}
	var metricBootstrap *datasource.Bootstrap
	if o.MetricStoreURL != "" {
		b, err := datasourceprometheus.Bootstrap(o.MetricStoreURL)
		if err != nil {
			return Completed{}, err
		}
		metricBootstrap = &b
	}
	origin, err := middleware.TrustedOrigins(o.TrustedOrigins)
	if err != nil {
		return Completed{}, err
	}
	proxies, err := vfolderservice.NewRegistry(o.StorageProxies)
	if err != nil {
		return Completed{}, err
	}
	publicURL, err := checkPublicURL(o.PublicURL)
	if err != nil {
		return Completed{}, err
	}
	pg, err := o.Postgres.Complete()
	if err != nil {
		return Completed{}, err
	}
	exporter, err := exportapi.New(exportapi.Options{MaxRows: o.ExportMaxRows, MaxConcurrent: o.ExportMaxConcurrent, MaxDuration: o.ExportMaxDuration})
	if err != nil {
		return Completed{}, err
	}
	secrets, err := o.SecretEncryption.Pool()
	if err != nil {
		return Completed{}, err
	}
	return Completed{
		listenAddr:                     o.ListenAddr,
		postgres:                       pg,
		shutdownTimeout:                o.ShutdownTimeout,
		readHeaderTimeout:              o.ReadHeaderTimeout,
		nodeWait:                       o.NodeWait,
		wakeupInterval:                 o.WakeupInterval,
		extReloadInterval:              o.EntityExtensionReloadInterval,
		authenticator:                  o.Authenticator,
		lastUsedInterval:               o.LastUsedInterval,
		origin:                         origin,
		secrets:                        secrets,
		maxMetricCharts:                o.MaxMetricChartsPerUser,
		metricBootstrap:                metricBootstrap,
		metricTargets:                  metrictargetsrest.Options{Token: metricToken, MetricPort: o.AgentMetricPort},
		sessionMetricMaxSessions:       o.SessionMetricMaxSessions,
		sessionMetricMaxRewrittenBytes: o.SessionMetricMaxRewrittenBytes,
		logIngestDelay:                 o.LogIngestDelay,
		storageProxies:                 proxies,
		publicURL:                      publicURL,
		export:                         exporter,
		webOrigins:                     webOrigins(publicURL, o.TrustedOrigins),
		webDefault:                     webDefault(o.TrustedOrigins),
	}, nil
}

// webOrigins are the origins a login may return to: the public address of the API server, which
// serves the WebUI when no other host does, and the trusted origins.
func webOrigins(publicURL string, trusted []string) []string {
	var out []string
	if publicURL != "" {
		out = append(out, publicURL)
	}
	return append(out, trusted...)
}

// webDefault is the address a login returns to when the request names none: the first trusted
// origin, where the WebUI is served from another host, else the root of the API server's host.
func webDefault(trusted []string) string {
	if len(trusted) == 0 {
		return ""
	}
	return trusted[0] + "/"
}

// Server is the manager: the connection pools and an HTTP server.
type Server struct {
	pools     *db.Pools
	postgres  db.Config
	positions *writepos.Recorder
	// wakeupInterval is the collecting interval of the wake-up notification.
	wakeupInterval time.Duration
	// extReloadInterval is the period of the reload of the entity extension states.
	extReloadInterval time.Duration
	// wakeup sends the wake-up notification after a commit; Start builds it and runs it in
	// the group.
	wakeup *wakeup.Notifier
	// entityExtNotifier and entityExtListener keep the entity extension states of the API
	// servers in step; Start builds them and runs them in the group.
	entityExtNotifier *wakeup.Notifier
	entityExtListener *entityextstore.Listener
	// reader reads the write positions for the middleware; nil without a standby.
	reader  middleware.PositionReader
	gate    *rbacstore.Gate
	stores  stores
	handler http.Handler
	auth    middleware.Authenticator
	// lastUsedInterval is the shortest time between two records of the last use of a user token.
	lastUsedInterval time.Duration
	// origin is the cross-origin protection of the write requests.
	origin *http.CrossOriginProtection
	// nodeWait is the wait of the GraphQL node loaders.
	nodeWait time.Duration
	// secrets encrypts and decrypts the secret columns of the stores.
	secrets *secret.Pool
	// metricBootstrap is the data source of -metric-store-url, nil with none.
	metricBootstrap *datasource.Bootstrap
	// metricTargets is the token and the port of the metric targets.
	metricTargets metrictargetsrest.Options
	// sessionMetricMaxSessions is Options.SessionMetricMaxSessions.
	sessionMetricMaxSessions       int
	sessionMetricMaxRewrittenBytes int
	// registry calls the container registries.
	registry registryclient.Client
	http     *http.Server
	addr     string
	// storageProxies are the Storage Proxies a file token is issued for.
	storageProxies *vfolderservice.Registry
	// publicURL is the public address of the API server, empty when not configured.
	publicURL string
	// export holds the limits of the CSV exports.
	export *exportapi.Exporter
	// maxMetricCharts is the limit of the metric charts of a user.
	maxMetricCharts int
	// logIngestDelay is Options.LogIngestDelay.
	logIngestDelay time.Duration
	// webOrigins and webDefault are the addresses a login returns to.
	webOrigins []string
	webDefault string

	mu      sync.Mutex
	ln      net.Listener
	group   *routine.Group
	started bool
	stopped bool
}

// New opens the connection pools. It reads nothing from the database and builds no
// handler: Start builds the gate, the stores, the handlers and the router, in this order.
func New(ctx context.Context, c Completed) (*Server, error) {
	pools, err := db.OpenPools(ctx, c.postgres)
	if err != nil {
		return nil, err
	}
	writePositions := writepos.New()
	return &Server{
		pools:                          pools,
		postgres:                       c.postgres,
		positions:                      writePositions,
		wakeupInterval:                 c.wakeupInterval,
		extReloadInterval:              c.extReloadInterval,
		reader:                         newPositionReader(pools, writePositions),
		auth:                           c.authenticator,
		lastUsedInterval:               c.lastUsedInterval,
		origin:                         c.origin,
		nodeWait:                       c.nodeWait,
		secrets:                        c.secrets,
		metricBootstrap:                c.metricBootstrap,
		metricTargets:                  c.metricTargets,
		sessionMetricMaxSessions:       c.sessionMetricMaxSessions,
		sessionMetricMaxRewrittenBytes: c.sessionMetricMaxRewrittenBytes,
		logIngestDelay:                 c.logIngestDelay,
		registry:                       containerregistryservice.New(containerregistryservice.Options{}),
		storageProxies:                 c.storageProxies,
		publicURL:                      c.publicURL,
		export:                         c.export,
		maxMetricCharts:                c.maxMetricCharts,
		webOrigins:                     c.webOrigins,
		webDefault:                     c.webDefault,
		http:                           &http.Server{ReadHeaderTimeout: c.readHeaderTimeout},
		addr:                           c.listenAddr,
	}, nil
}

// Handler returns the HTTP handler, for an integration test that uses httptest. It is nil
// before Start: no handler exists before the stores do.
func (s *Server) Handler() http.Handler {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handler
}

// Addr returns the address the server listens on. It is nil before Start.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

// Start reads the id of the global singleton, builds the gate and the stores, then the REST
// handlers, the GraphQL resolvers and the router that hold them, begins to listen and
// returns once the server accepts connections. It fails when the singleton or its node
// does not exist.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return errors.New("manager server is already started or stopped")
	}
	singletons, err := rbacstore.LoadSingletons(ctx, s.pools.Primary())
	if err != nil {
		return fmt.Errorf("load the global singletons: %w", err)
	}
	s.gate = rbacstore.NewGate(rbacstore.NewReader(), singletons)
	s.wakeup, err = wakeup.New(s.pools.Primary(), wakeup.Options{Interval: s.wakeupInterval})
	if err != nil {
		return fmt.Errorf("build the wake-up notifier: %w", err)
	}
	s.entityExtNotifier, err = entityextstore.NewNotifier(s.pools.Primary(), s.wakeupInterval)
	if err != nil {
		return fmt.Errorf("build the entity extension notifier: %w", err)
	}
	regs, err := newRegistries()
	if err != nil {
		return fmt.Errorf("build the entity extension registries: %w", err)
	}
	recorder, err := newAuditRecorder()
	if err != nil {
		return fmt.Errorf("build the audit recorder: %w", err)
	}
	env := pipeline.Env{Pools: s.pools, Gate: s.gate, Audit: recorder, Positions: s.positions}
	err = ensureMetricSource(ctx, metricSourceDeps{
		store:     datasourcestore.Deps{Pipeline: env, Graph: graph.New(), Secrets: s.secrets},
		bootstrap: s.metricBootstrap,
	})
	if err != nil {
		return fmt.Errorf("build the metric data source: %w", err)
	}
	s.stores, err = newStores(storeDeps{
		env: env, wake: s.wakeup,
		registries: regs.switchables(), entityExtNotifier: s.entityExtNotifier,
		secrets:                        s.secrets,
		metricTargets:                  s.metricTargets,
		storageProxies:                 s.storageProxies,
		sessionMetricMaxSessions:       s.sessionMetricMaxSessions,
		sessionMetricMaxRewrittenBytes: s.sessionMetricMaxRewrittenBytes,
		logIngestDelay:                 s.logIngestDelay,
		registry:                       s.registry,
		publicURL:                      s.publicURL,
		export:                         s.export,
		maxMetricCharts:                s.maxMetricCharts,
		webOrigins:                     s.webOrigins,
		webDefault:                     s.webDefault,
	})
	if err != nil {
		return fmt.Errorf("build the stores: %w", err)
	}
	if err := s.stores.entityExt.Reload(ctx); err != nil {
		return fmt.Errorf("load the entity extension states: %w", err)
	}
	s.entityExtListener, err = entityextstore.NewListener(s.stores.entityExt, s.postgres, entityextstore.ListenerOptions{ReloadInterval: s.extReloadInterval})
	if err != nil {
		return fmt.Errorf("build the entity extension listener: %w", err)
	}
	auth := s.auth
	if auth == nil {
		auth, err = s.stores.authenticator(time.Now, s.lastUsedInterval)
		if err != nil {
			return fmt.Errorf("build the authenticator: %w", err)
		}
	}
	users, err := s.stores.actAsUsers()
	if err != nil {
		return fmt.Errorf("build the act-as users: %w", err)
	}
	s.handler, err = newHandler(s.stores, auth, serving{positions: s.reader, origin: s.origin, users: users}, resolver.Options{NodeWait: s.nodeWait})
	if err != nil {
		return fmt.Errorf("build the handler: %w", err)
	}
	s.http.Handler = s.handler
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	group, groupCtx := routine.NewGroup(context.WithoutCancel(ctx))
	s.http.BaseContext = func(net.Listener) context.Context { return groupCtx }
	s.ln = ln
	s.group = group
	s.started = true
	group.Go(httpServer{s: s})
	group.Go(standbyProbe{pools: s.pools})
	group.Go(wakeupSender{notifier: s.wakeup})
	group.Go(entityExtNotifier{notifier: s.entityExtNotifier})
	group.Go(entityExtListener{listener: s.entityExtListener})
	return nil
}

// httpServer serves until Stop shuts the server down.
type httpServer struct{ s *Server }

func (httpServer) Name() string { return "http-server" }

func (h httpServer) Run(context.Context) error {
	if err := h.s.http.Serve(h.s.ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// standbyProbe watches the standby pool.
type standbyProbe struct{ pools *db.Pools }

func (standbyProbe) Name() string { return "standby-probe" }

func (p standbyProbe) Run(ctx context.Context) error { return p.pools.Watch(ctx) }

// wakeupSender sends the wake-up notifications after the commits.
type wakeupSender struct{ notifier *wakeup.Notifier }

func (wakeupSender) Name() string { return "wakeup" }

func (w wakeupSender) Run(ctx context.Context) error { return w.notifier.Run(ctx) }

type entityExtNotifier struct{ notifier *wakeup.Notifier }

func (entityExtNotifier) Name() string { return "entity-extension-notifier" }

func (n entityExtNotifier) Run(ctx context.Context) error { return n.notifier.Run(ctx) }

type entityExtListener struct{ listener *entityextstore.Listener }

func (entityExtListener) Name() string { return "entity-extension-listener" }

func (l entityExtListener) Run(ctx context.Context) error { return l.listener.Run(ctx) }

// Stop stops accepting requests, waits for the running ones until ctx ends, and
// closes the pools. A request still running when ctx ends is cut off.
func (s *Server) Stop(ctx context.Context) error {
	group, already := s.markStopped()
	if already {
		return nil
	}

	var errs []error
	if group != nil {
		if err := s.http.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown http server: %w", err))
			if err := s.http.Close(); err != nil {
				errs = append(errs, fmt.Errorf("close http server: %w", err))
			}
		}
		group.Stop()
		if err := group.Wait(); err != nil {
			errs = append(errs, err)
		}
	}
	s.pools.Close()
	return errors.Join(errs...)
}

// markStopped records the stop and returns the group of the server, nil when Start did
// not run. already is true when Stop ran before.
func (s *Server) markStopped() (group *routine.Group, already bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, true
	}
	s.stopped = true
	return s.group, false
}
