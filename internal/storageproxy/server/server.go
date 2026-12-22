package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	storageproxyapi "github.com/lablup/backend.ai/internal/api/storageproxy"
	"github.com/lablup/backend.ai/internal/api/storageproxy/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	volumeDomain       errcode.ErrorDomain = "storage-proxy-volume"
	tokenDomain        errcode.ErrorDomain = "storage-proxy-token"
	bearerPrefix                           = "Bearer "
	minTokenLen                            = 16
	defaultIndexSettle                     = 2 * time.Second
	defaultIndexMaxAge                     = 30 * time.Second
	defaultListBody                        = 1 << 20
	defaultMaxReadFile                     = 1 << 20
	listPathSuffix                         = "/operations/search"
	// writeTries is how many times a request file that vanishes after it was found is written again.
	writeTries = 3
)

// Options are the settings of the Storage Proxy api.
type Options struct {
	// StorageProxyID is the id of this Storage Proxy. A request for another one is a conflict.
	StorageProxyID uuid.UUID
	// Volumes are the volumes the Storage Proxy serves.
	Volumes []volume.Location
	// Token is the component token of the Manager worker, at least 16 characters.
	Token string
	// Files are the limits of a request file: MaxFileSize and MaxRequestTTL.
	Files storageproxy.Options
	// IndexSettle is how long after a modification time of the state directory was first seen the
	// listing of the directory may be reused: a file system with a coarse modification time shows
	// two changes in one tick as one, so a listing made within IndexSettle of the first sight is
	// made again. Zero means 2s.
	IndexSettle time.Duration
	// IndexMaxAge is the longest a listing of the state directory is reused, whatever the
	// modification time says. Zero means 30s.
	IndexMaxAge time.Duration
	// MaxListBody is the size limit of the body of listOperations, in bytes. The other requests are
	// limited by Files.MaxFileSize. Zero means 1 MiB.
	MaxListBody int
	// MaxReadFile is the size of the largest file readFolderFile answers, in bytes. A larger file
	// is refused. Zero means 1 MiB.
	MaxReadFile int
	// Now is the clock of the state index. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Handler implements the generated strict server interface.
type Handler struct {
	id      uuid.UUID
	volumes map[string]string
	names   []string
	token   [sha256.Size]byte
	parser  *storageproxy.Parser
	now     func() time.Time
	settle  time.Duration
	maxAge  time.Duration
	listMax int64
	readMax int64
	log     *slog.Logger
	beats   map[string]*atomic.Pointer[time.Time]

	mu       sync.Mutex
	index    map[string]stateIndex
	finished map[string]gen.OperationState
}

// stateIndex is the latest state file of each operation id of a volume, as the state directory
// held it at modTime. firstSeen is when this server first saw that modTime and builtAt is when
// the directory was listed; both are local times.
type stateIndex struct {
	modTime   time.Time
	firstSeen time.Time
	builtAt   time.Time
	latest    map[string]stateFile
}

// New returns the Handler. It checks the options.
func New(o Options) (*Handler, error) {
	if o.StorageProxyID == uuid.Nil {
		return nil, fmt.Errorf("storage proxy api: storage proxy id is empty")
	}
	if len(o.Token) < minTokenLen {
		return nil, fmt.Errorf("storage proxy api: the component token has less than %d characters", minTokenLen)
	}
	if len(o.Volumes) == 0 {
		return nil, fmt.Errorf("storage proxy api: no volume")
	}
	parser, err := storageproxy.NewParser(o.Files)
	if err != nil {
		return nil, err
	}
	if o.IndexSettle < 0 || o.IndexMaxAge < 0 || o.MaxListBody < 0 || o.MaxReadFile < 0 {
		return nil, fmt.Errorf("storage proxy api: the index settle time, the index max age, the list body limit and the read file limit must not be negative")
	}
	if o.IndexSettle == 0 {
		o.IndexSettle = defaultIndexSettle
	}
	if o.IndexMaxAge == 0 {
		o.IndexMaxAge = defaultIndexMaxAge
	}
	if o.MaxListBody == 0 {
		o.MaxListBody = defaultListBody
	}
	if o.MaxReadFile == 0 {
		o.MaxReadFile = defaultMaxReadFile
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &Handler{
		id: o.StorageProxyID, volumes: map[string]string{}, token: sha256.Sum256([]byte(o.Token)), parser: parser,
		now: o.Now, settle: o.IndexSettle, maxAge: o.IndexMaxAge, listMax: int64(o.MaxListBody), readMax: int64(o.MaxReadFile), log: o.Log, beats: map[string]*atomic.Pointer[time.Time]{},
		index: map[string]stateIndex{}, finished: map[string]gen.OperationState{},
	}
	for _, v := range o.Volumes {
		if _, dup := h.volumes[v.Name]; dup || v.Name == "" || v.Root == "" {
			return nil, fmt.Errorf("storage proxy api: volume %q is repeated or has no root", v.Name)
		}
		h.volumes[v.Name] = v.Root
		h.names = append(h.names, v.Name)
		h.beats[v.Name] = &atomic.Pointer[time.Time]{}
	}
	sort.Strings(h.names)
	return h, nil
}

// Routes returns the handler of the server: the routes behind the request id, the log, the panic
// recovery and the component token check.
func (h *Handler) Routes() http.Handler {
	strict := gen.NewStrictHandlerWithOptions(h, []gen.StrictMiddlewareFunc{validate.New().Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	routes := gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{ErrorHandlerFunc: problem.RequestError})
	return middleware.Chain(middleware.RequestID, middleware.Log, middleware.Recover, h.authenticate, h.limitBody)(routes)
}

// authenticate answers 401 to a request without the component token.
func (h *Handler) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
		sum := sha256.Sum256([]byte(token))
		if !ok || subtle.ConstantTimeCompare(sum[:], h.token[:]) != 1 {
			problem.Write(w, r, errcode.NewSystem(tokenDomain, errcode.Read, errcode.Unauthorized).WithMsg("no valid component token"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// limitBody stops reading a request body after MaxFileSize+1 bytes, so a body is never held whole
// when it is larger than a request file may be. The body of listOperations is not a request file
// and has its own limit.
func (h *Handler) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(h.parser.MaxFileSize()) + 1
		if strings.HasSuffix(r.URL.Path, listPathSuffix) {
			limit = h.listMax
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func invalid(err error) error {
	return errcode.NewSystem(storageproxy.RequestErrorDomain, errcode.Create, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
}

func internal(op errcode.Operation, err error) error {
	return errcode.NewSystem(storageproxy.RequestErrorDomain, op, errcode.Internal).Wrap(err)
}

// accept writes the request file of a request that passed the form checks.
func (h *Handler) accept(s storageproxy.SignedRequest, err error) (gen.OperationAccepted, error) {
	if err != nil {
		return gen.OperationAccepted{}, invalid(err)
	}
	data, err := s.Encode()
	if err != nil {
		return gen.OperationAccepted{}, internal(errcode.Create, err)
	}
	if _, err := h.parser.ParseRequest(data); err != nil {
		return gen.OperationAccepted{}, invalid(err)
	}
	if s.StorageProxyID != h.id {
		return gen.OperationAccepted{}, storageproxy.NewTargetMismatch().WithMsg("the request is for another Storage Proxy")
	}
	root, ok := h.volumes[s.Volume]
	if !ok {
		return gen.OperationAccepted{}, errcode.NewSystem(volumeDomain, errcode.Create, errcode.NotFound).WithMsg(fmt.Sprintf("volume %q is not served by this Storage Proxy", s.Volume))
	}
	if err := h.write(root, storageproxy.FileName(s.OperationID, s.Attempt), data); err != nil {
		return gen.OperationAccepted{}, err
	}
	return gen.OperationAccepted{OperationId: s.OperationID, Attempt: s.Attempt, Heartbeat: gen.Heartbeat{UpdatedAt: h.beat(s.Volume)}}, nil
}

// write leaves the request file name with the bytes data. A file of that name that exists with
// the same bytes is the same request; with other bytes it is a conflict. A file that the worker
// deleted between the two steps is written again.
func (h *Handler) write(root, name string, data []byte) error {
	dir, err := volume.OpenDir(root, volume.RequestsDir)
	if err != nil {
		return internal(errcode.Create, err)
	}
	defer func() { _ = dir.Close() }()
	for range writeTries {
		created, err := volume.PublishExclusive(dir, name, data)
		if err != nil {
			return internal(errcode.Create, err)
		}
		if created {
			return nil
		}
		existing, err := volume.ReadFile(dir, name, h.parser.MaxFileSize())
		if isNotExist(err) {
			continue
		}
		if err != nil {
			return internal(errcode.Create, err)
		}
		if !bytes.Equal(existing.Data, data) {
			return storageproxy.NewRequestConflict().WithMsg("a request file of this name has other content")
		}
		return nil
	}
	return storageproxy.NewRequestConflict().WithMsg("a request file of this name keeps changing")
}

// Volumes returns the names of the volumes.
func (h *Handler) Volumes() []string { return h.names }

// RefreshHeartbeat reads the heartbeat file of the volume into the value the responses hold. A
// routine calls it for each volume, so a response never reads a file and a volume that hangs does
// not hold the answer of another.
func (h *Handler) RefreshHeartbeat(name string) {
	root, ok := h.volumes[name]
	if !ok {
		return
	}
	t := h.readHeartbeat(root)
	h.beats[name].Store(&t)
}

// beat is the last heartbeat read of the volume. It is the Unix epoch before the first read and
// when the file is missing or invalid.
func (h *Handler) beat(name string) time.Time {
	if t := h.beats[name].Load(); t != nil {
		return *t
	}
	return time.Unix(0, 0).UTC()
}

func (h *Handler) readHeartbeat(root string) time.Time {
	never := time.Unix(0, 0).UTC()
	dir, err := volume.OpenManagement(root)
	if err != nil {
		return never
	}
	defer func() { _ = dir.Close() }()
	f, err := volume.ReadFile(dir, volume.HeartbeatFile, h.parser.MaxFileSize())
	if err != nil {
		return never
	}
	hb, err := h.parser.ParseHeartbeat(f.Data)
	if err != nil {
		return never
	}
	return hb.UpdatedAt.UTC()
}

// oldestHeartbeat is the oldest heartbeat of the volumes.
func (h *Handler) oldestHeartbeat(volumes []string) gen.Heartbeat {
	var oldest time.Time
	for i, name := range volumes {
		if t := h.beat(name); i == 0 || t.Before(oldest) {
			oldest = t
		}
	}
	return gen.Heartbeat{UpdatedAt: oldest}
}

// CreateFolder takes the request of a vfolder creation.
func (h *Handler) CreateFolder(_ context.Context, r gen.CreateFolderRequestObject) (gen.CreateFolderResponseObject, error) {
	out, err := h.accept(storageproxyapi.CreateFolderRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateFolder202JSONResponse(out), nil
}

// CloneFolder takes the request of a vfolder copy.
func (h *Handler) CloneFolder(_ context.Context, r gen.CloneFolderRequestObject) (gen.CloneFolderResponseObject, error) {
	out, err := h.accept(storageproxyapi.CloneFolderRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return gen.CloneFolder202JSONResponse(out), nil
}

// PurgeFolder takes the request of a vfolder deletion.
func (h *Handler) PurgeFolder(_ context.Context, r gen.PurgeFolderRequestObject) (gen.PurgeFolderResponseObject, error) {
	out, err := h.accept(storageproxyapi.PurgeFolderRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return gen.PurgeFolder202JSONResponse(out), nil
}

// CreateUserDirectory takes the request of a user directory creation.
func (h *Handler) CreateUserDirectory(_ context.Context, r gen.CreateUserDirectoryRequestObject) (gen.CreateUserDirectoryResponseObject, error) {
	out, err := h.accept(storageproxyapi.CreateUserDirectoryRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return gen.CreateUserDirectory202JSONResponse(out), nil
}

// RefreshUsage takes the request of a usage computation.
func (h *Handler) RefreshUsage(_ context.Context, r gen.RefreshUsageRequestObject) (gen.RefreshUsageResponseObject, error) {
	out, err := h.accept(storageproxyapi.RefreshUsageRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return gen.RefreshUsage202JSONResponse(out), nil
}

// GetHeartbeat answers the heartbeat of the Storage Proxy worker.
func (h *Handler) GetHeartbeat(context.Context, gen.GetHeartbeatRequestObject) (gen.GetHeartbeatResponseObject, error) {
	return gen.GetHeartbeat200JSONResponse(h.oldestHeartbeat(h.names)), nil
}

// ListOperations answers the state of the latest attempt of each operation id the volumes know.
// The heartbeat is the oldest of the volumes the answered states are in, or of every volume when
// there is none.
func (h *Handler) ListOperations(_ context.Context, r gen.ListOperationsRequestObject) (gen.ListOperationsResponseObject, error) {
	ids, err := storageproxyapi.OperationIDs(*r.Body)
	if err != nil {
		return nil, invalid(err)
	}
	latest, err := h.latestStates()
	if err != nil {
		return nil, err
	}
	out := gen.ListOperationsResponse{Operations: []gen.OperationState{}}
	seen := map[string]struct{}{}
	var volumes []string
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		f, ok := latest[id]
		if !ok {
			continue
		}
		if s, ok := h.readState(f); ok {
			out.Operations = append(out.Operations, s)
			volumes = append(volumes, f.volume)
		}
	}
	if len(volumes) == 0 {
		volumes = h.names
	}
	out.Heartbeat = h.oldestHeartbeat(volumes)
	return gen.ListOperations200JSONResponse(out), nil
}

// stateFile is the state file of the latest attempt of an operation, and the volume it is in.
type stateFile struct {
	volume  string
	root    string
	name    string
	attempt int
}

// latestStates returns the latest attempt of each operation id of the volumes.
func (h *Handler) latestStates() (map[string]stateFile, error) {
	latest := map[string]stateFile{}
	for _, name := range h.names {
		idx, err := h.volumeIndex(name)
		if err != nil {
			return nil, internal(errcode.Read, err)
		}
		for op, f := range idx {
			if cur, ok := latest[op]; !ok || f.attempt > cur.attempt {
				latest[op] = f
			}
		}
	}
	return latest, nil
}

// volumeIndex returns the latest state file of each operation id of the volume. It lists the state
// directory only when the directory changed since the last listing, or changed too lately for
// that listing to be trusted.
func (h *Handler) volumeIndex(name string) (map[string]stateFile, error) {
	root := h.volumes[name]
	dir, err := volume.OpenDir(root, volume.StateDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat(".")
	if err != nil {
		return nil, err
	}
	now := h.now()
	cached, ok := h.cachedIndex(name)
	firstSeen := now
	if ok && cached.modTime.Equal(info.ModTime()) {
		firstSeen = cached.firstSeen
		if cached.builtAt.Sub(firstSeen) > h.settle && now.Sub(cached.builtAt) < h.maxAge {
			return cached.latest, nil
		}
	}
	files, err := listRegular(dir)
	if err != nil {
		return nil, err
	}
	latest := map[string]stateFile{}
	for _, f := range files {
		id, err := storageproxy.ParseFileName(f)
		if err != nil {
			continue
		}
		if cur, ok := latest[id.OperationID]; !ok || id.Attempt > cur.attempt {
			latest[id.OperationID] = stateFile{volume: name, root: root, name: f, attempt: id.Attempt}
		}
	}
	h.store(name, stateIndex{modTime: info.ModTime(), firstSeen: firstSeen, builtAt: now, latest: latest})
	return latest, nil
}

func (h *Handler) cachedIndex(name string) (stateIndex, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	idx, ok := h.index[name]
	return idx, ok
}

func (h *Handler) cachedState(key string) (gen.OperationState, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.finished[key]
	return s, ok
}

func (h *Handler) keepState(key string, s gen.OperationState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.finished[key] = s
}

// store keeps the index of a volume and forgets the finished states that are not in it.
func (h *Handler) store(name string, idx stateIndex) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.index[name] = idx
	live := map[string]struct{}{}
	for _, f := range idx.latest {
		live[name+"/"+f.name] = struct{}{}
	}
	prefix := name + "/"
	for k := range h.finished {
		if _, ok := live[k]; !ok && strings.HasPrefix(k, prefix) {
			delete(h.finished, k)
		}
	}
}

func listRegular(dir *os.Root) ([]string, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// readState reads and parses a state file. A file that cannot be read or does not parse is logged
// and left out, as an unknown operation is. A state that is not `running` does not change, so it is
// kept.
func (h *Handler) readState(f stateFile) (gen.OperationState, bool) {
	key := f.volume + "/" + f.name
	cached, ok := h.cachedState(key)
	if ok {
		return cached, true
	}
	dir, err := volume.OpenDir(f.root, volume.StateDir)
	if err != nil {
		h.log.Warn("storage proxy api: state directory", "error", err)
		return gen.OperationState{}, false
	}
	defer func() { _ = dir.Close() }()
	file, err := volume.ReadFile(dir, f.name, h.parser.MaxFileSize())
	if err != nil {
		h.log.Warn("storage proxy api: state file", "state", f.name, "error", err)
		return gen.OperationState{}, false
	}
	s, err := h.parser.ParseState(file.Data)
	if err != nil {
		h.log.Warn("storage proxy api: state file", "state", f.name, "error", err)
		return gen.OperationState{}, false
	}
	out := stateOf(s)
	if s.State != storageproxy.StateRunning {
		h.keepState(key, out)
	}
	return out, true
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// stateOf converts a parsed state file to the response, with every field as it was written.
func stateOf(s storageproxy.SignedState) gen.OperationState {
	return gen.OperationState{
		OperationId:    s.OperationID,
		Attempt:        s.Attempt,
		KeyVersion:     s.KeyVersion,
		StorageProxyId: openapi_types.UUID(s.StorageProxyID),
		Volume:         s.Volume,
		State:          gen.OperationStateState(s.State),
		RelativePath:   optional(s.RelativePath),
		ErrorCode:      optional(s.ErrorCode),
		Message:        optional(s.Message),
		Hmac:           s.HMAC,
	}
}
