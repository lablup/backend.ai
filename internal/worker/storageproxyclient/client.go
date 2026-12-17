package storageproxyclient

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

const (
	defaultTimeout          = 10 * time.Second
	defaultRequestTTL       = 30 * time.Minute
	defaultExpiryStep       = 10 * time.Minute
	defaultKeyRefresh       = time.Minute
	defaultMaxResponseBytes = 8 << 20

	// maxListOperations is the number of operation ids a listOperations call takes at most (the
	// Storage Proxy api contract).
	maxListOperations = 100

	// The paths of the Storage Proxy api.
	pathCreateFolder   = "/v1/folders"
	pathCloneFolder    = "/v1/folders/clone"
	pathPurgeFolder    = "/v1/folders/purge"
	pathListOperations = "/v1/operations/search"
)

// The error codes of a failed state that the next attempt can fix: the Storage Proxy worker did
// not hold the key version of the request, was interrupted, ran a newer request instead, or could
// not reach the storage (the error codes of the failed state in BEP-1100). Any other code is a
// final answer.
const (
	CodeUnknownKeyVersion  = "unknown_key_version"
	CodeInterrupted        = "interrupted"
	CodeSuperseded         = "superseded"
	CodeStorageUnavailable = "storage_unavailable"
)

// CodeRejected is the code of the failed status of a request the Storage Proxy api refuses with a
// 400 or a 404: the same request is refused again, so it is not asked again.
const CodeRejected = "request_rejected"

// transient reports whether a failed state with the code is followed by a new attempt.
func transient(code string) bool {
	switch code {
	case CodeUnknownKeyVersion, CodeInterrupted, CodeSuperseded, CodeStorageUnavailable:
		return true
	}
	return false
}

// Config is one Storage Proxy as the config of the Manager worker names it.
type Config struct {
	// ID is the storage proxy id of the signed requests and of the states it accepts.
	ID uuid.UUID
	// Name is for the messages.
	Name string
	// URL is the address of the Storage Proxy api that takes the operation requests.
	URL string
	// Token is the component token the requests carry.
	Token string
	// RequesterUID is the uid of the folders the requests make. It is not zero.
	RequesterUID uint32
	// Volumes are the names of the volumes the Storage Proxy serves.
	Volumes []string
}

// String hides the token.
func (c Config) String() string {
	return fmt.Sprintf("Config{id: %s, name: %s, url: %s, volumes: %v (token hidden)}", c.ID, c.Name, c.URL, c.Volumes)
}

// GoString is String.
func (c Config) GoString() string { return c.String() }

// Validate checks the config: an id, an absolute http or https address, a token, a uid that is not
// 0 and at least one volume.
func (c Config) Validate() error {
	u, err := url.Parse(c.URL)
	switch {
	case c.ID == uuid.Nil:
		return fmt.Errorf("storage proxy %q: the id is empty", c.Name)
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return fmt.Errorf("storage proxy %q: the url must be an absolute http or https address", c.Name)
	case c.Token == "":
		return fmt.Errorf("storage proxy %q: the component token is empty", c.Name)
	case c.RequesterUID == 0:
		return fmt.Errorf("storage proxy %q: the requester uid must not be 0", c.Name)
	case len(c.Volumes) == 0:
		return fmt.Errorf("storage proxy %q: no volume is named", c.Name)
	}
	return nil
}

// KeySource reads the worker keys of a Storage Proxy: every version it accepts.
type KeySource interface {
	WorkerKeys(ctx context.Context, proxy uuid.UUID) ([]storageproxy.Key, error)
}

// Options tune the Client. A zero field takes its default.
type Options struct {
	// HTTPClient sends the requests. Nil is a client with Timeout.
	HTTPClient *http.Client
	// Timeout is the time limit of a call of the default client. Zero means 10s.
	Timeout time.Duration
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
	// RequestTTL is how long a request lives. Zero means 30m. It is at least twice ExpiryStep and
	// at most Contract.MaxRequestTTL.
	RequestTTL time.Duration
	// ExpiryStep is the step the expiry of a new request is cut to. Zero means 10m.
	ExpiryStep time.Duration
	// KeyRefresh is how long the keys of a Storage Proxy are used before they are read again, so a
	// rotation reaches a running worker. Zero means 1m.
	KeyRefresh time.Duration
	// MaxResponseBytes is the size of the largest response read. Zero means 8 MiB.
	MaxResponseBytes int64
	// Contract is the checks of the Storage Proxy files (the longest request ttl, the largest file).
	Contract storageproxy.Options
}

