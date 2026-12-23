package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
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
	// tempMaxAge is how old a temporary file is when Cleanup deletes it.
	tempMaxAge = time.Hour
	// maxInvalid bounds the names of the request files that are ignored.
	maxInvalid = 1024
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
	// Retention is how long a state file and its request file stay after the last change. It is
	// longer than Files.MaxRequestTTL.
	Retention time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Job is a request file to run: its name, `<operation id>.<attempt>`.
type Job struct {
	Name string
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

	mu sync.Mutex
	// active holds the names a Scan returned and no Run finished.
	active map[string]struct{}
	// done holds the names that have a state file, so a Scan does not look for it again. Cleanup
	// removes the names it deletes.
	done map[string]struct{}
	// invalid holds the request files that are ignored, with their modification time: a file that
	// changes is read again.
	invalid map[string]time.Time
	// usage is the latest `refresh_usage` request that passed the verification.
	usage usageMark
	// lock is the lock on the volume that Init takes.
	lock *os.File
}

type usageMark struct {
	set     bool
	at      time.Time
	attempt int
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
		active: map[string]struct{}{}, done: map[string]struct{}{}, invalid: map[string]time.Time{},
	}, nil
}

// Init creates the management directory of the volume and takes the lock that keeps another worker
// off the volume. It fails when another worker holds the lock. Close releases it. With the lock
// held, a state that is still `running` is of a worker that was killed, and Init replaces it with
// the failed state `interrupted`.
func (e *Executor) Init() (err error) {
	if err := volume.InitManagement(e.vol.Root, e.apiGID); err != nil {
		return err
	}
	lock, err := volume.LockWorker(e.vol.Root)
	if err != nil {
		return err
	}
	e.lock = lock
	ready := false
	defer func() {
		if !ready {
			err = errors.Join(err, e.Close())
		}
	}()
	if err := e.interruptAbandoned(); err != nil {
		return err
	}
	ready = true
	return nil
}

// interruptAbandoned replaces every `running` state of the volume with the failed state
// `interrupted`. The lock of the volume is held and no request has been claimed yet, so no
// `running` state is of a run in progress.
func (e *Executor) interruptAbandoned() error {
	state, err := volume.OpenDir(e.vol.Root, volume.StateDir)
	if err != nil {
		return err
	}
	defer func() { _ = state.Close() }()
	entries, err := listEntries(state)
	if err != nil {
		return err
	}
	for _, en := range entries {
		id, err := storageproxy.ParseFileName(en.Name())
		if err != nil {
			continue
		}
		file, err := volume.ReadFile(state, en.Name(), e.maxSize)
		if err != nil {
			e.log.Warn("storage proxy worker: state file not read", "state", en.Name(), "error", err)
			continue
		}
		held, err := e.verifier.ParseState(file.Data)
		if err != nil {
			e.log.Warn("storage proxy worker: state file ignored", "state", en.Name(), "error", err)
			continue
		}
		if held.State != storageproxy.StateRunning {
			continue
		}
		e.log.Info("storage proxy worker: a request left running is interrupted", "request", en.Name())
		if err := e.replaceFailed(state, id, storageproxy.CodeInterrupted, "the Storage Proxy worker stopped before the operation finished"); err != nil {
			return err
		}
	}
	return nil
}

// Close releases the lock of the volume.
func (e *Executor) Close() error {
	if e.lock == nil {
		return nil
	}
	return e.lock.Close()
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
	name    string
	attempt int
	at      time.Time
}

// Scan returns the request files to run: the ones with no state file that no Run handles. The jobs
// are in the order of the file names, and the `refresh_usage` ones follow, the latest first, so a
// verified latest request supersedes the older ones.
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
	entries, err := listEntries(requests)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var jobs []Job
	var usage []candidate
	for _, en := range entries {
		name := en.Name()
		id, err := storageproxy.ParseFileName(name)
		if err != nil || e.skip(name, en, state) {
			continue
		}
		if parts, err := storageproxy.ParseOperationID(id.OperationID); err == nil && parts.Operation == storageproxy.OperationRefreshUsage {
			usage = append(usage, candidate{name: name, attempt: id.Attempt, at: parts.RequestedAt})
			continue
		}
		jobs = append(jobs, Job{Name: name})
	}
	sort.Slice(usage, func(i, j int) bool {
		if !usage[i].at.Equal(usage[j].at) {
			return usage[i].at.After(usage[j].at)
		}
		return usage[i].attempt > usage[j].attempt
	})
	for _, c := range usage {
		jobs = append(jobs, Job{Name: c.name})
	}
	for _, j := range jobs {
		e.active[j.Name] = struct{}{}
	}
	return jobs, nil
}

