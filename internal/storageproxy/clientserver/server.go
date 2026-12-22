package clientserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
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
	defaultTransferIdleTimeout  = time.Minute
	defaultArchivePaths         = 1000
	defaultArchiveEntries       = 100_000
	defaultArchiveIndexBytes    = 64 << 20
	// maxBodyBytes holds two paths of MaxPathPrefixBytes, each byte escaped in JSON.
	maxBodyBytes = 2*6*vfolder.MaxPathPrefixBytes + 1024
	// preflightMaxAge is how long, in seconds, a browser may keep the answer of a preflight.
	preflightMaxAge = "600"
	// exposedHeaders are the response headers a script of an allowed origin reads.
	exposedHeaders = middleware.RequestIDHeader + ", Accept-Ranges, Content-Disposition, Content-Range, ETag, " + tusExposedHeaders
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
	// MaxOpenDirs is the most directories a recursive deletion or an archive holds open. Zero means
	// 32.
	MaxOpenDirs int
	// MaxArchivePaths is the most paths one archive takes. Zero means 1000.
	MaxArchivePaths int
	// MaxArchiveEntries is the most entries one archive takes: its paths and every name read from
	// its directories, also of an entry it leaves out. Zero means 100000.
	MaxArchiveEntries int
	// MaxArchiveIndexBytes is the most bytes the central directory of one archive is counted as: the
	// name of each entry and 256 bytes for its header. Zero means 64 MiB.
	MaxArchiveIndexBytes int
	// BodyReadTimeout limits reading the body of a request. Zero means 30s.
	BodyReadTimeout time.Duration
	// ResponseWriteTimeout limits writing the response of a request, from its first byte. Zero
	// means 30s.
	ResponseWriteTimeout time.Duration
	// TransferIdleTimeout limits each write of the response of a file transfer, in place of
	// ResponseWriteTimeout: a transfer lasts as long as the client keeps reading. Zero means 1m.
	TransferIdleTimeout time.Duration
	// MaxUploadSize is the largest file of an upload, in bytes. Zero means no limit.
	MaxUploadSize int64
	// Now is the clock of the token expiry. Nil means time.Now.
	Now func() time.Time
}