// Complete returns the options with the defaults and checks them.
func (o Options) Complete() (Options, error) {
	c, err := o.Contract.Complete()
	if err != nil {
		return Options{}, err
	}
	o.Contract = c
	o.Timeout = cmp.Or(o.Timeout, defaultTimeout)
	o.RequestTTL = cmp.Or(o.RequestTTL, defaultRequestTTL)
	o.ExpiryStep = cmp.Or(o.ExpiryStep, defaultExpiryStep)
	o.KeyRefresh = cmp.Or(o.KeyRefresh, defaultKeyRefresh)
	o.MaxResponseBytes = cmp.Or(o.MaxResponseBytes, defaultMaxResponseBytes)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: o.Timeout}
	}
	switch {
	case o.ExpiryStep < time.Second || o.ExpiryStep%time.Second != 0:
		return Options{}, fmt.Errorf("storage proxy: expiry step %s is not a whole number of seconds", o.ExpiryStep)
	case o.RequestTTL < 2*o.ExpiryStep || o.RequestTTL%time.Second != 0:
		return Options{}, fmt.Errorf("storage proxy: request ttl %s is not at least twice the expiry step %s, in whole seconds", o.RequestTTL, o.ExpiryStep)
	case o.RequestTTL > o.Contract.MaxRequestTTL:
		return Options{}, fmt.Errorf("storage proxy: request ttl %s is over the longest ttl %s", o.RequestTTL, o.Contract.MaxRequestTTL)
	case o.KeyRefresh < 0 || o.MaxResponseBytes < 1:
		return Options{}, errors.New("storage proxy: key refresh and max response bytes must be positive")
	}
	return o, nil
}

// Client is the StorageProxy of the vfolder Machine that asks the Storage Proxy api: it signs each
// operation request with the worker key of the Storage Proxy and sends it with the component
// token, and it reads the states of the operations and verifies each with the worker keys. A state
// whose signature, operation id, Storage Proxy or volume is not the expected one is the error of
// its own operation, never a report. A volume no configured Storage Proxy serves is an error.
// Build it with New.
//
// The Client numbers the attempts of an operation. An attempt is requested again only when the
// Storage Proxy has reported it failed with a code the next attempt fixes, or when its request is
// gone: it has expired, nothing claimed it, and the heartbeat of the Storage Proxy worker is later
// than the expiry, so the worker was alive and did not run it. While an attempt is not known to be
// dead, a request of the operation sends the same bytes again, and a Storage Proxy that holds other
// bytes under the name is taken as holding the request.
type Client struct {
	byVolume map[string]*target
	keys     KeySource
	opts     Options

	mu  sync.Mutex
	ops map[string]operation
}

// target is one Storage Proxy and the keys it holds.
type target struct {
	cfg Config

	mu  sync.Mutex
	set keySet
	at  time.Time
}

// cached returns the keys read last and when they were read.
func (t *target) cached() (keySet, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.set, t.at
}

func (t *target) store(set keySet, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.set, t.at = set, at
}

// keySet is what the worker keys of a Storage Proxy give: the key that signs (the highest
// version) and the verifier that holds every version.
type keySet struct {
	signer   storageproxy.Key
	verifier *storageproxy.Verifier
}

// operation is what the Client remembers of an operation it requested: the latest attempt, the
// expiry of its request in unix seconds, and whether it is known dead (the next request is the
// next attempt).
type operation struct {
	attempt int
	expires int64
	dead    bool
}

