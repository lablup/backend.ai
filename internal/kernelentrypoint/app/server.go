package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// The limits of a connection, so that a client that sends nothing is closed.
const (
	headerTimeout = 5 * time.Second
	readTimeout   = 10 * time.Second
	maxHeader     = 16 * 1024
)

// appServer serves the app requests on the socket.
type appServer struct {
	ln  net.Listener
	srv *http.Server
	// outputs runs next to the server.
	outputs outputs
}

// appServer opens the app socket with the apps of the image and the built-in apps next to this
// binary.
func (r resident) appServer() (appServer, error) {
	self, err := os.Executable()
	if err != nil {
		return appServer{}, fmt.Errorf("find the entrypoint: %w", err)
	}
	ln, err := listenSocket(r.socket)
	if err != nil {
		return appServer{}, err
	}
	builtin := builtinApps{dir: filepath.Dir(self), home: r.home}
	m := newApps(r.cfg, r.sup, newImageApps(r.cfg, builtin))
	m.home = r.home
	return newAppServer(ln, m), nil
}

// listenSocket listens on path, in place of what an earlier run left there.
func listenSocket(path string) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("remove the old socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen on the socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		defer func() { _ = ln.Close() }()
		return nil, fmt.Errorf("set the mode of the socket: %w", err)
	}
	return ln, nil
}

func newAppServer(ln net.Listener, m *apps) appServer {
	h := appHandler{apps: m}
	mux := http.NewServeMux()
	mux.HandleFunc(kernelentrypoint.RouteListApps, h.list)
	mux.HandleFunc(kernelentrypoint.RouteStartApp, h.start)
	mux.HandleFunc(kernelentrypoint.RouteStopApp, h.stop)
	return appServer{ln: ln, outputs: m.outputs, srv: &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: headerTimeout,
		ReadTimeout:       readTimeout,
		MaxHeaderBytes:    maxHeader,
		// Its messages may quote a request.
		ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError),
	}}
}

func (appServer) Name() string { return "app server" }

func (s appServer) Run(ctx context.Context) error {
	stop := context.AfterFunc(ctx, s.close)
	defer stop()
	if err := s.srv.Serve(s.ln); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// close ends Serve and the connections.
func (s appServer) close() {
	defer func() { _ = s.srv.Close() }()
}

type appHandler struct{ apps *apps }

func (h appHandler) list(w http.ResponseWriter, _ *http.Request) {
	answer(w, kernelentrypoint.Result{Success: true, Apps: h.apps.list()})
}

// start runs the start with no context of the request: others may wait for its result.
func (h appHandler) start(w http.ResponseWriter, r *http.Request) {
	var req kernelentrypoint.StartAppRequest
	body := http.MaxBytesReader(w, r.Body, kernelentrypoint.MaxAppRequestBytes)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		// The error of the decoder may quote the request.
		answer(w, kernelentrypoint.Result{Reason: "the request is too large or is not a request to start an app"})
		return
	}
	answer(w, resultOf(h.apps.start(r.PathValue("name"), req)))
}

func (h appHandler) stop(w http.ResponseWriter, r *http.Request) {
	answer(w, resultOf(h.apps.stop(r.PathValue("name"))))
}

// resultOf is the answer of a request. The errors of the apps hold no value of a request.
func resultOf(err error) kernelentrypoint.Result {
	if err != nil {
		return kernelentrypoint.Result{Reason: err.Error()}
	}
	return kernelentrypoint.Result{Success: true}
}

func answer(w http.ResponseWriter, result kernelentrypoint.Result) {
	w.Header().Set("Content-Type", "application/json")
	// A client that left gets no answer.
	_ = json.NewEncoder(w).Encode(result)
}
