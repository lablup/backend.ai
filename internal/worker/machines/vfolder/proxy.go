package vfoldermachine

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
	defaultProxyTimeout     = 10 * time.Second
	defaultRequestTTL       = 30 * time.Minute
	defaultExpiryStep       = 10 * time.Minute
	defaultKeyRefresh       = time.Minute
	defaultRequestAttempts  = 8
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

// The codes of the statuses the Proxy reports without asking the Storage Proxy.
const (
	CodeSourcePathMissing = "source_path_missing"
	CodeCloneAcrossVolume = "clone_across_volumes"
)

// ProxyConfig is one Storage Proxy as the config of the Manager worker names it.
type ProxyConfig struct {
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
func (c ProxyConfig) String() string {
	return fmt.Sprintf("ProxyConfig{id: %s, name: %s, url: %s, volumes: %v (token hidden)}", c.ID, c.Name, c.URL, c.Volumes)
}

// GoString is String.
func (c ProxyConfig) GoString() string { return c.String() }

// KeySource reads the worker keys of a Storage Proxy: every version it accepts.
type KeySource interface {
	WorkerKeys(ctx context.Context, proxy uuid.UUID) ([]storageproxy.Key, error)
}

// ProxyOptions tune the Proxy. A zero field takes its default.
type ProxyOptions struct {
	// HTTPClient sends the requests. Nil is a client with Timeout.
	HTTPClient *http.Client
	// Timeout is the time limit of a call of the default client. Zero means 10s.
	Timeout time.Duration
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
	// RequestTTL is how long a request lives. Zero means 30m. It is at least twice ExpiryStep and
	// at most Contract.MaxRequestTTL.
	RequestTTL time.Duration
	// ExpiryStep is the step the expiry of a request is cut to, so a request made again in the same
	// step has the same bytes and the Storage Proxy takes it as the same request. Zero means 10m.
	ExpiryStep time.Duration
	// KeyRefresh is how long the keys of a Storage Proxy are used before they are read again, so a
	// rotation reaches a running worker. Zero means 1m.
	KeyRefresh time.Duration
	// RequestAttempts is the number of attempt numbers one request tries when the Storage Proxy
	// answers that other bytes exist under the file name. Zero means 8.
	RequestAttempts int
	// MaxResponseBytes is the size of the largest response read. Zero means 8 MiB.
	MaxResponseBytes int64
	// Contract is the checks of the Storage Proxy files (the longest request ttl, the largest file).
	Contract storageproxy.Options
}

func (o ProxyOptions) complete() (ProxyOptions, error) {
	c, err := o.Contract.Complete()
	if err != nil {
		return ProxyOptions{}, err
	}
	o.Contract = c
	o.Timeout = cmp.Or(o.Timeout, defaultProxyTimeout)
	o.RequestTTL = cmp.Or(o.RequestTTL, defaultRequestTTL)
	o.ExpiryStep = cmp.Or(o.ExpiryStep, defaultExpiryStep)
	o.KeyRefresh = cmp.Or(o.KeyRefresh, defaultKeyRefresh)
	o.RequestAttempts = cmp.Or(o.RequestAttempts, defaultRequestAttempts)
	o.MaxResponseBytes = cmp.Or(o.MaxResponseBytes, defaultMaxResponseBytes)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: o.Timeout}
	}
	switch {
	case o.ExpiryStep < time.Second || o.ExpiryStep%time.Second != 0:
		return ProxyOptions{}, fmt.Errorf("storage proxy: expiry step %s is not a whole number of seconds", o.ExpiryStep)
	case o.RequestTTL < 2*o.ExpiryStep || o.RequestTTL%time.Second != 0:
		return ProxyOptions{}, fmt.Errorf("storage proxy: request ttl %s is not at least twice the expiry step %s, in whole seconds", o.RequestTTL, o.ExpiryStep)
	case o.RequestTTL > o.Contract.MaxRequestTTL:
		return ProxyOptions{}, fmt.Errorf("storage proxy: request ttl %s is over the longest ttl %s", o.RequestTTL, o.Contract.MaxRequestTTL)
	case o.KeyRefresh < 0 || o.RequestAttempts < 1 || o.MaxResponseBytes < 1:
		return ProxyOptions{}, errors.New("storage proxy: key refresh, request attempts and max response bytes must be positive")
	}
	return o, nil
}