// New returns the Client of the Storage Proxies in configs. A volume belongs to one of them.
func New(configs []Config, keys KeySource, opts Options) (*Client, error) {
	if keys == nil {
		return nil, errors.New("storage proxy: the key source is required")
	}
	if len(configs) == 0 {
		return nil, errors.New("storage proxy: no Storage Proxy is configured")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	c := &Client{byVolume: map[string]*target{}, keys: keys, opts: opts, ops: map[string]operation{}}
	for _, cfg := range configs {
		if err := cfg.Validate(); err != nil {
			return nil, err
		}
		t := &target{cfg: cfg}
		for _, v := range cfg.Volumes {
			if other, dup := c.byVolume[v]; dup {
				return nil, fmt.Errorf("storage proxy: volume %q is served by both %q and %q", v, other.cfg.Name, cfg.Name)
			}
			c.byVolume[v] = t
		}
	}
	return c, nil
}

// Serves reports whether a Storage Proxy serves the volume.
func (c *Client) Serves(volume string) bool {
	_, ok := c.byVolume[volume]
	return ok
}

func (c *Client) target(volume string) (*target, error) {
	t, ok := c.byVolume[volume]
	if !ok {
		return nil, fmt.Errorf("no Storage Proxy serves the volume %q", volume)
	}
	return t, nil
}

// CreateFolder requests the creation of the folder.
func (c *Client) CreateFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	t, err := c.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	return c.submit(ctx, t, pathCreateFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationCreateFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, QuotaScopeID: req.Folder.QuotaScopeID,
		Limit: req.MaxQuotaScopeSize, RequesterUID: t.cfg.RequesterUID,
	})
}

// CloneFolder requests the copy of the folder of the source. A source with no recorded path, or on
// another volume, is reported as failed with no request.
func (c *Client) CloneFolder(ctx context.Context, req vfolder.CloneRequest) (vfolder.Status, error) {
	t, err := c.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	switch {
	case req.Source.RelativePath == "":
		return refused(req.OperationID, vfolder.CodeSourcePathMissing, "the source folder has no recorded path"), nil
	case req.Source.VolumeName != req.Folder.VolumeName:
		return refused(req.OperationID, vfolder.CodeCloneAcrossVolume, "the source folder is on another volume"), nil
	}
	return c.submit(ctx, t, pathCloneFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationCloneFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, QuotaScopeID: req.Folder.QuotaScopeID,
		CloneSource: req.Source.RelativePath, Limit: req.MaxQuotaScopeSize, RequesterUID: t.cfg.RequesterUID,
	})
}

// PurgeFolder requests the deletion of the folder at its recorded path.
func (c *Client) PurgeFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	t, err := c.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	return c.submit(ctx, t, pathPurgeFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationPurgeFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, Path: req.Folder.RelativePath,
	})
}

func refused(id, code, msg string) vfolder.Status {
	return vfolder.Status{ID: id, State: vfolder.ObservedFailed, Code: code, Message: msg}
}

// start is where a request begins: the attempt to send and the expiry to send it with (0 for a
// new request, whose expiry is cut from now), or the status of an operation the Storage Proxy
// already reports, which is not requested again.
type start struct {
	attempt int
	expires int64
	known   *vfolder.Status
}

// submit signs the request and sends it, for the attempt plan names. The attempt and its expiry
// are remembered before the request goes out, so a request whose answer is lost is sent again with
// the same bytes. A Storage Proxy that holds other bytes under the name holds this request.
func (c *Client) submit(ctx context.Context, t *target, path string, r storageproxy.Request) (vfolder.Status, error) {
	set, err := c.keySet(ctx, t)
	if err != nil {
		return vfolder.Status{}, err
	}
	s, err := c.plan(ctx, t, set, vfolder.OperationQuery{ID: r.OperationID, Volume: r.Volume})
	if err != nil {
		return vfolder.Status{}, err
	}
	if s.known != nil {
		return *s.known, nil
	}
	fresh := s.expires == 0
	if fresh {
		s.expires = c.expiry()
	}
	if c.opts.Now().Unix() >= s.expires {
		// The request is expired and the Storage Proxy worker has not shown it is back: there is
		// nothing to send until the poll finds the request gone.
		return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
	}
	r.Attempt, r.ExpiresAt = s.attempt, s.expires
	name := storageproxy.FileName(r.OperationID, r.Attempt)
	signed, err := storageproxy.Sign(set.signer, r)
	if err != nil {
		return vfolder.Status{}, fmt.Errorf("sign the request %s: %w", name, err)
	}
	body, err := signed.Encode()
	if err != nil {
		return vfolder.Status{}, fmt.Errorf("encode the request %s: %w", name, err)
	}
	c.remember(r.OperationID, operation{attempt: r.Attempt, expires: r.ExpiresAt})
	res, err := c.call(ctx, t, path, body)
	if err != nil {
		return vfolder.Status{}, err
	}
	switch {
	case res.status == http.StatusAccepted:
		if err := res.checkAccepted(t, r.OperationID, r.Attempt); err != nil {
			return vfolder.Status{}, err
		}
		return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
	case res.status == http.StatusConflict && res.problem.code == storageproxy.NewRequestConflict().Code():
		// The name holds a request with other bytes: an earlier request of this attempt, whose
		// expiry is not known. It runs, or its state shows, so the attempt does not advance.
		c.remember(r.OperationID, operation{attempt: r.Attempt, expires: c.opts.Now().Add(c.opts.RequestTTL).Unix()})
		return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
	case res.status == http.StatusBadRequest || res.status == http.StatusNotFound:
		c.forget(r.OperationID)
		return refused(r.OperationID, CodeRejected, res.failure(t, name).Error()), nil
	}
	return vfolder.Status{}, res.failure(t, name)
}

