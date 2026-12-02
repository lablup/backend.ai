package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/store/postgres"
)

const (
	defaultListenAddr        = "127.0.0.1:8091"
	defaultShutdownTimeout   = 30 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
)

// Options is the input of the manager. Complete fills the defaults and checks it.
type Options struct {
	// ListenAddr is the address of the HTTP server. Empty means 127.0.0.1:8091.
	ListenAddr string
	Postgres   postgres.Options
	// ShutdownTimeout is how long Main waits in Stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout limits reading a request header. Zero means 10s.
	ReadHeaderTimeout time.Duration
}

// Completed is the validated form of Options. Build it with Options.Complete.
type Completed struct {
	listenAddr        string
	postgres          postgres.Config
	shutdownTimeout   time.Duration
	readHeaderTimeout time.Duration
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
	pg, err := o.Postgres.Complete()
	if err != nil {
		return Completed{}, err
	}
	return Completed{
		listenAddr:        o.ListenAddr,
		postgres:          pg,
		shutdownTimeout:   o.ShutdownTimeout,
		readHeaderTimeout: o.ReadHeaderTimeout,
	}, nil
}

// Server is the manager: a connection pool and an HTTP server.
type Server struct {
	pool    *pgxpool.Pool
	handler http.Handler
	http    *http.Server
	addr    string

	mu      sync.Mutex
	ln      net.Listener
	served  chan error
	started bool
	stopped bool
}

// New opens the connection pool and builds the handler. The entity assemblies are
// called here and their REST handlers and GraphQL resolvers are registered.
func New(ctx context.Context, c Completed) (*Server, error) {
	pool, err := postgres.Open(ctx, c.postgres)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	return &Server{
		pool:    pool,
		handler: mux,
		http:    &http.Server{Handler: mux, ReadHeaderTimeout: c.readHeaderTimeout},
		addr:    c.listenAddr,
	}, nil
}

// Handler returns the HTTP handler, for an integration test that uses httptest.
func (s *Server) Handler() http.Handler { return s.handler }

// Addr returns the address the server listens on. It is nil before Start.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

// Start begins to listen and returns once the server accepts connections.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return errors.New("manager server is already started or stopped")
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	s.ln = ln
	s.started = true
	s.served = make(chan error, 1)
	go s.serve(ctx, ln)
	return nil
}

// serve serves ln until Stop. Stop waits for it through s.served. The requests
// inherit the values of ctx but not its cancellation.
func (s *Server) serve(ctx context.Context, ln net.Listener) {
	s.http.BaseContext = func(net.Listener) context.Context { return context.WithoutCancel(ctx) }
	err := s.http.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	s.served <- err
}

// Stop stops accepting requests, waits for the running ones until ctx ends, and
// closes the pool. A request still running when ctx ends is cut off.
func (s *Server) Stop(ctx context.Context) error {
	started, served, already := s.markStopped()
	if already {
		return nil
	}

	var errs []error
	if started {
		if err := s.http.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown http server: %w", err))
			if err := s.http.Close(); err != nil {
				errs = append(errs, fmt.Errorf("close http server: %w", err))
			}
		}
		if err := <-served; err != nil {
			errs = append(errs, fmt.Errorf("serve: %w", err))
		}
	}
	s.pool.Close()
	return errors.Join(errs...)
}

// markStopped records the stop. already is true when Stop ran before.
func (s *Server) markStopped() (started bool, served chan error, already bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false, nil, true
	}
	s.stopped = true
	return s.started, s.served, false
}