// Proxy is the StorageProxy of the Machine that asks the Storage Proxy api: it signs each
// operation request with the worker key of the Storage Proxy and sends it with the component
// token, and it reads the states of the operations and verifies each with the worker keys. A state
// whose signature, operation id, attempt, Storage Proxy or volume is not the expected one is an
// error, never a report. Build it with NewProxy.
type Proxy struct {
	byVolume map[string]*target
	keys     KeySource
	opts     ProxyOptions

	mu       sync.Mutex
	attempts map[string]attempt
}

// target is one Storage Proxy and the keys it holds.
type target struct {
	cfg ProxyConfig

	mu  sync.Mutex
	set keySet
	at  time.Time
}

// keySet is what the worker keys of a Storage Proxy give: the key that signs (the highest
// version) and the verifier that holds every version.
type keySet struct {
	signer   storageproxy.Key
	verifier *storageproxy.Verifier
}

// attempt is the attempt number the Proxy last used for an operation and whether it saw it fail.
type attempt struct {
	n      int
	failed bool
}

// NewProxy returns the Proxy of the Storage Proxies in configs. A volume belongs to one of them.
func NewProxy(configs []ProxyConfig, keys KeySource, opts ProxyOptions) (*Proxy, error) {
	if keys == nil {
		return nil, errors.New("storage proxy: the key source is required")
	}
	if len(configs) == 0 {
		return nil, errors.New("storage proxy: no Storage Proxy is configured")
	}
	opts, err := opts.complete()
	if err != nil {
		return nil, err
	}
	p := &Proxy{byVolume: map[string]*target{}, keys: keys, opts: opts, attempts: map[string]attempt{}}
	for _, c := range configs {
		if err := c.Validate(); err != nil {
			return nil, err
		}
		t := &target{cfg: c}
		for _, v := range c.Volumes {
			if other, dup := p.byVolume[v]; dup {
				return nil, fmt.Errorf("storage proxy: volume %q is served by both %q and %q", v, other.cfg.Name, c.Name)
			}
			p.byVolume[v] = t
		}
	}
	return p, nil
}

// Validate checks the config: an id, an absolute http or https address, a token, a uid that is not
// 0 and at least one volume.
func (c ProxyConfig) Validate() error {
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

// Serves reports whether a Storage Proxy serves the volume.
func (p *Proxy) Serves(volume string) bool {
	_, ok := p.byVolume[volume]
	return ok
}

func (p *Proxy) target(volume string) (*target, error) {
	t, ok := p.byVolume[volume]
	if !ok {
		return nil, fmt.Errorf("no Storage Proxy serves the volume %q", volume)
	}
	return t, nil
}

// CreateFolder requests the creation of the folder.
func (p *Proxy) CreateFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	t, err := p.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	return p.submit(ctx, t, pathCreateFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationCreateFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, QuotaScopeID: req.Folder.QuotaScopeID,
		Limit: req.MaxQuotaScopeSize, RequesterUID: t.cfg.RequesterUID,
	})
}

// CloneFolder requests the copy of the folder of the source. A source with no recorded path, or on
// another volume, is reported as failed with no request.
func (p *Proxy) CloneFolder(ctx context.Context, req vfolder.CloneRequest) (vfolder.Status, error) {
	t, err := p.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	switch {
	case req.Source.RelativePath == "":
		return refused(req.OperationID, CodeSourcePathMissing, "the source folder has no recorded path"), nil
	case req.Source.VolumeName != req.Folder.VolumeName:
		return refused(req.OperationID, CodeCloneAcrossVolume, "the source folder is on another volume"), nil
	}
	return p.submit(ctx, t, pathCloneFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationCloneFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, QuotaScopeID: req.Folder.QuotaScopeID,
		CloneSource: req.Source.RelativePath, Limit: req.MaxQuotaScopeSize, RequesterUID: t.cfg.RequesterUID,
	})
}