// plan decides where the request of an operation begins. An attempt known dead is followed by the
// next one; a live attempt whose request has not expired is sent again as it was. Otherwise the
// Storage Proxy is asked, and its state of the operation decides: a running or succeeded state is
// the answer, a failed state the Storage Proxy fixes by a new attempt is followed by one, a final
// failure is returned as it is and the next request after it takes the next attempt, and no state
// begins with the first attempt, or continues the attempt of the memory.
func (c *Client) plan(ctx context.Context, t *target, set keySet, q vfolder.OperationQuery) (start, error) {
	op, known := c.recall(q.ID)
	switch {
	case known && op.dead:
		return start{attempt: op.attempt + 1}, nil
	case known && c.opts.Now().Unix() < op.expires:
		return start{attempt: op.attempt, expires: op.expires}, nil
	}
	ans, err := c.read(ctx, t, set, []vfolder.OperationQuery{q})
	if err != nil {
		return start{}, err
	}
	r := ans.found[q.ID]
	if r.err != nil {
		return start{}, r.err
	}
	out := c.judge(q.ID, r.v, ans.beat)
	switch {
	case out.resend:
		next := 1
		if op, ok := c.recall(q.ID); ok {
			next = op.attempt + 1
		}
		return start{attempt: next}, nil
	case out.report:
		st := out.status
		if st.State == vfolder.ObservedFailed {
			c.remember(q.ID, operation{attempt: r.v.attempt, dead: true})
		} else {
			c.forget(q.ID)
		}
		return start{known: &st}, nil
	}
	// The attempt of the memory has expired with no state and the worker is not back: wait.
	return start{attempt: op.attempt, expires: op.expires}, nil
}

// expiry is the expiry of a request made now, cut to the expiry step.
func (c *Client) expiry() int64 {
	step := int64(c.opts.ExpiryStep / time.Second)
	return c.opts.Now().Unix()/step*step + int64(c.opts.RequestTTL/time.Second)
}

func (c *Client) remember(id string, op operation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ops[id] = op
}

func (c *Client) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.ops, id)
}

func (c *Client) recall(id string) (operation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	op, ok := c.ops[id]
	return op, ok
}

// ListOperations reads the states of the operations of queries, from the Storage Proxy that
// serves the volume of each, and verifies each. A failure of one Storage Proxy, and a state that
// does not verify, is the Err of the operations concerned and no other. An operation with no state
// that is still to be waited for is left out.
func (c *Client) ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error) {
	byTarget := map[*target][]vfolder.OperationQuery{}
	var order []*target
	var out []vfolder.Listing
	for _, q := range queries {
		t, err := c.target(q.Volume)
		if err != nil {
			out = append(out, vfolder.Listing{ID: q.ID, Err: err})
			continue
		}
		if _, ok := byTarget[t]; !ok {
			order = append(order, t)
		}
		byTarget[t] = append(byTarget[t], q)
	}
	for _, t := range order {
		set, err := c.keySet(ctx, t)
		if err != nil {
			out = append(out, failedAll(byTarget[t], err)...)
			continue
		}
		for chunk := range slices.Chunk(byTarget[t], maxListOperations) {
			out = append(out, c.listChunk(ctx, t, set, chunk)...)
		}
	}
	return out, nil
}

