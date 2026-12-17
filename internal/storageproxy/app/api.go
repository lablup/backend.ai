package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/storageproxy/server"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	defaultListenAddr        = "127.0.0.1:6022"
	defaultReadHeaderTimeout = 10 * time.Second
	defaultShutdownTimeout   = 30 * time.Second
)

// APIOptions are the settings of the Storage Proxy api. Complete fills the defaults and checks them.
type APIOptions struct {
	StorageProxyID uuid.UUID
	Volumes        []volume.Location
	// Token is the component token of the Manager worker.
	Token string
	// Files are the limits of a request file.
	Files storageproxy.Options
	// ListenAddr is the address of the HTTP server. Empty means 127.0.0.1:6022.
	ListenAddr string
	// ShutdownTimeout is how long the server waits for the open requests after the stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout limits reading a request header. Zero means 10s.
	ReadHeaderTimeout time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

// Complete fills the defaults and checks the options.
func (o APIOptions) Complete() (APIOptions, error) {
	if o.ListenAddr == "" {
		o.ListenAddr = defaultListenAddr
	}
	if _, _, err := net.SplitHostPort(o.ListenAddr); err != nil {
		return o, fmt.Errorf("listen addr %q: %w", o.ListenAddr, err)
	}
	if o.ShutdownTimeout < 0 || o.ReadHeaderTimeout < 0 {
		return o, fmt.Errorf("a timeout must not be negative")
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	if o.ReadHeaderTimeout == 0 {
		o.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	return o, nil
}

// API is the Storage Proxy api: the handler and the HTTP server.
type API struct {
	handler         *server.Handler
	listenAddr      string
	shutdownTimeout time.Duration
	readHeader      time.Duration
}

// NewAPI checks the options and builds the handler.
func NewAPI(o APIOptions) (*API, error) {
	o, err := o.Complete()
	if err != nil {
		return nil, err
	}
	h, err := server.New(server.Options{
		StorageProxyID: o.StorageProxyID, Volumes: o.Volumes, Token: o.Token, Files: o.Files, Now: o.Now,
	})
	if err != nil {
		return nil, err
	}
	return &API{handler: h, listenAddr: o.ListenAddr, shutdownTimeout: o.ShutdownTimeout, readHeader: o.ReadHeaderTimeout}, nil
}

// Handler returns the HTTP handler of the server.
func (a *API) Handler() http.Handler { return a.handler.Routes() }

// ListenAddr is the address Main listens on.
func (a *API) ListenAddr() string { return a.listenAddr }

// ShutdownTimeout is how long the server waits for the open requests after the stop.
func (a *API) ShutdownTimeout() time.Duration { return a.shutdownTimeout }

// Serve serves on ln until ctx ends, then shuts the server down within the shutdown timeout.
func (a *API) Serve(ctx context.Context, ln net.Listener) error {
	g, _ := routine.NewGroup(ctx)
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: a.readHeader}
	g.Go(serveRoutine{srv: srv, ln: ln})
	g.Go(shutdownRoutine{srv: srv, timeout: a.shutdownTimeout})
	return g.Wait()
}

// serveRoutine calls Serve of the server. It ends with the server, so the group ends with it.
type serveRoutine struct {
	srv *http.Server
	ln  net.Listener
}

func (serveRoutine) Name() string { return "storage-proxy-api-serve" }

func (s serveRoutine) Run(context.Context) error {
	if err := s.srv.Serve(s.ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// shutdownRoutine shuts the server down when the group ends.
type shutdownRoutine struct {
	srv     *http.Server
	timeout time.Duration
}

func (shutdownRoutine) Name() string { return "storage-proxy-api-shutdown" }

func (s shutdownRoutine) Run(ctx context.Context) error {
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
	defer cancel()
	return s.srv.Shutdown(stop)
}
