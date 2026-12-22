package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/storageproxy/clientserver"
	"github.com/lablup/backend.ai/internal/storageproxy/server"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	defaultListenAddr        = "127.0.0.1:6022"
	defaultClientListenAddr  = "127.0.0.1:6021"
	defaultReadHeaderTimeout = 10 * time.Second
	defaultShutdownTimeout   = 30 * time.Second
	defaultClientIdleTimeout = 2 * time.Minute
	defaultHeartbeatPoll     = time.Second
	minHeartbeatPoll         = 100 * time.Millisecond
)

// APIOptions are the settings of the Storage Proxy api. Complete fills the defaults and checks them.
type APIOptions struct {
	StorageProxyID uuid.UUID
	Volumes        []volume.Location
	// Token is the component token of the Manager worker.
	Token string
	// Files are the limits of a request file.
	Files storageproxy.Options
	// ListenAddr is the address of the HTTP server of the Manager worker. Empty means 127.0.0.1:6022.
	ListenAddr string
	// ClientListenAddr is the address of the HTTP server of the clients. Empty means 127.0.0.1:6021.
	ClientListenAddr string
	// ClientKeys, DataGID, AllowedOrigins and MaxListEntries are the settings of clientserver.Options.
	ClientKeys     vfolder.FileTokenKeys
	DataGID        *int
	AllowedOrigins []string
	MaxListEntries int
	// ClientBodyReadTimeout and ClientResponseWriteTimeout are BodyReadTimeout and
	// ResponseWriteTimeout of clientserver.Options.
	ClientBodyReadTimeout      time.Duration
	ClientResponseWriteTimeout time.Duration
	// ClientTransferIdleTimeout is TransferIdleTimeout of clientserver.Options.
	ClientTransferIdleTimeout time.Duration
	// ClientMaxUploadSize is MaxUploadSize of clientserver.Options.
	ClientMaxUploadSize int64
	// ClientIdleTimeout is how long a connection of a client waits for its next request. Zero means 2m.
	ClientIdleTimeout time.Duration
	// ShutdownTimeout is how long the server waits for the open requests after the stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout limits reading a request header. Zero means 10s.
	ReadHeaderTimeout time.Duration
	// HeartbeatPoll is the time between two reads of a heartbeat file, at least 100ms. Zero means 1s.
	HeartbeatPoll time.Duration
	// IndexSettle, IndexMaxAge and MaxListBody are the settings of the same names of server.Options.
	IndexSettle time.Duration
	IndexMaxAge time.Duration
	MaxListBody int
	// MaxReadFile is the setting of the same name of server.Options.
	MaxReadFile int
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Complete fills the defaults and checks the options.
func (o APIOptions) Complete() (APIOptions, error) {
	if o.ListenAddr == "" {
		o.ListenAddr = defaultListenAddr
	}
	if _, _, err := net.SplitHostPort(o.ListenAddr); err != nil {
		return o, fmt.Errorf("listen addr %q: %w", o.ListenAddr, err)
	}
	if o.ClientListenAddr == "" {
		o.ClientListenAddr = defaultClientListenAddr
	}
	if _, _, err := net.SplitHostPort(o.ClientListenAddr); err != nil {
		return o, fmt.Errorf("client listen addr %q: %w", o.ClientListenAddr, err)
	}
	if err := sameRoot(o.Volumes); err != nil {
		return o, err
	}
	if o.ClientIdleTimeout == 0 {
		o.ClientIdleTimeout = defaultClientIdleTimeout
	}
	if o.ShutdownTimeout < 0 || o.ReadHeaderTimeout < 0 || o.ClientIdleTimeout < 0 {
		return o, fmt.Errorf("a timeout must not be negative")
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	if o.HeartbeatPoll == 0 {
		o.HeartbeatPoll = defaultHeartbeatPoll
	}
	if o.HeartbeatPoll < minHeartbeatPoll {
		return o, fmt.Errorf("heartbeat poll must be at least %s: %s", minHeartbeatPoll, o.HeartbeatPoll)
	}
	if o.ReadHeaderTimeout == 0 {
		o.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	return o, nil
}

// API is the Storage Proxy api: the handlers and the HTTP servers of the Manager worker and of the
// clients.
type API struct {
	handler         *server.Handler
	client          *clientserver.Handler
	listenAddr      string
	clientAddr      string
	clientIdle      time.Duration
	shutdownTimeout time.Duration
	readHeader      time.Duration
	poll            time.Duration
}

// NewAPI checks the options and builds the handler.
func NewAPI(o APIOptions) (*API, error) {
	o, err := o.Complete()
	if err != nil {
		return nil, err
	}
	h, err := server.New(server.Options{
		StorageProxyID: o.StorageProxyID, Volumes: o.Volumes, Token: o.Token, Files: o.Files,
		IndexSettle: o.IndexSettle, IndexMaxAge: o.IndexMaxAge, MaxListBody: o.MaxListBody, MaxReadFile: o.MaxReadFile, Now: o.Now, Log: o.Log,
	})
	if err != nil {
		return nil, err
	}
	client, err := clientserver.New(clientserver.Options{
		Volumes: o.Volumes, Keys: o.ClientKeys, DataGID: o.DataGID, AllowedOrigins: o.AllowedOrigins,
		MaxListEntries: o.MaxListEntries, BodyReadTimeout: o.ClientBodyReadTimeout,
		ResponseWriteTimeout: o.ClientResponseWriteTimeout, TransferIdleTimeout: o.ClientTransferIdleTimeout,
		MaxUploadSize: o.ClientMaxUploadSize, Now: o.Now,
	})
	if err != nil {
		return nil, err
	}
	return &API{handler: h, client: client, clientIdle: o.ClientIdleTimeout, clientAddr: o.ClientListenAddr, listenAddr: o.ListenAddr, shutdownTimeout: o.ShutdownTimeout, readHeader: o.ReadHeaderTimeout, poll: o.HeartbeatPoll}, nil
}

// Handler returns the HTTP handler of the server of the Manager worker.
func (a *API) Handler() http.Handler { return a.handler.Routes() }

// ClientHandler returns the HTTP handler of the server of the clients.
func (a *API) ClientHandler() http.Handler { return a.client.Routes() }

// ListenAddr is the address Main listens on for the Manager worker.
func (a *API) ListenAddr() string { return a.listenAddr }

// ClientListenAddr is the address Main listens on for the clients.
func (a *API) ClientListenAddr() string { return a.clientAddr }

// ShutdownTimeout is how long the server waits for the open requests after the stop.
func (a *API) ShutdownTimeout() time.Duration { return a.shutdownTimeout }

// Listeners are the listeners of the two servers.
type Listeners struct {
	Worker net.Listener
	Client net.Listener
}

// Serve serves on the listeners until ctx ends, then shuts the servers down within the shutdown
// timeout.
func (a *API) Serve(ctx context.Context, ln Listeners) error {
	g, group := routine.NewGroup(ctx)
	for _, name := range a.handler.Volumes() {
		g.Go(beatRoutine{h: a.handler, volume: name, poll: a.poll})
	}
	for _, s := range []serving{
		{name: "storage-proxy-api", handler: a.Handler(), ln: ln.Worker},
		{name: "storage-proxy-client-api", handler: a.ClientHandler(), ln: ln.Client, idle: a.clientIdle, cancelOnStop: true},
	} {
		// No ReadTimeout or WriteTimeout: a transfer takes as long as its file.
		srv := &http.Server{Handler: s.handler, ReadHeaderTimeout: a.readHeader, IdleTimeout: s.idle}
		if s.cancelOnStop {
			srv.BaseContext = func(net.Listener) context.Context { return group }
		}
		g.Go(serveRoutine{name: s.name, srv: srv, ln: s.ln})
		g.Go(shutdownRoutine{name: s.name, srv: srv, timeout: a.shutdownTimeout})
	}
	return wait(group, g, a.shutdownTimeout)
}

// serving is one of the servers of Serve.
type serving struct {
	name    string
	handler http.Handler
	ln      net.Listener
	// idle is the IdleTimeout of the server. Zero means a connection waits with no limit, since the
	// server has no ReadTimeout.
	idle time.Duration
	// cancelOnStop ends the context of an open request when the stop begins, so a long deletion
	// does not outlast the shutdown.
	cancelOnStop bool
}

// RefreshHeartbeats reads the heartbeat file of every volume once. Serve does it on a timer.
func (a *API) RefreshHeartbeats() {
	for _, name := range a.handler.Volumes() {
		a.handler.RefreshHeartbeat(name)
	}
}

// beatRoutine reads the heartbeat file of one volume on a timer, so a volume that hangs holds its
// own routine and the responses never wait for a file.
type beatRoutine struct {
	h      *server.Handler
	volume string
	poll   time.Duration
}

func (b beatRoutine) Name() string { return "storage-proxy-api-heartbeat-" + b.volume }

func (b beatRoutine) Run(ctx context.Context) error {
	t := time.NewTicker(b.poll)
	defer t.Stop()
	for {
		b.h.RefreshHeartbeat(b.volume)
		select {
		case <-t.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// serveRoutine calls Serve of the server. It ends with the server, so the group ends with it.
type serveRoutine struct {
	name string
	srv  *http.Server
	ln   net.Listener
}

func (s serveRoutine) Name() string { return s.name + "-serve" }

func (s serveRoutine) Run(context.Context) error {
	if err := s.srv.Serve(s.ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// shutdownRoutine shuts the server down when the group ends.
type shutdownRoutine struct {
	name    string
	srv     *http.Server
	timeout time.Duration
}

func (s shutdownRoutine) Name() string { return s.name + "-shutdown" }

func (s shutdownRoutine) Run(ctx context.Context) error {
	<-ctx.Done()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
	defer cancel()
	return s.srv.Shutdown(stop)
}
