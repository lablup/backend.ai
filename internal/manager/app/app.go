package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/routine"
	entityextstore "github.com/lablup/backend.ai/internal/store/api/entityext"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const (
	defaultListenAddr        = "127.0.0.1:8091"
	defaultShutdownTimeout   = 30 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
	maxNodeWait              = 100 * time.Millisecond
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
	// Authenticator identifies the caller of an /api request. Nil rejects every
	// /api request with 401.
	Authenticator middleware.Authenticator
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
	if o.NodeWait == 0 {
		o.NodeWait = resolver.DefaultNodeWait
	}
	pg, err := o.Postgres.Complete()
	if err != nil {
		return Completed{}, err
	}
	return Completed{
		listenAddr:        o.ListenAddr,
		postgres:          pg,
		shutdownTimeout:   o.ShutdownTimeout,
		readHeaderTimeout: o.ReadHeaderTimeout,
		nodeWait:          o.NodeWait,
		wakeupInterval:    o.WakeupInterval,
		extReloadInterval: o.EntityExtensionReloadInterval,
		authenticator:     o.Authenticator,
	}, nil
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
	// nodeWait is the wait of the GraphQL node loaders.
	nodeWait time.Duration
	http     *http.Server
	addr     string

	mu      sync.Mutex
	ln      net.Listener
	group   *routine.Group
	cancel  context.CancelFunc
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
		pools:             pools,
		postgres:          c.postgres,
		positions:         writePositions,
		wakeupInterval:    c.wakeupInterval,
		extReloadInterval: c.extReloadInterval,
		reader:            newPositionReader(pools, writePositions),
		auth:              c.authenticator,
		nodeWait:          c.nodeWait,
		http:              &http.Server{ReadHeaderTimeout: c.readHeaderTimeout},
		addr:              c.listenAddr,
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
	s.stores, err = newStores(storeDeps{
		pools: s.pools, gate: s.gate, positions: s.positions, wake: s.wakeup,
		registries: regs.switchables(), entityExtNotifier: s.entityExtNotifier,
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
	s.handler, err = newHandler(s.stores, s.auth, s.reader, resolver.Options{NodeWait: s.nodeWait})
	if err != nil {
		return fmt.Errorf("build the handler: %w", err)
	}
	s.http.Handler = s.handler
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	groupBase, cancel := context.WithCancel(context.WithoutCancel(ctx))
	group, groupCtx := routine.NewGroup(groupBase)
	s.http.BaseContext = func(net.Listener) context.Context { return groupCtx }
	s.ln = ln
	s.group = group
	s.cancel = cancel
	s.started = true
	group.Go("http-server", s.serve)
	group.Go("standby-probe", s.pools.Watch)
	group.Go("wakeup", s.wakeup.Run)
	group.Go("entity-extension-notifier", s.entityExtNotifier.Run)
	group.Go("entity-extension-listener", s.entityExtListener.Run)
	return nil
}

// serve serves until Stop shuts the server down.
func (s *Server) serve(context.Context) error {
	if err := s.http.Serve(s.ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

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
		s.cancel()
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