// PurgeFolder requests the deletion of the folder. A folder with no recorded path has nothing to
// delete and succeeds with no request.
func (p *Proxy) PurgeFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	t, err := p.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	if req.Folder.RelativePath == "" {
		return vfolder.Status{ID: req.OperationID, State: vfolder.ObservedSucceeded}, nil
	}
	return p.submit(ctx, t, pathPurgeFolder, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationPurgeFolder, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, Path: req.Folder.RelativePath,
	})
}

func refused(id, code, msg string) vfolder.Status {
	return vfolder.Status{ID: id, State: vfolder.ObservedFailed, Code: code, Message: msg}
}

// submit signs the request and sends it. It starts from the attempt number the Proxy used last:
// the next one after a failed attempt, and the first one for an operation the Proxy has not seen,
// unless the Storage Proxy already holds a state of it, which is then the answer. An answer that
// other bytes exist under the file name takes the next attempt number.
func (p *Proxy) submit(ctx context.Context, t *target, path string, r storageproxy.Request) (vfolder.Status, error) {
	set, err := p.keySet(ctx, t)
	if err != nil {
		return vfolder.Status{}, err
	}
	start, err := p.firstAttempt(ctx, t, set, r)
	if err != nil {
		return vfolder.Status{}, err
	}
	if start.known != nil {
		return *start.known, nil
	}
	for i := range p.opts.RequestAttempts {
		r.Attempt = start.n + i
		r.ExpiresAt = p.expiry()
		signed, err := storageproxy.Sign(set.signer, r)
		if err != nil {
			return vfolder.Status{}, fmt.Errorf("sign the request %s: %w", storageproxy.FileName(r.OperationID, r.Attempt), err)
		}
		body, err := signed.Encode()
		if err != nil {
			return vfolder.Status{}, fmt.Errorf("encode the request %s: %w", storageproxy.FileName(r.OperationID, r.Attempt), err)
		}
		res, err := p.call(ctx, t, path, body)
		if err != nil {
			return vfolder.Status{}, err
		}
		switch {
		case res.status == http.StatusAccepted:
			p.remember(r.OperationID, r.Attempt, false)
			return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
		case res.status == http.StatusConflict && res.problem.code == storageproxy.NewRequestConflict().Code():
			continue
		}
		return vfolder.Status{}, res.failure(t, storageproxy.FileName(r.OperationID, r.Attempt))
	}
	return vfolder.Status{}, fmt.Errorf("the Storage Proxy %s holds other bytes under the file names of %s from attempt %d to %d", t.cfg.Name, r.OperationID, start.n, start.n+p.opts.RequestAttempts-1)
}

// expiry is the expiry of a request made now, cut to the expiry step.
func (p *Proxy) expiry() int64 {
	step := int64(p.opts.ExpiryStep / time.Second)
	return p.opts.Now().Unix()/step*step + int64(p.opts.RequestTTL/time.Second)
}

func (p *Proxy) remember(id string, n int, failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attempts[id] = attempt{n: n, failed: failed}
}

func (p *Proxy) recall(id string) (attempt, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	a, ok := p.attempts[id]
	return a, ok
}

// start is where a request begins: the attempt number to try first, or the status of an operation
// the Storage Proxy already reports, which is not requested again.
type start struct {
	n     int
	known *vfolder.Status
}