// skip reports whether the request file is not to be run now: it is handled, it has a state file
// (the name is remembered) or it is ignored and has not changed. e.mu is held.
func (e *Executor) skip(name string, en fs.DirEntry, state *os.Root) bool {
	if _, busy := e.active[name]; busy {
		return true
	}
	if _, ok := e.done[name]; ok {
		return true
	}
	if seen, bad := e.invalid[name]; bad {
		if info, err := en.Info(); err == nil && info.ModTime().Equal(seen) {
			return true
		}
		delete(e.invalid, name)
	}
	if _, err := state.Lstat(name); err == nil {
		e.done[name] = struct{}{}
		return true
	}
	return false
}

// readAll lists every entry of dir.
func readAll(dir *os.Root) ([]fs.DirEntry, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	return d.ReadDir(-1)
}

// listEntries lists the regular files of dir in the order of their names.
func listEntries(dir *os.Root) ([]fs.DirEntry, error) {
	entries, err := readAll(dir)
	if err != nil {
		return nil, err
	}
	out := entries[:0]
	for _, en := range entries {
		if en.Type().IsRegular() && !strings.HasPrefix(en.Name(), volume.TempPrefix) {
			out = append(out, en)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

func (e *Executor) release(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.active, name)
}

// RunOnce scans the volume and runs every job in order, with ctx as the stop and as the context of
// the operations. It is Scan and Run for a caller that does not run jobs concurrently. After the
// stop it runs no more job and logs one line.
func (e *Executor) RunOnce(ctx context.Context) error {
	jobs, err := e.Scan()
	if err != nil {
		return err
	}
	for i, j := range jobs {
		if ctx.Err() != nil {
			for _, rest := range jobs[i:] {
				e.release(rest.Name)
			}
			e.log.Info("storage proxy worker: stopped with requests not run", "requests", len(jobs)-i)
			return nil
		}
		e.Run(ctx, ctx, j)
	}
	return nil
}

// Run handles one request file and logs what it cannot report as a state. stop is the stop of the
// worker: after it Run claims no request. op is the context of the operation. The caller ends it
// some time after the stop, and an operation that it ends gets the failed state `interrupted`; a
// claimed request never stays `running` because the worker stopped.
func (e *Executor) Run(stop, op context.Context, j Job) {
	defer e.release(j.Name)
	if stop.Err() != nil {
		return
	}
	if err := e.run(stop, op, j); err != nil {
		e.log.Error("storage proxy worker: request not finished", "request", j.Name, "error", err)
	}
}

func (e *Executor) run(stop, op context.Context, j Job) error {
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
		e.reject(requests, j.Name, err)
		return nil
	}
	if e.apiUID >= 0 && file.UID != uint32(e.apiUID) {
		e.reject(requests, j.Name, fmt.Errorf("owner uid %d is not the api uid %d", file.UID, e.apiUID))
		return nil
	}
	parsed, err := e.verifier.ParseRequest(file.Data)
	if err != nil {
		e.reject(requests, j.Name, err)
		return nil
	}
	if parsed.OperationID != id.OperationID || parsed.Attempt != id.Attempt {
		e.reject(requests, j.Name, storageproxy.ErrNameMismatch)
		return nil
	}
	v := e.verify(file.Data, id, parsed.KeyVersion)
	if v.code == deleteExpired {
		return requests.Remove(j.Name)
	}
	if v.code == "" && !e.latestUsage(v.req) {
		v.code, v.msg = storageproxy.CodeSuperseded, "a later refresh of the volume replaces this one"
	}
	if v.code != "" {
		return e.publishFailed(state, id, v.code, v.msg)
	}
	return e.execute(stop, op, claim{state: state, id: id, req: v.req})
}

// verdict is the result of the verification of a request: the request, or the error code and the
// message of what it fails. An empty code means the request is to be run.
type verdict struct {
	req  storageproxy.Request
	code string
	msg  string
}

func (e *Executor) verify(data []byte, id storageproxy.FileID, version int) verdict {
	if _, ok := e.versions[version]; !ok {
		return verdict{code: storageproxy.CodeUnknownKeyVersion, msg: fmt.Sprintf("the worker has no key of version %d", version)}
	}
	req, err := e.verifier.Verify(data, id, e.now())
	switch {
	case err != nil:
		code, msg := verifyFailure(err)
		return verdict{code: code, msg: msg}
	case req.StorageProxyID != e.id:
		return verdict{code: storageproxy.CodeTargetMismatch, msg: "the request is for another Storage Proxy"}
	case req.Volume != e.vol.Name:
		return verdict{code: storageproxy.CodeVolumeMismatch, msg: fmt.Sprintf("the request is for volume %q", req.Volume)}
	}
	return verdict{req: req}
}

// latestUsage reports whether a verified request is not a `refresh_usage` that an earlier verified
// one of a later time replaced. It keeps the latest verified `refresh_usage` request.
func (e *Executor) latestUsage(req storageproxy.Request) bool {
	if req.Operation != storageproxy.OperationRefreshUsage {
		return true
	}
	parts, err := storageproxy.ParseOperationID(req.OperationID)
	if err != nil {
		return true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	m := e.usage
	if m.set && (parts.RequestedAt.Before(m.at) || (parts.RequestedAt.Equal(m.at) && req.Attempt < m.attempt)) {
		return false
	}
	e.usage = usageMark{set: true, at: parts.RequestedAt, attempt: req.Attempt}
	return true
}

// reject logs a request file that cannot be reported as a state, once, and ignores it until it changes.
func (e *Executor) reject(requests *os.Root, name string, err error) {
	var mod time.Time
	if info, lerr := requests.Lstat(name); lerr == nil {
		mod = info.ModTime()
	}
	if e.firstRejection(name, mod) {
		e.log.Warn("storage proxy worker: request file ignored", "request", name, "error", err)
	}
}

// firstRejection records the file and reports whether it is new or changed.
func (e *Executor) firstRejection(name string, mod time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen, known := e.invalid[name]
	if !known && len(e.invalid) >= maxInvalid {
		clear(e.invalid)
	}
	e.invalid[name] = mod
	return !known || !seen.Equal(mod)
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
	_, err = volume.PublishExclusive(dir, storageproxy.FileName(id.OperationID, id.Attempt), data)
	return err
}

// replaceFailed replaces the claimed state of the request with a signed failed state.
func (e *Executor) replaceFailed(dir *os.Root, id storageproxy.FileID, code, msg string) error {
	s := e.state(id, storageproxy.StateFailed)
	s.ErrorCode, s.Message = code, clean(msg)
	data, err := e.encode(s)
	if err != nil {
		return err
	}
	return volume.Replace(dir, storageproxy.FileName(id.OperationID, id.Attempt), data)
}

// claim is a verified request to run: its file id, and the state directory it is claimed in.
type claim struct {
	state *os.Root
	id    storageproxy.FileID
	req   storageproxy.Request
}

// execute claims the request with the state `running`, runs it with op and replaces the state with
// the result. A claimed request never stays `running` by a stop of the worker: it is `succeeded`,
// `failed`, or `failed` with the code interrupted.
func (e *Executor) execute(stop, op context.Context, c claim) error {
	dir, id, req := c.state, c.id, c.req
	if err := stop.Err(); err != nil {
		return err
	}
	name := storageproxy.FileName(id.OperationID, id.Attempt)
	running, err := e.encode(e.state(id, storageproxy.StateRunning))
	if err != nil {
		return err
	}
	claimed, err := volume.PublishExclusive(dir, name, running)
	if err != nil || !claimed {
		return err
	}
	// The expiry is checked again after the claim: a request that expired between its verification
	// and its claim is not run, and the Manager worker, which takes a request past its expiry as
	// left unrun, can follow it with the next attempt.
	if e.now().Unix() >= req.ExpiresAt {
		return e.replaceFailed(dir, id, storageproxy.CodeExpired, "the request expired before the worker ran it")
	}
	rel, runErr := e.dispatch(op, req)
	s := e.state(id, storageproxy.StateSucceeded)
	s.RelativePath = rel
	if runErr != nil {
		s = e.state(id, storageproxy.StateFailed)
		code, msg := runFailure(runErr)
		s.ErrorCode, s.Message = code, clean(msg)
	}
	data, err := e.encode(s)
	if err != nil {
		return err
	}
	return volume.Replace(dir, name, data)
}

// clean makes a message that a state accepts: valid text of at most MaxMessageLen bytes.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if len(s) > storageproxy.MaxMessageLen {
		s = s[:storageproxy.MaxMessageLen]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return s
}

func (e *Executor) dispatch(ctx context.Context, req storageproxy.Request) (string, error) {
	switch req.Operation {
	case storageproxy.OperationRefreshUsage:
		return "", e.refreshUsage(ctx)
	case storageproxy.OperationPurgeFolder:
		return "", e.backend.PurgeFolder(ctx, volume.Purge{VFolder: req.VFolderID, Path: req.Path})
	case storageproxy.OperationCreateFolder, storageproxy.OperationCloneFolder, storageproxy.OperationCreateUserDirectory:
		scope, err := storageproxy.ParseQuotaScopeID(req.QuotaScopeID)
		if err != nil {
			return "", volume.Fail(storageproxy.CodeInvalidPath, "quota scope", err)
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
		return e.backend.CloneFolder(ctx, volume.Clone{Folder: folder, Source: req.CloneSource, Attempt: req.Attempt})
	case storageproxy.OperationCreateUserDirectory:
		return "", e.backend.CreateUserDirectory(ctx, volume.UserDirectory{
			Scope: scope, VFolder: req.VFolderID, Path: req.Path, UID: req.RequesterUID,
		})
	case storageproxy.OperationPurgeFolder, storageproxy.OperationRefreshUsage:
	}
	return "", fmt.Errorf("operation %q", req.Operation)
}

// refreshUsage computes the usage of the volume and writes the signed usage file. An entry of a
// scope directory whose name is not a quota scope id is left out.
func (e *Executor) refreshUsage(ctx context.Context) error {
	usage, err := e.backend.RefreshUsage(ctx)
	if err != nil {
		return err
	}
	usage.Volume, usage.StorageProxyID = e.vol.Name, e.id
	maps.DeleteFunc(usage.Scopes, func(scope string, _ int64) bool {
		_, err := storageproxy.ParseQuotaScopeID(scope)
		return err != nil
	})
	signed, err := storageproxy.SignUsage(e.signKey, usage)
	if err != nil {
		return volume.Fail(storageproxy.CodeInternal, "sign the usage", err)
	}
	data, err := signed.Encode()
	if err != nil {
		return volume.Fail(storageproxy.CodeInternal, "encode the usage", err)
	}
	return volume.WriteUsage(e.vol.Root, data)
}

// SweepUploads deletes the abandoned uploads of the volume and logs what it did: one line for the
// failures and one for the entries that are not of an upload. It returns an error when ctx ends.
func (e *Executor) SweepUploads(ctx context.Context, in volume.UploadSweep) error {
	r, err := e.backend.SweepUploads(ctx, in)
	if r.Removed > 0 {
		e.log.Info("storage proxy worker: abandoned uploads deleted", "uploads", r.Removed)
	}
	if r.Unknown > 0 {
		e.log.Warn("storage proxy worker: entries of the staging directories that are not of an upload are left", "entries", r.Unknown)
	}
	if r.Failed > 0 {
		e.log.Error("storage proxy worker: uploads not swept", "failures", r.Failed, "error", r.FirstError)
	}
	return err
}

// Cleanup deletes the request files and the state files that are older than the retention. It
// deletes a request file before its state file, and keeps the state file when it cannot delete
// the request file, so a request is never run twice. A request file with no state file that is
// older than the retention, and a temporary file older than an hour, are deleted too.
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
	now := e.now()
	if err := e.cleanTemps(now.Add(-tempMaxAge), requests, state); err != nil {
		return err
	}
	if err := e.cleanRequests(requests, state, now.Add(-e.retention)); err != nil {
		return err
	}
	return e.cleanStates(requests, state, now.Add(-e.retention))
}

func old(dir *os.Root, name string, cutoff time.Time) bool {
	info, err := dir.Lstat(name)
	return err == nil && info.ModTime().Before(cutoff)
}

// cleanTemps deletes the temporary files older than cutoff in the directories and in the usage
// and management directories.
func (e *Executor) cleanTemps(cutoff time.Time, dirs ...*os.Root) error {
	usage, err := volume.OpenDir(e.vol.Root, volume.UsageDir)
	if err != nil {
		return err
	}
	defer func() { _ = usage.Close() }()
	mgmt, err := volume.OpenManagement(e.vol.Root)
	if err != nil {
		return err
	}
	defer func() { _ = mgmt.Close() }()
	for _, dir := range append(dirs, usage, mgmt) {
		entries, err := readAll(dir)
		if err != nil {
			return err
		}
		for _, en := range entries {
			if en.Type().IsRegular() && strings.HasPrefix(en.Name(), volume.TempPrefix) && old(dir, en.Name(), cutoff) {
				if err := dir.Remove(en.Name()); err != nil && !isNotExist(err) {
					return err
				}
			}
		}
	}
	return nil
}

func (e *Executor) cleanRequests(requests, state *os.Root, cutoff time.Time) error {
	entries, err := listEntries(requests)
	if err != nil {
		return err
	}
	for _, en := range entries {
		name := en.Name()
		if _, err := state.Lstat(name); err == nil {
			continue
		}
		if old(requests, name, cutoff) {
			if err := requests.Remove(name); err != nil && !isNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func (e *Executor) cleanStates(requests, state *os.Root, cutoff time.Time) error {
	entries, err := listEntries(state)
	if err != nil {
		return err
	}
	for _, en := range entries {
		name := en.Name()
		if !old(state, name, cutoff) {
			continue
		}
		if err := requests.Remove(name); err != nil && !isNotExist(err) {
			return err
		}
		if err := state.Remove(name); err != nil && !isNotExist(err) {
			return err
		}
		e.forget(name)
	}
	return nil
}

func (e *Executor) forget(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.done, name)
}