// Handler implements the generated strict server interface.
type Handler struct {
	archivePaths   int
	archiveEntries int
	archiveIndex   int
	volumes        map[string]string
	keys           vfolder.FileTokenKeys
	gid            *int
	origins        []string
	listMax        int
	maxOpen        int
	readTimeout    time.Duration
	writeTimeout   time.Duration
	idleTimeout    time.Duration
	now            func() time.Time
	maxUpload      int64
	locks          volume.UploadLocks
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
	if o.MaxUploadSize < 0 {
		return nil, fmt.Errorf("storage proxy client api: the upload size limit must not be negative")
	}
	if o.MaxOpenDirs < 0 || o.BodyReadTimeout < 0 || o.ResponseWriteTimeout < 0 || o.TransferIdleTimeout < 0 {
		return nil, fmt.Errorf("storage proxy client api: the directory limit and the timeouts must not be negative")
	}
	if o.MaxArchivePaths < 0 || o.MaxArchiveEntries < 0 || o.MaxArchiveIndexBytes < 0 {
		return nil, fmt.Errorf("storage proxy client api: the archive limits must not be negative")
	}
	if o.MaxArchivePaths == 0 {
		o.MaxArchivePaths = defaultArchivePaths
	}
	if o.MaxArchiveEntries == 0 {
		o.MaxArchiveEntries = defaultArchiveEntries
	}
	if o.MaxArchiveIndexBytes == 0 {
		o.MaxArchiveIndexBytes = defaultArchiveIndexBytes
	}
	if o.BodyReadTimeout == 0 {
		o.BodyReadTimeout = defaultBodyReadTimeout
	}
	if o.ResponseWriteTimeout == 0 {
		o.ResponseWriteTimeout = defaultResponseWriteTimeout
	}
	if o.TransferIdleTimeout == 0 {
		o.TransferIdleTimeout = defaultTransferIdleTimeout
	}
	if o.MaxListEntries == 0 {
		o.MaxListEntries = defaultListEntries
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	h := &Handler{
		archivePaths: o.MaxArchivePaths, archiveEntries: o.MaxArchiveEntries, archiveIndex: o.MaxArchiveIndexBytes,
		volumes: map[string]string{}, keys: o.Keys, gid: o.DataGID, origins: o.AllowedOrigins, listMax: o.MaxListEntries,
		maxOpen: o.MaxOpenDirs, readTimeout: o.BodyReadTimeout, writeTimeout: o.ResponseWriteTimeout,
		idleTimeout: o.TransferIdleTimeout, now: o.Now,
		maxUpload: o.MaxUploadSize,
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
		ResponseErrorHandlerFunc: responseError,
	})
	mux := http.NewServeMux()
	routes := gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{BaseRouter: mux, ErrorHandlerFunc: problem.RequestError})
	return middleware.Chain(middleware.RequestID, middleware.Log, middleware.Recover, methodOverride, h.deadlines(mux), h.headers, h.tus, h.buffered, h.authenticate(mux))(routes)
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
			out.Set("Access-Control-Expose-Headers", exposedHeaders)
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if allowed {
				out.Set("Access-Control-Allow-Methods", corsMethods)
				out.Set("Access-Control-Allow-Headers", corsRequestHeaders)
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
// claims of the token and the request in the context. The download and archive routes also take the
// token in the query, which it removes from the request before anything can log or repeat it. A request of
// no route passes on to the 404 of mux.
func (h *Handler) authenticate(mux *http.ServeMux) middleware.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, pattern := mux.Handler(r)
			if pattern == "" || pattern == uploadOptionsRoute {
				next.ServeHTTP(w, r)
				return
			}
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
			if query := r.URL.Query(); (pattern == downloadRoute || pattern == archiveRoute) && query.Has(tokenQuery) {
				if len(query[tokenQuery]) > 1 || len(r.Header.Values("Authorization")) > 0 {
					problem.Write(w, r, errcode.NewSystem(tokenDomain, errcode.Read, errcode.InvalidInput).
						WithMsg("send one file token, in the header Authorization or in the query"))
					return
				}
				token, ok = query.Get(tokenQuery), true
				query.Del(tokenQuery)
				r = r.Clone(r.Context())
				r.URL.RawQuery = query.Encode()
				r.RequestURI = r.URL.RequestURI()
			}
			if !ok {
				problem.Write(w, r, unauthorized())
				return
			}
			claims, err := h.keys.Verify(token, h.now())
			if err != nil {
				problem.Write(w, r, unauthorized().Wrap(err))
				return
			}
			ctx := context.WithValue(r.Context(), claimsKey{}, claims)
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, requestKey{}, r)))
		})
	}
}

func unauthorized() *errcode.Error {
	return errcode.NewSystem(tokenDomain, errcode.Read, errcode.Unauthorized).WithMsg("no valid file token")
}

// writeDeadline is how the write of a response is limited.
type writeDeadline struct {
	timeout time.Duration
	// idle starts the timeout again at every write, so it limits the time without progress and not
	// the whole response.
	idle bool
}

// writeDeadlineOf is the write deadline of the route of the pattern.
func (h *Handler) writeDeadlineOf(pattern string) writeDeadline {
	if pattern == downloadRoute || pattern == archiveRoute {
		return writeDeadline{timeout: h.idleTimeout, idle: true}
	}
	return writeDeadline{timeout: h.writeTimeout}
}

// deadlines starts the read deadline of the request and gives the write of its response the
// deadline of its route. It comes before everything that answers, so an unread body does not hold
// a connection. On a route with an idle deadline, the end of the context of the request also ends
// the write, so a client that does not read holds neither the request nor the shutdown.
func (h *Handler) deadlines(mux *http.ServeMux) middleware.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn := http.NewResponseController(w)
			// A writer of no connection, as in a test, has no deadline.
			_ = conn.SetReadDeadline(time.Now().Add(h.readTimeout))
			_, pattern := mux.Handler(r)
			out := &deadlineWriter{ResponseWriter: w, conn: conn, ctx: r.Context(), deadline: h.writeDeadlineOf(pattern)}
			if out.deadline.idle {
				defer out.expireWithContext()()
			}
			defer out.finish()
			next.ServeHTTP(out, r)
		})
	}
}