// firstAttempt returns where the request of r begins. For an operation the Proxy has not seen
// (a restart) it asks the Storage Proxy: a failed latest attempt is followed by the next number,
// and another state is returned as the status.
func (p *Proxy) firstAttempt(ctx context.Context, t *target, set keySet, r storageproxy.Request) (start, error) {
	if a, ok := p.recall(r.OperationID); ok {
		if a.failed {
			return start{n: a.n + 1}, nil
		}
		return start{n: a.n}, nil
	}
	states, err := p.fetch(ctx, t, set, []vfolder.OperationQuery{{ID: r.OperationID, Volume: r.Volume}})
	if err != nil {
		return start{}, err
	}
	if len(states) == 0 {
		return start{n: 1}, nil
	}
	st := states[0]
	if st.failed {
		return start{n: st.attempt + 1}, nil
	}
	return start{n: st.attempt, known: &st.status}, nil
}

// ListOperations reads the states of the operations of queries, from the Storage Proxy that
// serves the volume of each, and verifies each. A state that does not verify is an error.
func (p *Proxy) ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Status, error) {
	byTarget := map[*target][]vfolder.OperationQuery{}
	var order []*target
	for _, q := range queries {
		t, err := p.target(q.Volume)
		if err != nil {
			return nil, err
		}
		if _, ok := byTarget[t]; !ok {
			order = append(order, t)
		}
		byTarget[t] = append(byTarget[t], q)
	}
	out := make([]vfolder.Status, 0, len(queries))
	for _, t := range order {
		set, err := p.keySet(ctx, t)
		if err != nil {
			return nil, err
		}
		for chunk := range slices.Chunk(byTarget[t], maxListOperations) {
			states, err := p.fetch(ctx, t, set, chunk)
			if err != nil {
				return nil, err
			}
			for _, s := range states {
				out = append(out, s.status)
			}
		}
	}
	return out, nil
}

// verified is a state that passed the verification.
type verified struct {
	status  vfolder.Status
	attempt int
	failed  bool
}

// fetch asks one Storage Proxy for the states of the operations of queries and verifies each with
// the expected state: the attempt the Proxy requested last (or, for an operation it has not seen,
// the attempt the state names, which the signature covers), the storage proxy id and the volume
// of the query. A state of an older attempt than the requested one is not reported yet and is
// left out.
func (p *Proxy) fetch(ctx context.Context, t *target, set keySet, queries []vfolder.OperationQuery) ([]verified, error) {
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
		return nil, fmt.Errorf("encode the operation ids: %w", err)
	}
	res, err := p.call(ctx, t, pathListOperations, body)
	if err != nil {
		return nil, err
	}
	if res.status != http.StatusOK {
		return nil, res.failure(t, "the list of operations")
	}
	var list struct {
		Operations []json.RawMessage `json:"operations"`
	}
	if err := json.Unmarshal(res.body, &list); err != nil {
		return nil, fmt.Errorf("read the list of operations of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	out := make([]verified, 0, len(list.Operations))
	for _, raw := range list.Operations {
		v, ok, err := p.verify(t, set, raw, volumes)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, v)
		}
	}
	return out, nil
}