func failedAll(queries []vfolder.OperationQuery, err error) []vfolder.Listing {
	out := make([]vfolder.Listing, 0, len(queries))
	for _, q := range queries {
		out = append(out, vfolder.Listing{ID: q.ID, Err: err})
	}
	return out
}

// listChunk asks one Storage Proxy about the operations of queries, and judges each state.
func (c *Client) listChunk(ctx context.Context, t *target, set keySet, queries []vfolder.OperationQuery) []vfolder.Listing {
	ans, err := c.read(ctx, t, set, queries)
	if err != nil {
		return failedAll(queries, err)
	}
	out := make([]vfolder.Listing, 0, len(queries))
	for _, q := range queries {
		r := ans.found[q.ID]
		if r.err != nil {
			out = append(out, vfolder.Listing{ID: q.ID, Err: r.err})
			continue
		}
		o := c.judge(q.ID, r.v, ans.beat)
		switch {
		case o.resend:
			out = append(out, vfolder.Listing{ID: q.ID, Resend: true})
		case o.report:
			if o.final {
				c.forget(q.ID)
			}
			out = append(out, vfolder.Listing{ID: q.ID, Status: o.status})
		}
	}
	return out
}

// verified is a state that passed the verification.
type verified struct {
	status  vfolder.Status
	attempt int
	failed  bool
}

// reading is what a read found for one operation: a verified state, none (absent, or of an older
// attempt than the one requested), or the error of the state.
type reading struct {
	v   *verified
	err error
}

// answer is what a read got: the reading of each operation that has a state, and the heartbeat of
// the Storage Proxy worker.
type answer struct {
	found map[string]reading
	beat  time.Time
}

