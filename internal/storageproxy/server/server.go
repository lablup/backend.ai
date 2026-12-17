package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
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
	volumeDomain errcode.ErrorDomain = "storage-proxy-volume"
	tokenDomain  errcode.ErrorDomain = "storage-proxy-token"
	fileDomain   errcode.ErrorDomain = "storage-proxy-request"
	bearerPrefix                     = "Bearer "
	minTokenLen                      = 16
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
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

// Handler implements the generated strict server interface.
type Handler struct {
	id      uuid.UUID
	volumes map[string]string
	names   []string
	token   [sha256.Size]byte
	parser  *storageproxy.Parser
	now     func() time.Time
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
	if o.Now == nil {
		o.Now = time.Now
	}
	h := &Handler{id: o.StorageProxyID, volumes: map[string]string{}, token: sha256.Sum256([]byte(o.Token)), parser: parser, now: o.Now}
	for _, v := range o.Volumes {
		if _, dup := h.volumes[v.Name]; dup || v.Name == "" || v.Root == "" {
			return nil, fmt.Errorf("storage proxy api: volume %q is repeated or has no root", v.Name)
		}
		h.volumes[v.Name] = v.Root
		h.names = append(h.names, v.Name)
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
	return middleware.Chain(middleware.RequestID, middleware.Log, middleware.Recover, h.authenticate)(routes)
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

func invalid(err error) error {
	return errcode.NewSystem(fileDomain, errcode.Create, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
}

func internal(op errcode.Operation, err error) error {
	return errcode.NewSystem(fileDomain, op, errcode.Internal).Wrap(err)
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
	return gen.OperationAccepted{OperationId: s.OperationID, Attempt: s.Attempt, Heartbeat: gen.Heartbeat{UpdatedAt: h.heartbeat(root)}}, nil
}

// write leaves the request file name with the bytes data. A file of that name that exists with
// the same bytes is the same request; with other bytes it is a conflict.
func (h *Handler) write(root, name string, data []byte) error {
	dir, err := volume.OpenDir(root, volume.RequestsDir)
	if err != nil {
		return internal(errcode.Create, err)
	}
	defer func() { _ = dir.Close() }()
	created, err := volume.PublishExclusive(dir, name, data)
	if err != nil {
		return internal(errcode.Create, err)
	}
	if created {
		return nil
	}
	existing, err := volume.ReadFile(dir, name, h.parser.MaxFileSize())
	if err != nil {
		return internal(errcode.Create, err)
	}
	if !bytes.Equal(existing.Data, data) {
		return storageproxy.NewRequestConflict().WithMsg("a request file of this name has other content")
	}
	return nil
}

// heartbeat reads the heartbeat file of the volume at root. It is the Unix epoch when the file is
// missing or invalid.
func (h *Handler) heartbeat(root string) time.Time {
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
func (h *Handler) oldestHeartbeat() gen.Heartbeat {
	var oldest time.Time
	for i, name := range h.names {
		if t := h.heartbeat(h.volumes[name]); i == 0 || t.Before(oldest) {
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
	return gen.GetHeartbeat200JSONResponse(h.oldestHeartbeat()), nil
}

// ListOperations answers the state of the latest attempt of each operation id the volumes know.
func (h *Handler) ListOperations(_ context.Context, r gen.ListOperationsRequestObject) (gen.ListOperationsResponseObject, error) {
	ids, err := storageproxyapi.OperationIDs(*r.Body)
	if err != nil {
		return nil, invalid(err)
	}
	latest, err := h.latestStates()
	if err != nil {
		return nil, err
	}
	out := gen.ListOperationsResponse{Operations: []gen.OperationState{}, Heartbeat: h.oldestHeartbeat()}
	seen := map[string]struct{}{}
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if s, ok := h.readState(latest[id]); ok {
			out.Operations = append(out.Operations, s)
		}
	}
	return gen.ListOperations200JSONResponse(out), nil
}

// stateFile is the state file of the latest attempt of an operation, and the volume it is in.
type stateFile struct {
	root    string
	name    string
	attempt int
}

// latestStates lists the state directories of the volumes and returns the latest attempt of each
// operation id.
func (h *Handler) latestStates() (map[string]stateFile, error) {
	latest := map[string]stateFile{}
	for _, name := range h.names {
		root := h.volumes[name]
		files, err := listState(root)
		if err != nil {
			return nil, internal(errcode.Read, err)
		}
		for _, f := range files {
			id, err := storageproxy.ParseFileName(f)
			if err != nil {
				continue
			}
			if cur, ok := latest[id.OperationID]; !ok || id.Attempt > cur.attempt {
				latest[id.OperationID] = stateFile{root: root, name: f, attempt: id.Attempt}
			}
		}
	}
	return latest, nil
}

func listState(root string) ([]string, error) {
	dir, err := volume.OpenDir(root, volume.StateDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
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
// and left out, as an unknown operation is.
func (h *Handler) readState(f stateFile) (gen.OperationState, bool) {
	if f.name == "" {
		return gen.OperationState{}, false
	}
	dir, err := volume.OpenDir(f.root, volume.StateDir)
	if err != nil {
		slog.Warn("storage proxy api: state directory", "error", err)
		return gen.OperationState{}, false
	}
	defer func() { _ = dir.Close() }()
	file, err := volume.ReadFile(dir, f.name, h.parser.MaxFileSize())
	if err != nil {
		slog.Warn("storage proxy api: state file", "state", f.name, "error", err)
		return gen.OperationState{}, false
	}
	s, err := h.parser.ParseState(file.Data)
	if err != nil {
		slog.Warn("storage proxy api: state file", "state", f.name, "error", err)
		return gen.OperationState{}, false
	}
	return stateOf(s), true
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
