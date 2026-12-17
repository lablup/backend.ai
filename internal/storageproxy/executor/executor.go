package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	defaultRetention = 48 * time.Hour
	maxMessageBytes  = 1024
)

// Options are the settings of the Executor of one volume.
type Options struct {
	// StorageProxyID is the id of this Storage Proxy. A request for another one is not run.
	StorageProxyID uuid.UUID
	// Volume is the volume and its root.
	Volume volume.Location
	// Backend runs the operations on the volume.
	Backend volume.Backend
	// Keys are the worker keys of every accepted version. The highest version signs the states.
	Keys []storageproxy.Key
	// Files are the limits of a request file: MaxFileSize and MaxRequestTTL.
	Files storageproxy.Options
	// APIUID is the uid that must own a request file. A negative value does not check it.
	APIUID int
	// APIGID is the group of the `requests/` directory. A negative value leaves it.
	APIGID int
	// Retention is how long a state file and its request file stay after the last change. Zero
	// means 48h. It is longer than Files.MaxRequestTTL.
	Retention time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Job is a request file to run.
type Job struct {
	// Name is the file name, `<operation id>.<attempt>`.
	Name string
	// Superseded is set for a `refresh_usage` request that a later request of the volume replaces.
	Superseded bool
}

// Executor runs the requests of one volume.
type Executor struct {
	id        uuid.UUID
	vol       volume.Location
	backend   volume.Backend
	verifier  *storageproxy.Verifier
	signKey   storageproxy.Key
	versions  map[int]struct{}
	maxSize   int
	apiUID    int
	apiGID    int
	retention time.Duration
	now       func() time.Time
	log       *slog.Logger

	mu      sync.Mutex
	active  map[string]struct{}
	invalid map[string]struct{}
}

// New returns the Executor of a volume. It checks the options.
func New(o Options) (*Executor, error) {
	if o.StorageProxyID == uuid.Nil || o.Volume.Name == "" || o.Volume.Root == "" || o.Backend == nil {
		return nil, errors.New("executor: storage proxy id, volume and backend are required")
	}
	files, err := o.Files.Complete()
	if err != nil {
		return nil, err
	}
	verifier, err := storageproxy.NewVerifier(o.Keys, files)
	if err != nil {
		return nil, err
	}
	if o.Retention == 0 {
		o.Retention = defaultRetention
	}
	if o.Retention <= files.MaxRequestTTL {
		return nil, fmt.Errorf("executor: retention %s is not longer than the request ttl %s", o.Retention, files.MaxRequestTTL)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	versions := make(map[int]struct{}, len(o.Keys))
	sign := o.Keys[0]
	for _, k := range o.Keys {
		versions[k.Version()] = struct{}{}
		if k.Version() > sign.Version() {
			sign = k
		}
	}
	return &Executor{
		id: o.StorageProxyID, vol: o.Volume, backend: o.Backend, verifier: verifier, signKey: sign,
		versions: versions, maxSize: files.MaxFileSize, apiUID: o.APIUID, apiGID: o.APIGID,
		retention: o.Retention, now: o.Now, log: o.Log.With("volume", o.Volume.Name),
		active: map[string]struct{}{}, invalid: map[string]struct{}{},
	}, nil
}

// Init creates the management directory of the volume.
func (e *Executor) Init() error {
	return volume.InitManagement(e.vol.Root, e.apiGID)
}

// Heartbeat updates the heartbeat file.
func (e *Executor) Heartbeat() error {
	data, err := json.Marshal(storageproxy.Heartbeat{UpdatedAt: e.now().UTC()})
	if err != nil {
		return err
	}
	dir, err := volume.OpenManagement(e.vol.Root)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return volume.Replace(dir, volume.HeartbeatFile, data)
}

type candidate struct {
	name string
	id   storageproxy.FileID
	at   time.Time
}

// Scan returns the request files to run: the ones with no state file that no Run handles. The
// jobs are in the order of the file names.
func (e *Executor) Scan() ([]Job, error) {
	requests, err := volume.OpenDir(e.vol.Root, volume.RequestsDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = requests.Close() }()
	state, err := volume.OpenDir(e.vol.Root, volume.StateDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = state.Close() }()
	names, err := listNames(requests)
	if err != nil {
		return nil, err
	}
	var jobs []Job
	latest := map[string]candidate{}
	var usage []candidate
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, name := range names {
		id, err := storageproxy.ParseFileName(name)
		if err != nil {
			continue
		}
		if _, busy := e.active[name]; busy {
			continue
		}
		if _, err := state.Lstat(name); err == nil {
			continue
		}
		if parts, err := storageproxy.ParseOperationID(id.OperationID); err == nil && parts.Operation == storageproxy.OperationRefreshUsage {
			c := candidate{name: name, id: id, at: parts.RequestedAt}
			usage = append(usage, c)
			if best, ok := latest[parts.Volume]; !ok || later(c, best) {
				latest[parts.Volume] = c
			}
			continue
		}
		jobs = append(jobs, Job{Name: name})
	}
	for _, c := range usage {
		parts, _ := storageproxy.ParseOperationID(c.id.OperationID)
		jobs = append(jobs, Job{Name: c.name, Superseded: latest[parts.Volume].name != c.name})
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Name < jobs[j].Name })
	for _, j := range jobs {
		e.active[j.Name] = struct{}{}
	}
	return jobs, nil
}

func later(a, b candidate) bool {
	if !a.at.Equal(b.at) {
		return a.at.After(b.at)
	}
	return a.id.Attempt > b.id.Attempt
}

func listNames(dir *os.Root) ([]string, error) {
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
	for _, en := range entries {
		if en.Type().IsRegular() {
			names = append(names, en.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (e *Executor) release(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.active, name)
}

// RunOnce scans the volume and runs every job in order. It is Scan and Run for a caller that does
// not run jobs concurrently.
func (e *Executor) RunOnce(ctx context.Context) error {
	jobs, err := e.Scan()
	if err != nil {
		return err
	}
	for _, j := range jobs {
		e.Run(ctx, j)
	}
	return nil
}

// Run handles one request file and logs what it cannot report as a state.
func (e *Executor) Run(ctx context.Context, j Job) {
	defer e.release(j.Name)
	if err := e.run(ctx, j); err != nil {
		e.log.Error("storage proxy worker: request not finished", "request", j.Name, "error", err)
	}
}

func (e *Executor) run(ctx context.Context, j Job) error {
	id, err := storageproxy.ParseFileName(j.Name)
	if err != nil {
		return err
	}
	requests, err := volume.OpenDir(e.vol.Root, volume.RequestsDir)
	if err != nil {
		return err
	}
	defer func() { _ = requests.Close() }()
	state, err := volume.OpenDir(e.vol.Root, volume.StateDir)
	if err != nil {
		return err
	}
	defer func() { _ = state.Close() }()
	file, err := volume.ReadFile(requests, j.Name, e.maxSize)
	if err != nil {
		e.reject(j.Name, err)
		return nil
	}
	if e.apiUID >= 0 && file.UID != uint32(e.apiUID) {
		e.reject(j.Name, fmt.Errorf("owner uid %d is not the api uid %d", file.UID, e.apiUID))
		return nil
	}
	parsed, err := e.verifier.ParseRequest(file.Data)
	if err != nil {
		e.reject(j.Name, err)
		return nil
	}
	if parsed.OperationID != id.OperationID || parsed.Attempt != id.Attempt {
		e.reject(j.Name, storageproxy.ErrNameMismatch)
		return nil
	}
	v := e.verify(file.Data, id, parsed.KeyVersion)
	if v.code == codeExpired {
		return requests.Remove(j.Name)
	}
	if v.code == "" && j.Superseded {
		v.code, v.msg = volume.CodeSuperseded, "a later refresh of the volume replaces this one"
	}
	if v.code != "" {
		return e.publishFailed(state, id, v.code, v.msg)
	}
	return e.execute(ctx, state, id, v.req)
}

const codeExpired = "expired"

// verdict is the result of the verification of a request: the request, or the error code and the
// message of what it fails. An empty code means the request is to be run.
type verdict struct {
	req  storageproxy.Request
	code string
	msg  string
}

func (e *Executor) verify(data []byte, id storageproxy.FileID, version int) verdict {
	if _, ok := e.versions[version]; !ok {
		return verdict{code: volume.CodeUnknownKeyVersion, msg: fmt.Sprintf("the worker has no key of version %d", version)}
	}
	req, err := e.verifier.Verify(data, id, e.now())
	switch {
	case errors.Is(err, storageproxy.ErrExpired):
		return verdict{code: codeExpired}
	case errors.Is(err, storageproxy.ErrBadSignature):
		return verdict{code: volume.CodeBadSignature, msg: "the HMAC of the request does not match"}
	case errors.Is(err, storageproxy.ErrTTLTooLong):
		return verdict{code: volume.CodeTTLTooLong, msg: err.Error()}
	case err != nil:
		return verdict{code: volume.CodeInternal, msg: err.Error()}
	case req.StorageProxyID != e.id:
		return verdict{code: volume.CodeTargetMismatch, msg: "the request is for another Storage Proxy"}
	case req.Volume != e.vol.Name:
		return verdict{code: volume.CodeVolumeMismatch, msg: fmt.Sprintf("the request is for volume %q", req.Volume)}
	}
	return verdict{req: req}
}

// reject logs a request file that cannot be reported as a state, once.
func (e *Executor) reject(name string, err error) {
	if !e.firstRejection(name) {
		e.log.Warn("storage proxy worker: request file ignored", "request", name, "error", err)
	}
}

// firstRejection records the file name and reports whether it is new.
func (e *Executor) firstRejection(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, seen := e.invalid[name]
	e.invalid[name] = struct{}{}
	return !seen
}

func (e *Executor) state(id storageproxy.FileID, s storageproxy.State) storageproxy.OperationState {
	return storageproxy.OperationState{
		OperationID: id.OperationID, Attempt: id.Attempt, StorageProxyID: e.id, Volume: e.vol.Name, State: s,
	}
}

func (e *Executor) encode(s storageproxy.OperationState) ([]byte, error) {
	signed, err := storageproxy.SignState(e.signKey, s)
	if err != nil {
		return nil, err
	}
	return signed.Encode()
}

func (e *Executor) publishFailed(dir *os.Root, id storageproxy.FileID, code, msg string) error {
	s := e.state(id, storageproxy.StateFailed)
	s.ErrorCode, s.Message = code, clean(msg)
	data, err := e.encode(s)
	if err != nil {
		return err
	}
	name := storageproxy.FileName(id.OperationID, id.Attempt)
	_, err = volume.PublishExclusive(dir, name, data)
	return err
}

func (e *Executor) execute(ctx context.Context, dir *os.Root, id storageproxy.FileID, req storageproxy.Request) error {
	name := storageproxy.FileName(id.OperationID, id.Attempt)
	running, err := e.encode(e.state(id, storageproxy.StateRunning))
	if err != nil {
		return err
	}
	claimed, err := volume.PublishExclusive(dir, name, running)
	if err != nil || !claimed {
		return err
	}
	rel, runErr := e.dispatch(ctx, req)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s := e.state(id, storageproxy.StateSucceeded)
	s.RelativePath = rel
	if runErr != nil {
		s = e.state(id, storageproxy.StateFailed)
		s.ErrorCode, s.Message = failureOf(runErr)
	}
	data, err := e.encode(s)
	if err != nil {
		return err
	}
	return volume.Replace(dir, name, data)
}

func failureOf(err error) (string, string) {
	var f *volume.Failure
	if errors.As(err, &f) {
		return f.Code, clean(f.Error())
	}
	return volume.CodeInternal, clean(err.Error())
}

// clean makes a message that a state accepts: valid text of at most maxMessageBytes bytes.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if len(s) > maxMessageBytes {
		s = s[:maxMessageBytes]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}

func (e *Executor) dispatch(ctx context.Context, req storageproxy.Request) (string, error) {
	switch req.Operation {
	case storageproxy.OperationRefreshUsage:
		return "", e.backend.RefreshUsage(ctx)
	case storageproxy.OperationPurgeFolder:
		return "", e.backend.PurgeFolder(ctx, volume.Purge{VFolder: req.VFolderID, Path: req.Path})
	case storageproxy.OperationCreateFolder, storageproxy.OperationCloneFolder, storageproxy.OperationCreateUserDirectory:
		scope, err := storageproxy.ParseQuotaScopeID(req.QuotaScopeID)
		if err != nil {
			return "", volume.Fail(volume.CodeInvalidPath, "quota scope", err)
		}
		return e.dispatchScoped(ctx, req, scope)
	}
	return "", fmt.Errorf("operation %q", req.Operation)
}

func (e *Executor) dispatchScoped(ctx context.Context, req storageproxy.Request, scope storageproxy.QuotaScope) (string, error) {
	folder := volume.Folder{Scope: scope, VFolder: req.VFolderID, Limit: req.Limit, UID: req.RequesterUID}
	switch req.Operation {
	case storageproxy.OperationCreateFolder:
		return e.backend.CreateFolder(ctx, folder)
	case storageproxy.OperationCloneFolder:
		return e.backend.CloneFolder(ctx, volume.Clone{Folder: folder, Source: req.CloneSource})
	case storageproxy.OperationCreateUserDirectory:
		return "", e.backend.CreateUserDirectory(ctx, volume.UserDirectory{
			Scope: scope, VFolder: req.VFolderID, Path: req.Path, UID: req.RequesterUID,
		})
	case storageproxy.OperationPurgeFolder, storageproxy.OperationRefreshUsage:
	}
	return "", fmt.Errorf("operation %q", req.Operation)
}

// Cleanup deletes the request files and the state files that are older than the retention. It
// deletes a request file before its state file. A request file with no state file that is older
// than the retention, and a temporary file, are deleted too.
func (e *Executor) Cleanup() error {
	requests, err := volume.OpenDir(e.vol.Root, volume.RequestsDir)
	if err != nil {
		return err
	}
	defer func() { _ = requests.Close() }()
	state, err := volume.OpenDir(e.vol.Root, volume.StateDir)
	if err != nil {
		return err
	}
	defer func() { _ = state.Close() }()
	cutoff := e.now().Add(-e.retention)
	if err := e.cleanRequests(requests, state, cutoff); err != nil {
		return err
	}
	return e.cleanStates(requests, state, cutoff)
}

func old(dir *os.Root, name string, cutoff time.Time) bool {
	info, err := dir.Lstat(name)
	return err == nil && info.ModTime().Before(cutoff)
}

func (e *Executor) cleanRequests(requests, state *os.Root, cutoff time.Time) error {
	names, err := listNames(requests)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !strings.HasPrefix(name, volume.TempPrefix) {
			if _, err := state.Lstat(name); err == nil {
				continue
			}
		}
		if old(requests, name, cutoff) {
			if err := requests.Remove(name); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func (e *Executor) cleanStates(requests, state *os.Root, cutoff time.Time) error {
	names, err := listNames(state)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !old(state, name, cutoff) {
			continue
		}
		if !strings.HasPrefix(name, volume.TempPrefix) {
			if err := requests.Remove(name); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := state.Remove(name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
