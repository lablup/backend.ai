package clientserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/storageproxy/clientfiles/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const tokenDomain errcode.ErrorDomain = "storage-proxy-token"

const (
	bearerPrefix                = "Bearer "
	defaultListEntries          = 1000
	defaultBodyReadTimeout      = 30 * time.Second
	defaultResponseWriteTimeout = 30 * time.Second
	// maxBodyBytes holds two paths of MaxPathPrefixBytes, each byte escaped in JSON.
	maxBodyBytes = 2*6*vfolder.MaxPathPrefixBytes + 1024
	// preflightMaxAge is how long, in seconds, a browser may keep the answer of a preflight.
	preflightMaxAge = "600"
)

// Options are the settings of the client listener.
type Options struct {
	// Volumes are the volumes the Storage Proxy serves.
	Volumes []volume.Location
	// Keys verify the file tokens. With no key every request is 401.
	Keys vfolder.FileTokenKeys
	// DataGID is the group of a directory a request makes. Nil leaves the group of the parent or
	// of the process.
	DataGID *int
	// AllowedOrigins are the origins that get the CORS headers, each `scheme://host[:port]`. Empty
	// means no CORS header.
	AllowedOrigins []string
	// MaxListEntries is the most entries one listing returns. Zero means 1000.
	MaxListEntries int
	// MaxOpenDirs is the most directories a recursive deletion holds open. Zero means 32.
	MaxOpenDirs int
	// BodyReadTimeout limits reading the body of a JSON request. Zero means 30s.
	BodyReadTimeout time.Duration
	// ResponseWriteTimeout limits writing the response of a JSON request, from its first byte. Zero
	// means 30s.
	ResponseWriteTimeout time.Duration
	// Now is the clock of the token expiry. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Handler implements the generated strict server interface.
type Handler struct {
	volumes      map[string]string
	keys         vfolder.FileTokenKeys
	gid          *int
	origins      []string
	listMax      int
	maxOpen      int
	readTimeout  time.Duration
	writeTimeout time.Duration
	now          func() time.Time
	log          *slog.Logger
}

// New returns the Handler. It checks the options.
func New(o Options) (*Handler, error) {
	if len(o.Keys.Keys) > 0 && o.Keys.Name == "" {
		return nil, fmt.Errorf("storage proxy client api: the keys have no proxy name")
	}
	for kid, key := range o.Keys.Keys {
		if kid == "" || len(key) < vfolder.MinFileTokenKeyBytes {
			return nil, fmt.Errorf("storage proxy client api: key %q has no kid or is shorter than %d bytes", kid, vfolder.MinFileTokenKeyBytes)
		}
	}
	for _, origin := range o.AllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Scheme+"://"+u.Host != origin {
			return nil, fmt.Errorf("storage proxy client api: origin %q is not scheme://host[:port]", origin)
		}
	}
	if o.MaxListEntries < 0 {
		return nil, fmt.Errorf("storage proxy client api: the list limit must not be negative")
	}
	if o.MaxOpenDirs < 0 || o.BodyReadTimeout < 0 || o.ResponseWriteTimeout < 0 {
		return nil, fmt.Errorf("storage proxy client api: the directory limit and the timeouts must not be negative")
	}
	if o.BodyReadTimeout == 0 {
		o.BodyReadTimeout = defaultBodyReadTimeout
	}
	if o.ResponseWriteTimeout == 0 {
		o.ResponseWriteTimeout = defaultResponseWriteTimeout
	}
	if o.MaxListEntries == 0 {
		o.MaxListEntries = defaultListEntries
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &Handler{
		volumes: map[string]string{}, keys: o.Keys, gid: o.DataGID, origins: o.AllowedOrigins, listMax: o.MaxListEntries,
		maxOpen: o.MaxOpenDirs, readTimeout: o.BodyReadTimeout, writeTimeout: o.ResponseWriteTimeout, now: o.Now, log: o.Log,
	}
	for _, v := range o.Volumes {
		h.volumes[v.Name] = v.Root
	}
	return h, nil
}

// Routes returns the handler of the server: the routes behind the request id, the log, the panic
// recovery, the response headers, the preflight and the file token check. A path the contract
// does not have is 404.
func (h *Handler) Routes() http.Handler {
	strict := gen.NewStrictHandlerWithOptions(h, []gen.StrictMiddlewareFunc{validate.New().Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	mux := http.NewServeMux()
	routes := gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{BaseRouter: mux, ErrorHandlerFunc: problem.RequestError})
	return middleware.Chain(middleware.RequestID, middleware.Log, middleware.Recover, h.headers, h.bounded, h.authenticate(mux))(routes)
}

// headers sets the response headers of every response, the CORS headers of an allowed origin, and
// answers a preflight.
func (h *Handler) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := w.Header()
		out.Set("Content-Disposition", "attachment")
		out.Set("X-Content-Type-Options", "nosniff")
		out.Set("Content-Security-Policy", "sandbox")
		out.Set("Referrer-Policy", "no-referrer")
		origin := r.Header.Get("Origin")
		allowed := origin != "" && slices.Contains(h.origins, origin)
		if len(h.origins) > 0 {
			out.Add("Vary", "Origin")
		}
		if allowed {
			out.Set("Access-Control-Allow-Origin", origin)
			out.Set("Access-Control-Expose-Headers", middleware.RequestIDHeader)
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if allowed {
				out.Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
				out.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				out.Set("Access-Control-Max-Age", preflightMaxAge)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type claimsKey struct{}

// authenticate answers 401 to a request of a route of mux without a valid file token and puts the
// claims of the token in the context. A request of no route passes on to the 404 of mux.
func (h *Handler) authenticate(mux *http.ServeMux) middleware.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, pattern := mux.Handler(r); pattern == "" {
				next.ServeHTTP(w, r)
				return
			}
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
			if !ok {
				problem.Write(w, r, unauthorized())
				return
			}
			claims, err := h.keys.Verify(token, h.now())
			if err != nil {
				problem.Write(w, r, unauthorized().Wrap(err))
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, claims)))
		})
	}
}