// buffered reads the body of a request whole and clears the read deadline, so the operation has no
// deadline: one that passes during it would end the context of the request. The body of an append
// is the file and is not read here.
func (h *Handler) buffered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAppend(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.ContentLength != 0 {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
			if err != nil {
				problem.Write(w, r, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.InvalidInput).
					WithMsg("the request body could not be read").Wrap(err))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
		next.ServeHTTP(w, r)
	})
}

// deadlineWriter sets the write deadline at the first write of the response, and again at every
// write of an idle one.
type deadlineWriter struct {
	http.ResponseWriter
	conn *http.ResponseController
	// ctx is the context of the request. Once it has ended an idle deadline is not extended.
	ctx      context.Context
	deadline writeDeadline
	started  bool
}

func (d *deadlineWriter) start() {
	if d.started && !d.deadline.idle {
		return
	}
	d.started = true
	if d.deadline.idle && d.ctx.Err() != nil {
		d.expire()
		return
	}
	_ = d.conn.SetWriteDeadline(time.Now().Add(d.deadline.timeout))
	// The context may have ended since the check, and its expiry been overwritten.
	if d.deadline.idle && d.ctx.Err() != nil {
		d.expire()
	}
}

// expire fails the write that is waiting and every later one.
func (d *deadlineWriter) expire() { _ = d.conn.SetWriteDeadline(time.Now()) }

// expireWithContext expires the write when the context of the request ends. The result releases
// that, and returns after an expiry that has started.
func (d *deadlineWriter) expireWithContext() (release func()) {
	done := make(chan struct{})
	stop := context.AfterFunc(d.ctx, func() {
		defer close(done)
		d.expire()
	})
	return func() {
		if !stop() {
			<-done
		}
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
	g, err := h.grant(ctx, op, paths...)
	if err != nil {
		return nil, err
	}
	return volume.OpenTree(g.spec)
}

// grant is what the token of a request gives: its claims and its vfolder.
type grant struct {
	spec   volume.TreeSpec
	claims vfolder.FileTokenClaims
}

// grant checks that the token allows the operation on every path and returns its vfolder.
func (h *Handler) grant(ctx context.Context, op vfolder.FileOperation, paths ...string) (grant, error) {
	var none grant
	claims, ok := ctx.Value(claimsKey{}).(vfolder.FileTokenClaims)
	if !ok {
		return none, unauthorized()
	}
	if !claims.Allows(op) {
		return none, forbidden("the token does not allow the operation " + string(op))
	}
	for _, p := range paths {
		if !vfolder.ValidFilePath(p) {
			return none, invalidPath()
		}
		if !claims.Covers(p) {
			return none, forbidden("the path is outside the path prefix of the token")
		}
	}
	root, ok := h.volumes[claims.Volume]
	if !ok {
		return none, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.NotFound).WithMsg("the volume is not served by this Storage Proxy")
	}
	scope, err := storageproxy.ParseQuotaScopeID(claims.QuotaScopeID)
	if err != nil {
		return none, unauthorized().Wrap(err)
	}
	id, err := entity.ParseID[entity.VFolderKind](claims.VFolderID)
	if err != nil {
		return none, unauthorized().Wrap(err)
	}
	spec := volume.TreeSpec{
		VolumeRoot: root, Scope: scope, VFolder: id, RelativePath: claims.RelativePath, DataGID: h.gid, MaxOpenDirs: h.maxOpen,
	}
	return grant{spec: spec, claims: claims}, nil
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
	page, err := tree.List(ctx, volume.ListInput{Dir: dir, After: string(after), Limit: h.listMax})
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