// read asks one Storage Proxy for the states of the operations of queries and verifies each: the
// state is of the operation asked, of this Storage Proxy and of the volume of its query, and its
// signature is made with a worker key. It also returns the heartbeat of the Storage Proxy worker.
// An error is the failure of the whole answer. A state that does not verify is the error of its own
// operation. A state of an older attempt than the one remembered is not reported yet and is left
// out; a state of a newer attempt is the one of an attempt requested before the memory was lost, and
// is adopted.
func (c *Client) read(ctx context.Context, t *target, set keySet, queries []vfolder.OperationQuery) (answer, error) {
	ids := make([]string, 0, len(queries))
	volumes := make(map[string]string, len(queries))
	for _, q := range queries {
		ids = append(ids, q.ID)
		volumes[q.ID] = q.Volume
	}
	body, err := json.Marshal(struct {
		OperationIDs []string `json:"operation_ids"`
	}{ids})
	if err != nil {
		return answer{}, fmt.Errorf("encode the operation ids: %w", err)
	}
	res, err := c.call(ctx, t, pathListOperations, body)
	if err != nil {
		return answer{}, err
	}
	if res.status != http.StatusOK {
		return answer{}, res.failure(t, "the list of operations")
	}
	var list struct {
		Operations []json.RawMessage      `json:"operations"`
		Heartbeat  storageproxy.Heartbeat `json:"heartbeat"`
	}
	if err := json.Unmarshal(res.body, &list); err != nil {
		return answer{}, fmt.Errorf("read the list of operations of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if list.Heartbeat.UpdatedAt.IsZero() {
		return answer{}, fmt.Errorf("the list of operations of the Storage Proxy %s has no heartbeat", t.cfg.Name)
	}
	found := make(map[string]reading, len(queries))
	for _, raw := range list.Operations {
		var head struct {
			OperationID string `json:"operation_id"`
		}
		if json.Unmarshal(raw, &head) != nil {
			return answer{}, fmt.Errorf("a state of the Storage Proxy %s is not a JSON object", t.cfg.Name)
		}
		volume, asked := volumes[head.OperationID]
		if !asked {
			return answer{}, fmt.Errorf("the Storage Proxy %s returned the state of %q, which was not asked for", t.cfg.Name, head.OperationID)
		}
		if _, dup := found[head.OperationID]; dup {
			found[head.OperationID] = reading{err: fmt.Errorf("the Storage Proxy %s returned two states of %s", t.cfg.Name, head.OperationID)}
			continue
		}
		found[head.OperationID] = c.verify(t, set, raw, vfolder.OperationQuery{ID: head.OperationID, Volume: volume})
	}
	return answer{found: found, beat: list.Heartbeat.UpdatedAt}, nil
}

func (c *Client) verify(t *target, set keySet, raw []byte, q vfolder.OperationQuery) reading {
	id, volume := q.ID, q.Volume
	peek, err := set.verifier.ParseState(raw)
	if err != nil {
		return reading{err: fmt.Errorf("the state of %s of the Storage Proxy %s: %w", id, t.cfg.Name, err)}
	}
	st, err := set.verifier.VerifyState(raw, storageproxy.ExpectedState{
		FileID:         storageproxy.FileID{OperationID: id, Attempt: peek.Attempt},
		StorageProxyID: t.cfg.ID, Volume: volume,
	})
	if err != nil {
		return reading{err: fmt.Errorf("the state of %s of the Storage Proxy %s: %w", id, t.cfg.Name, err)}
	}
	if last, ok := c.recall(id); ok && st.Attempt < last.attempt {
		return reading{}
	}
	status, err := statusOf(st)
	if err != nil {
		return reading{err: err}
	}
	return reading{v: &verified{status: status, attempt: st.Attempt, failed: st.State == storageproxy.StateFailed}}
}

// outcome is what the state of an operation, with the memory and the heartbeat, comes to: a status
// to report (final when the operation is over), or a request of the next attempt, or nothing.
type outcome struct {
	status vfolder.Status
	report bool
	final  bool
	resend bool
}

// judge decides what the state v of the operation id (nil when none) and the heartbeat mean, and
// updates the memory. A running state is reported and its attempt remembered. A succeeded state,
// and a failed state with a code the next attempt does not fix, are reported as final. A failed
// state with a code it fixes makes the attempt dead, and the operation is to be requested again.
// With no state, the request is asked again when nothing is known of the operation (the memory is
// lost) or its attempt is dead, and when the request of the attempt has expired and the heartbeat
// is later than the expiry, so the Storage Proxy worker was alive and left it unrun.
func (c *Client) judge(id string, v *verified, beat time.Time) outcome {
	op, known := c.recall(id)
	if v != nil {
		switch {
		case !v.failed && v.status.State == vfolder.ObservedSucceeded:
			return outcome{status: v.status, report: true, final: true}
		case !v.failed:
			expires := op.expires
			if !known || op.attempt != v.attempt {
				expires = c.opts.Now().Add(c.opts.RequestTTL).Unix()
			}
			c.remember(id, operation{attempt: v.attempt, expires: expires})
			return outcome{status: v.status, report: true}
		case transient(v.status.Code):
			c.remember(id, operation{attempt: v.attempt, dead: true})
			return outcome{resend: true}
		}
		return outcome{status: v.status, report: true, final: true}
	}
	switch {
	case !known:
		return outcome{resend: true}
	case op.dead:
		return outcome{resend: true}
	case c.opts.Now().Unix() >= op.expires && beat.Unix() >= op.expires:
		c.remember(id, operation{attempt: op.attempt, dead: true})
		return outcome{resend: true}
	}
	return outcome{}
}

// statusOf converts a verified state to the status of the Machine. A succeeded create or clone
// has the relative path of the folder.
func statusOf(st storageproxy.OperationState) (vfolder.Status, error) {
	out := vfolder.Status{ID: st.OperationID, Code: st.ErrorCode, Message: st.Message, RelativePath: st.RelativePath}
	switch st.State {
	case storageproxy.StateRunning:
		out.State = vfolder.ObservedRunning
	case storageproxy.StateSucceeded:
		out.State = vfolder.ObservedSucceeded
		parts, err := storageproxy.ParseOperationID(st.OperationID)
		if err != nil {
			return vfolder.Status{}, err
		}
		if parts.Operation != storageproxy.OperationPurgeFolder && st.RelativePath == "" {
			return vfolder.Status{}, fmt.Errorf("the state of %s succeeded with no relative path", st.OperationID)
		}
	case storageproxy.StateFailed:
		out.State = vfolder.ObservedFailed
	default:
		return vfolder.Status{}, fmt.Errorf("the state of %s is %q", st.OperationID, st.State)
	}
	return out, nil
}

// keySet returns the keys of the Storage Proxy, read again after KeyRefresh. The read is outside
// the lock of the target. A read that fails leaves the keys read before in use.
func (c *Client) keySet(ctx context.Context, t *target) (keySet, error) {
	cur, at := t.cached()
	if cur.verifier != nil && c.opts.Now().Sub(at) < c.opts.KeyRefresh {
		return cur, nil
	}
	fresh, err := c.loadKeys(ctx, t)
	if err != nil {
		if cur.verifier != nil {
			return cur, nil
		}
		return keySet{}, err
	}
	t.store(fresh, c.opts.Now())
	return fresh, nil
}

func (c *Client) loadKeys(ctx context.Context, t *target) (keySet, error) {
	keys, err := c.keys.WorkerKeys(ctx, t.cfg.ID)
	if err != nil {
		return keySet{}, fmt.Errorf("read the worker keys of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if len(keys) == 0 {
		return keySet{}, fmt.Errorf("the Storage Proxy %s has no worker key", t.cfg.Name)
	}
	verifier, err := storageproxy.NewVerifier(keys, c.opts.Contract)
	if err != nil {
		return keySet{}, fmt.Errorf("the worker keys of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	signer := slices.MaxFunc(keys, func(a, b storageproxy.Key) int { return cmp.Compare(a.Version(), b.Version()) })
	return keySet{signer: signer, verifier: verifier}, nil
}

// problem is the part of an application/problem+json body the Client reads.
type problem struct {
	code string
	msg  string
}

type response struct {
	status  int
	body    []byte
	problem problem
}

// failure is the error of a response that is not the expected one. It names the status and the
// problem, never the token.
func (r response) failure(t *target, what string) error {
	detail := cmp.Or(r.problem.msg, r.problem.code, http.StatusText(r.status))
	return fmt.Errorf("the Storage Proxy %s answered %d to %s: %s", t.cfg.Name, r.status, what, detail)
}

// checkAccepted checks the body of a 202: the operation id and the attempt are the request's, and
// the heartbeat of the Storage Proxy worker is there.
func (r response) checkAccepted(t *target, id string, attempt int) error {
	var a struct {
		OperationID string                 `json:"operation_id"`
		Attempt     int                    `json:"attempt"`
		Heartbeat   storageproxy.Heartbeat `json:"heartbeat"`
	}
	if err := json.Unmarshal(r.body, &a); err != nil {
		return fmt.Errorf("read the answer of the Storage Proxy %s to the request %s: %w", t.cfg.Name, id, err)
	}
	if a.OperationID != id || a.Attempt != attempt || a.Heartbeat.UpdatedAt.IsZero() {
		return fmt.Errorf("the Storage Proxy %s accepted %q attempt %d with no heartbeat or for another request, want %q attempt %d", t.cfg.Name, a.OperationID, a.Attempt, id, attempt)
	}
	return nil
}

// call posts body to the path of the Storage Proxy with the component token and reads the
// response, at most MaxResponseBytes of it.
func (c *Client) call(ctx context.Context, t *target, path string, body []byte) (response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.cfg.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return response{}, fmt.Errorf("build the request to the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	req.Header.Set("Authorization", "Bearer "+t.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, application/problem+json")
	resp, err := c.opts.HTTPClient.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("the Storage Proxy %s did not answer: %w", t.cfg.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.opts.MaxResponseBytes+1))
	if err != nil {
		return response{}, fmt.Errorf("read the answer of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if int64(len(data)) > c.opts.MaxResponseBytes {
		return response{}, fmt.Errorf("the answer of the Storage Proxy %s is over %d bytes", t.cfg.Name, c.opts.MaxResponseBytes)
	}
	res := response{status: resp.StatusCode, body: data}
	if resp.StatusCode >= http.StatusBadRequest {
		var pr struct {
			ErrorCode string `json:"error_code"`
			Msg       string `json:"msg"`
		}
		if json.Unmarshal(data, &pr) == nil {
			res.problem = problem{code: pr.ErrorCode, msg: pr.Msg}
		}
	}
	return res, nil
}