func unauthorized() *errcode.Error {
	return errcode.NewSystem(tokenDomain, errcode.Read, errcode.Unauthorized).WithMsg("no valid file token")
}

// jsonRoute reports whether the request is one with a JSON body and response. A route that
// transfers a file is not one: it takes as long as the file.
func jsonRoute(r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET /v1/files", "DELETE /v1/files", "POST /v1/files/mkdir", "POST /v1/files/rename":
		return true
	}
	return false
}

// bounded reads the body of a JSON request whole within the read timeout and gives the write of its
// response the write timeout. The operation itself has no deadline.
func (h *Handler) bounded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !jsonRoute(r) {
			next.ServeHTTP(w, r)
			return
		}
		conn := http.NewResponseController(w)
		out := &deadlineWriter{ResponseWriter: w, conn: conn, timeout: h.writeTimeout}
		defer out.finish()
		if r.ContentLength != 0 {
			body, err := h.readBody(w, r, conn)
			if err != nil {
				problem.Write(out, r, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.InvalidInput).
					WithMsg("the request body could not be read").Wrap(err))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(out, r)
	})
}

// readBody reads the body within the read timeout. The deadline is cleared after it, since one that
// passes during the operation would end the context of the request.
func (h *Handler) readBody(w http.ResponseWriter, r *http.Request, conn *http.ResponseController) ([]byte, error) {
	// A writer of no connection, as in a test, has no deadline.
	_ = conn.SetReadDeadline(time.Now().Add(h.readTimeout))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	_ = conn.SetReadDeadline(time.Time{})
	return body, nil
}

// deadlineWriter sets the write deadline at the first write of the response.
type deadlineWriter struct {
	http.ResponseWriter
	conn    *http.ResponseController
	timeout time.Duration
	started bool
}

func (d *deadlineWriter) start() {
	if !d.started {
		d.started = true
		_ = d.conn.SetWriteDeadline(time.Now().Add(d.timeout))
	}
}

func (d *deadlineWriter) WriteHeader(status int) {
	d.start()
	d.ResponseWriter.WriteHeader(status)
}

func (d *deadlineWriter) Write(b []byte) (int, error) {
	d.start()
	return d.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the wrapped writer.
func (d *deadlineWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }

// finish sends the response within the deadline and clears it, so the next request of the
// connection does not inherit it.
func (d *deadlineWriter) finish() {
	if d.started && d.conn.Flush() == nil {
		_ = d.conn.SetWriteDeadline(time.Time{})
	}
}

func forbidden(msg string) error {
	return errcode.NewSystem(tokenDomain, errcode.Read, errcode.Forbidden).WithMsg(msg)
}

func invalidPath() error {
	return errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.InvalidInput).
		WithMsg("a path is relative to the vfolder root, with no `.` or `..` name")
}