func (p *Proxy) verify(t *target, set keySet, raw []byte, volumes map[string]string) (verified, bool, error) {
	peek, err := set.verifier.ParseState(raw)
	if err != nil {
		return verified{}, false, fmt.Errorf("a state of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	volume, asked := volumes[peek.OperationID]
	if !asked {
		return verified{}, false, fmt.Errorf("the Storage Proxy %s returned the state of %s, which was not asked for", t.cfg.Name, peek.OperationID)
	}
	want := storageproxy.ExpectedState{
		FileID:         storageproxy.FileID{OperationID: peek.OperationID, Attempt: peek.Attempt},
		StorageProxyID: t.cfg.ID, Volume: volume,
	}
	if last, ok := p.recall(peek.OperationID); ok {
		if peek.Attempt < last.n {
			return verified{}, false, nil
		}
		want.Attempt = last.n
	}
	st, err := set.verifier.VerifyState(raw, want)
	if err != nil {
		return verified{}, false, fmt.Errorf("the state of %s of the Storage Proxy %s: %w", peek.OperationID, t.cfg.Name, err)
	}
	status, err := statusOf(st)
	if err != nil {
		return verified{}, false, err
	}
	failed := st.State == storageproxy.StateFailed
	p.remember(st.OperationID, st.Attempt, failed)
	return verified{status: status, attempt: st.Attempt, failed: failed}, true, nil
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

// keySet returns the keys of the Storage Proxy, read again after KeyRefresh.
func (p *Proxy) keySet(ctx context.Context, t *target) (keySet, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.set.verifier != nil && p.opts.Now().Sub(t.at) < p.opts.KeyRefresh {
		return t.set, nil
	}
	keys, err := p.keys.WorkerKeys(ctx, t.cfg.ID)
	if err != nil {
		return keySet{}, fmt.Errorf("read the worker keys of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if len(keys) == 0 {
		return keySet{}, fmt.Errorf("the Storage Proxy %s has no worker key", t.cfg.Name)
	}
	verifier, err := storageproxy.NewVerifier(keys, p.opts.Contract)
	if err != nil {
		return keySet{}, fmt.Errorf("the worker keys of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	signer := slices.MaxFunc(keys, func(a, b storageproxy.Key) int { return cmp.Compare(a.Version(), b.Version()) })
	t.set, t.at = keySet{signer: signer, verifier: verifier}, p.opts.Now()
	return t.set, nil
}

// problem is the part of an application/problem+json body the Proxy reads.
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

// call posts body to the path of the Storage Proxy with the component token and reads the
// response, at most MaxResponseBytes of it.
func (p *Proxy) call(ctx context.Context, t *target, path string, body []byte) (response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.cfg.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return response{}, fmt.Errorf("build the request to the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	req.Header.Set("Authorization", "Bearer "+t.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, application/problem+json")
	resp, err := p.opts.HTTPClient.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("the Storage Proxy %s did not answer: %w", t.cfg.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, p.opts.MaxResponseBytes+1))
	if err != nil {
		return response{}, fmt.Errorf("read the answer of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if int64(len(data)) > p.opts.MaxResponseBytes {
		return response{}, fmt.Errorf("the answer of the Storage Proxy %s is over %d bytes", t.cfg.Name, p.opts.MaxResponseBytes)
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

// Mux sends the requests of the volumes a Storage Proxy serves to the Proxy and the others to the
// Fallback.
type Mux struct {
	Proxy    *Proxy
	Fallback StorageProxy
}

func (m Mux) pick(volume string) StorageProxy {
	if m.Proxy != nil && m.Proxy.Serves(volume) {
		return m.Proxy
	}
	return m.Fallback
}

// CreateFolder asks the one that serves the volume.
func (m Mux) CreateFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	return m.pick(req.Folder.VolumeName).CreateFolder(ctx, req)
}

// CloneFolder asks the one that serves the volume.
func (m Mux) CloneFolder(ctx context.Context, req vfolder.CloneRequest) (vfolder.Status, error) {
	return m.pick(req.Folder.VolumeName).CloneFolder(ctx, req)
}

// PurgeFolder asks the one that serves the volume.
func (m Mux) PurgeFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error) {
	return m.pick(req.Folder.VolumeName).PurgeFolder(ctx, req)
}

// ListOperations asks each one for the operations of its volumes.
func (m Mux) ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Status, error) {
	var served, other []vfolder.OperationQuery
	for _, q := range queries {
		if m.Proxy != nil && m.Proxy.Serves(q.Volume) {
			served = append(served, q)
		} else {
			other = append(other, q)
		}
	}
	var out []vfolder.Status
	if len(served) > 0 {
		st, err := m.Proxy.ListOperations(ctx, served)
		if err != nil {
			return nil, err
		}
		out = append(out, st...)
	}
	if len(other) > 0 {
		st, err := m.Fallback.ListOperations(ctx, other)
		if err != nil {
			return nil, err
		}
		out = append(out, st...)
	}
	return out, nil
}