// open checks that the token allows the operation on every path, then opens its vfolder. Close
// the result.
func (h *Handler) open(ctx context.Context, op vfolder.FileOperation, paths ...string) (*volume.Tree, error) {
	claims, ok := ctx.Value(claimsKey{}).(vfolder.FileTokenClaims)
	if !ok {
		return nil, unauthorized()
	}
	if !claims.Allows(op) {
		return nil, forbidden("the token does not allow the operation " + string(op))
	}
	for _, p := range paths {
		if !vfolder.ValidFilePath(p) {
			return nil, invalidPath()
		}
		if !claims.Covers(p) {
			return nil, forbidden("the path is outside the path prefix of the token")
		}
	}
	root, ok := h.volumes[claims.Volume]
	if !ok {
		return nil, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.NotFound).WithMsg("the volume is not served by this Storage Proxy")
	}
	scope, err := storageproxy.ParseQuotaScopeID(claims.QuotaScopeID)
	if err != nil {
		return nil, unauthorized().Wrap(err)
	}
	id, err := entity.ParseID[entity.VFolderKind](claims.VFolderID)
	if err != nil {
		return nil, unauthorized().Wrap(err)
	}
	return volume.OpenTree(volume.TreeSpec{VolumeRoot: root, Scope: scope, VFolder: id, DataGID: h.gid, MaxOpenDirs: h.maxOpen})
}

// ListFiles lists a directory.
func (h *Handler) ListFiles(ctx context.Context, r gen.ListFilesRequestObject) (gen.ListFilesResponseObject, error) {
	dir := vfolder.RootPath
	if r.Params.Path != nil {
		dir = *r.Params.Path
	}
	var after []byte
	if r.Params.Cursor != nil {
		var err error
		if after, err = base64.RawURLEncoding.DecodeString(*r.Params.Cursor); err != nil {
			return nil, errcode.NewSystem(volume.FileErrorDomain, errcode.Search, errcode.InvalidInput).WithMsg("the cursor is not one of a response")
		}
	}
	tree, err := h.open(ctx, vfolder.FileList, dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.Close() }()
	page, err := tree.List(volume.ListInput{Dir: dir, After: string(after), Limit: h.listMax})
	if err != nil {
		return nil, err
	}
	out := gen.FileList{Entries: make([]gen.FileEntry, len(page.Entries))}
	for i, e := range page.Entries {
		out.Entries[i] = gen.FileEntry{
			Name: e.Name, Type: gen.FileEntryType(e.Type), Size: e.Size, ModifiedAt: e.ModTime, Mode: fmt.Sprintf("%04o", e.Mode),
			InvalidName: !utf8.ValidString(e.Name),
		}
	}
	if page.Next != "" {
		next := base64.RawURLEncoding.EncodeToString([]byte(page.Next))
		out.NextCursor = &next
	}
	return gen.ListFiles200JSONResponse(out), nil
}

// MakeDirectory makes a directory.
func (h *Handler) MakeDirectory(ctx context.Context, r gen.MakeDirectoryRequestObject) (gen.MakeDirectoryResponseObject, error) {
	tree, err := h.open(ctx, vfolder.FileMkdir, r.Body.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.Close() }()
	if err := tree.Mkdir(r.Body.Path); err != nil {
		return nil, err
	}
	return gen.MakeDirectory204Response{}, nil
}

// RenameFile renames or moves an entry.
func (h *Handler) RenameFile(ctx context.Context, r gen.RenameFileRequestObject) (gen.RenameFileResponseObject, error) {
	tree, err := h.open(ctx, vfolder.FileRename, r.Body.Path, r.Body.NewPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.Close() }()
	if err := tree.Rename(r.Body.Path, r.Body.NewPath); err != nil {
		return nil, err
	}
	return gen.RenameFile204Response{}, nil
}

// DeleteFile deletes an entry.
func (h *Handler) DeleteFile(ctx context.Context, r gen.DeleteFileRequestObject) (gen.DeleteFileResponseObject, error) {
	tree, err := h.open(ctx, vfolder.FileDelete, r.Params.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.Close() }()
	if err := tree.Delete(ctx, r.Params.Path, r.Params.Recursive != nil && *r.Params.Recursive); err != nil {
		return nil, err
	}
	return gen.DeleteFile204Response{}, nil
}
