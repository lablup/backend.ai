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
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

const (
	defaultTimeout           = 10 * time.Second
	defaultRequestTTL        = 30 * time.Minute
	defaultExpiryStep        = 10 * time.Minute
	defaultKeyRefresh        = time.Minute
	defaultHeartbeatInterval = 30 * time.Second
	defaultRetryBase         = 30 * time.Second
	defaultRetryMax          = 10 * time.Minute
	heartbeatMarginFactor    = 2
	defaultMaxResponseBytes  = 8 << 20

	// maxListOperations is the number of operation ids a listOperations call takes at most (the
	// Storage Proxy api contract).
	maxListOperations = 100

	// The paths of the Storage Proxy api.
	pathCreateFolder   = "/v1/folders"
	pathCloneFolder    = "/v1/folders/clone"
	pathPurgeFolder    = "/v1/folders/purge"
	pathUserDirectory  = "/v1/user-directories"
	pathListOperations = "/v1/operations/search"
)

// CodeRejected is the code of the failed status of a request the Storage Proxy api refuses with a
// 400: the same request is refused again, so it is not asked again.
const CodeRejected = "request_rejected"

// transient reports whether a failed state with the code is followed by a new attempt: the Storage
// Proxy worker did not hold the key version of the request, was interrupted, ran a newer request
// instead, or found the request expired after it claimed it. Any other code is a final answer.
func transient(code string) bool {
	switch code {
	case storageproxy.CodeUnknownKeyVersion, storageproxy.CodeInterrupted, storageproxy.CodeSuperseded, storageproxy.CodeExpired:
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

// AttemptStore keeps the attempt state of the operations (vfolder.Attempt), so a restart resumes
// from it, and so do the other Clients on the same database.
//
//   - Attempts returns the state of the ids that have one.
//   - StartAttempt writes the first state of an attempt, with its expiry. It wins, and returns
//     true, only when the operation has no state or the state is of an older attempt (N when a is
//     N+1), so of two Clients that plan one attempt only one wins. On false the Client reads the
//     state and goes on with the stored attempt and its expiry.
//   - SaveAttempt updates the state of the attempt the store holds: the dead mark, the
//     confirmation, the failures and the next time. It never changes the expiry, never clears a
//     dead mark, never lowers the failures or the next time, and leaves the state of another
//     attempt as it is.
//   - ConfirmAttempt marks the attempt answered. It leaves a dead attempt as it is, so a
//     confirmation made from an older read does not undo the dead mark.
//
// Both are an error for an operation the store does not know.
type AttemptStore interface {
	Attempts(ctx context.Context, ids []string) (map[string]vfolder.Attempt, error)
	StartAttempt(ctx context.Context, id string, a vfolder.Attempt) (bool, error)
	SaveAttempt(ctx context.Context, id string, a vfolder.Attempt) error
	ConfirmAttempt(ctx context.Context, id string, attempt int) error
}

// MemoryAttempts is an AttemptStore in memory, for the tests. Its state does not survive the
// process.
type MemoryAttempts struct {
	mu   sync.Mutex
	rows map[string]vfolder.Attempt
}

// Attempts returns the state of the ids that have one.
func (m *MemoryAttempts) Attempts(_ context.Context, ids []string) (map[string]vfolder.Attempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]vfolder.Attempt, len(ids))
	for _, id := range ids {
		if a, ok := m.rows[id]; ok {
			out[id] = a
		}
	}
	return out, nil
}

// StartAttempt writes the state when the one held is of an older attempt, or none.
func (m *MemoryAttempts) StartAttempt(_ context.Context, id string, a vfolder.Attempt) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]vfolder.Attempt{}
	}
	if old, ok := m.rows[id]; ok && old.Number >= a.Number {
		return false, nil
	}
	m.rows[id] = a
	return true, nil
}

// SaveAttempt updates the state of the attempt held, keeping its expiry.
func (m *MemoryAttempts) SaveAttempt(_ context.Context, id string, a vfolder.Attempt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.rows[id]
	if !ok {
		return fmt.Errorf("the operation %s has no attempt state", id)
	}
	if old.Number == a.Number {
		old.Dead = old.Dead || a.Dead
		old.Unconfirmed = old.Unconfirmed && a.Unconfirmed
		old.Failures = max(old.Failures, a.Failures)
		if a.NextAt.After(old.NextAt) {
			old.NextAt = a.NextAt
		}
		m.rows[id] = old
	}
	return nil
}

// ConfirmAttempt marks the attempt answered, unless it is dead.
func (m *MemoryAttempts) ConfirmAttempt(_ context.Context, id string, attempt int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.rows[id]
	if !ok {
		return fmt.Errorf("the operation %s has no attempt state", id)
	}
	if old.Number == attempt && !old.Dead {
		old.Unconfirmed = false
		m.rows[id] = old
	}
	return nil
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
	// Attempts keeps the attempt state of the operations. New requires it.
	Attempts AttemptStore
	// HeartbeatInterval is how often the Storage Proxy worker updates its heartbeat. Zero means 30s.
	HeartbeatInterval time.Duration
	// HeartbeatMargin is how far past the expiry of an unrun request the heartbeat must be before
	// the request is taken as left unrun. Zero means two HeartbeatIntervals; it is at least one.
	// The Storage Proxy worker checks the expiry again after it claims a request and writes
	// `expired` for one past it, so a request it runs is never one the Client has taken as left
	// unrun.
	HeartbeatMargin time.Duration
	// RetryBase and RetryMax bound the wait before the next attempt after a failed state the next
	// attempt fixes: RetryBase after the first, doubled for each failure of the operation (the count
	// never goes down), at most RetryMax. Zero means 30s and 10m.
	RetryBase time.Duration
	RetryMax  time.Duration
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
	o.HeartbeatInterval = cmp.Or(o.HeartbeatInterval, defaultHeartbeatInterval)
	o.HeartbeatMargin = cmp.Or(o.HeartbeatMargin, heartbeatMarginFactor*o.HeartbeatInterval)
	o.RetryBase = cmp.Or(o.RetryBase, defaultRetryBase)
	o.RetryMax = cmp.Or(o.RetryMax, defaultRetryMax)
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
	case o.HeartbeatInterval < 0 || o.RetryBase < 0 || o.RetryMax < o.RetryBase:
		return Options{}, errors.New("storage proxy: the heartbeat interval and the retry base must not be negative, and the retry max is at least the base")
	case o.HeartbeatMargin < o.HeartbeatInterval:
		return Options{}, fmt.Errorf("storage proxy: the heartbeat margin %s is less than the heartbeat interval %s", o.HeartbeatMargin, o.HeartbeatInterval)
	case o.KeyRefresh < 0 || o.MaxResponseBytes < 1:
		return Options{}, errors.New("storage proxy: key refresh and max response bytes must be positive")
	}
	return o, nil
}

// Client is the StorageProxy of the vfolder Machine that asks the Storage Proxy api: it signs each
// operation request with the worker key of the Storage Proxy and sends it with the component token,
// and it reads the states of the operations and verifies each with the worker keys. A state whose
// signature, operation id, Storage Proxy or volume is not the expected one is the error of its own
// operation, never a report. A volume no configured Storage Proxy serves is an error. Build it with
// New.
//
// The Client numbers the attempts of an operation and keeps them in the AttemptStore, written
// before the request is sent. An attempt is requested again only when the Storage Proxy has
// reported it failed with a code the next attempt fixes (after a backoff), or when its request is
// gone: it has expired, nothing claimed it, and the heartbeat of the Storage Proxy worker is later
// than the expiry by HeartbeatMargin, so the worker was alive and did not run it. While an attempt
// is not known to be dead, a request of the operation sends the same bytes again, with the expiry
// saved, and a Storage Proxy that holds other bytes under the name is taken as holding the request.
type Client struct {
	byVolume map[string]*target
	keys     KeySource
	opts     Options
}

// target is one Storage Proxy and the keys it holds.
type target struct {
	cfg Config

	mu  sync.Mutex
	set keySet
	at  time.Time

	// unanswered is set while the last call to the Storage Proxy got no answer.
	unanswered atomic.Bool
}

// cached returns the keys read last and when they were read.
func (t *target) cached() (keySet, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.set, t.at
}

// store keeps the keys read at at, unless the keys held were read later.
func (t *target) store(set keySet, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if at.Before(t.at) {
		return
	}
	t.set, t.at = set, at
}

// keySet is what the worker keys of a Storage Proxy give: the key that signs (the highest
// version) and the verifier that holds every version.
type keySet struct {
	signer   storageproxy.Key
	verifier *storageproxy.Verifier
}

// New returns the Client of the Storage Proxies in configs. A volume belongs to one of them.
func New(configs []Config, keys KeySource, opts Options) (*Client, error) {
	if keys == nil {
		return nil, errors.New("storage proxy: the key source is required")
	}
	if len(configs) == 0 {
		return nil, errors.New("storage proxy: no Storage Proxy is configured")
	}
	if opts.Attempts == nil {
		return nil, errors.New("storage proxy: the attempt store is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	c := &Client{byVolume: map[string]*target{}, keys: keys, opts: opts}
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

// LastAnswer returns the name of the Storage Proxy that serves the volume, and false when the last
// call to it got no answer. A volume no Storage Proxy serves has no name and is answered.
func (c *Client) LastAnswer(volume string) (string, bool) {
	t, ok := c.byVolume[volume]
	if !ok {
		return "", true
	}
	return t.cfg.Name, !t.unanswered.Load()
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

// CreateUserDirectory requests the creation of the directory of the user in the folder of the
// vfolder. A folder with no recorded path is reported as failed with no request.
func (c *Client) CreateUserDirectory(ctx context.Context, req vfolder.UserDirectoryRequest) (vfolder.Status, error) {
	t, err := c.target(req.Folder.VolumeName)
	if err != nil {
		return vfolder.Status{}, err
	}
	if req.Folder.RelativePath == "" {
		return refused(req.OperationID, vfolder.CodeFolderPathMissing, "the vfolder has no recorded path"), nil
	}
	return c.submit(ctx, t, pathUserDirectory, storageproxy.Request{
		OperationID: req.OperationID, Operation: storageproxy.OperationCreateUserDirectory, StorageProxyID: t.cfg.ID,
		Volume: req.Folder.VolumeName, VFolderID: req.Folder.VFolderID, QuotaScopeID: req.Folder.QuotaScopeID,
		Path: storageproxy.UserDirectoryPath(req.Folder.RelativePath, req.UserID.UUID()), RequesterUID: req.UID,
	})
}

func refused(id, code, msg string) vfolder.Status {
	return vfolder.Status{ID: id, State: vfolder.ObservedFailed, Code: code, Message: msg}
}

// start is where a request begins: the attempt to send and the expiry to send it with, whether the
// attempt is new, or the status of an operation the Storage Proxy already reports, or a wait.
type start struct {
	attempt  int
	fresh    bool
	failures int
	known    *vfolder.Status
	wait     bool
}

// attemptOf is the attempt state of an operation: the row, and whether there is one.
type attemptOf struct {
	vfolder.Attempt
	found bool
}

func (c *Client) load(ctx context.Context, ids []string) (map[string]vfolder.Attempt, error) {
	m, err := c.opts.Attempts.Attempts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the attempts of the storage operations: %w", err)
	}
	return m, nil
}

func (c *Client) confirm(ctx context.Context, id string, attempt int) error {
	if err := c.opts.Attempts.ConfirmAttempt(ctx, id, attempt); err != nil {
		return fmt.Errorf("confirm the attempt of the storage operation %s: %w", id, err)
	}
	return nil
}

func (c *Client) save(ctx context.Context, id string, a vfolder.Attempt) error {
	if err := c.opts.Attempts.SaveAttempt(ctx, id, a); err != nil {
		return fmt.Errorf("save the attempt of the storage operation %s: %w", id, err)
	}
	return nil
}

// submit signs the request and sends it, for the attempt plan names. The attempt and its expiry
// are saved before the request goes out, so a restart, and a request whose answer is lost, send the
// same bytes again. A Storage Proxy that holds other bytes under the name holds this request.
func (c *Client) submit(ctx context.Context, t *target, path string, r storageproxy.Request) (vfolder.Status, error) {
	set, err := c.keySet(ctx, t)
	if err != nil {
		return vfolder.Status{}, err
	}
	rows, err := c.load(ctx, []string{r.OperationID})
	if err != nil {
		return vfolder.Status{}, err
	}
	cur, found := rows[r.OperationID]
	s, err := c.plan(ctx, t, planInput{set: set, q: vfolder.OperationQuery{ID: r.OperationID, Volume: r.Volume}, cur: attemptOf{cur, found}})
	if err != nil {
		return vfolder.Status{}, err
	}
	switch {
	case s.known != nil:
		return *s.known, nil
	case s.wait:
		return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
	}
	sent := cur
	if s.fresh {
		var send bool
		sent, send, err = c.start(ctx, r.OperationID, vfolder.Attempt{Number: s.attempt, ExpiresAt: c.expiry(), Unconfirmed: true, Failures: s.failures})
		if err != nil {
			return vfolder.Status{}, err
		}
		if !send {
			return vfolder.Status{ID: r.OperationID, State: vfolder.ObservedRunning}, nil
		}
	}
	r.Attempt, r.ExpiresAt = sent.Number, sent.ExpiresAt.Unix()
	name := storageproxy.FileName(r.OperationID, r.Attempt)
	signed, err := storageproxy.Sign(set.signer, r)
	if err != nil {
		return vfolder.Status{}, fmt.Errorf("sign the request %s: %w", name, err)
	}
	body, err := signed.Encode()
	if err != nil {
		return vfolder.Status{}, fmt.Errorf("encode the request %s: %w", name, err)
	}
	res, err := c.call(ctx, t, path, body)
	if err != nil {
		return vfolder.Status{}, err
	}
	switch {
	case res.status == http.StatusAccepted:
		if err := res.checkAccepted(t, r.OperationID, r.Attempt); err != nil {
			return vfolder.Status{}, err
		}
		return c.confirmed(ctx, r.OperationID, sent)
	case res.status == http.StatusConflict && res.problem.code == storageproxy.NewRequestConflict().Code():
		// The name holds a request with other bytes: an earlier request of this attempt. It runs, or
		// its state shows, so the attempt does not advance and the expiry stays the one saved.
		return c.confirmed(ctx, r.OperationID, sent)
	case res.status == http.StatusBadRequest:
		// The same request is refused again, so the attempt is dead, as for a final failed state: a
		// request made after the owner resets the operation is the next attempt.
		sent.Dead, sent.Unconfirmed = true, false
		if err := c.save(ctx, r.OperationID, sent); err != nil {
			return vfolder.Status{}, err
		}
		return refused(r.OperationID, CodeRejected, res.failure(t, name).Error()), nil
	case res.status == http.StatusNotFound:
		return vfolder.Status{}, fmt.Errorf("%w; check that the Storage Proxy %s serves the volume %q", res.failure(t, name), t.cfg.Name, r.Volume)
	}
	return vfolder.Status{}, res.failure(t, name)
}

// start saves the first state of the attempt a before its request goes out. When another Client
// started the attempt first, the stored attempt is the one to send, with its expiry, so the request
// is the same bytes whoever sends it. The result is the attempt to send, and false when there is
// nothing to send: the stored attempt is confirmed, or dead.
func (c *Client) start(ctx context.Context, id string, a vfolder.Attempt) (vfolder.Attempt, bool, error) {
	won, err := c.opts.Attempts.StartAttempt(ctx, id, a)
	if err != nil {
		return vfolder.Attempt{}, false, fmt.Errorf("save the attempt of the storage operation %s: %w", id, err)
	}
	if won {
		return a, true, nil
	}
	rows, err := c.load(ctx, []string{id})
	if err != nil {
		return vfolder.Attempt{}, false, err
	}
	held := rows[id]
	return held, held.Number >= a.Number && !held.Dead && held.Unconfirmed, nil
}

// keep saves the attempt state judge decided: the first state of a newer attempt when the state
// held is of another attempt or none, else an update of the attempt held.
func (c *Client) keep(ctx context.Context, id string, held attemptOf, next vfolder.Attempt) error {
	if held.found && held.Number == next.Number {
		return c.save(ctx, id, next)
	}
	// A lost start is harmless: the store holds the same or a newer attempt of another Client, and the
	// next poll judges the same state again against it.
	if _, err := c.opts.Attempts.StartAttempt(ctx, id, next); err != nil {
		return fmt.Errorf("save the attempt of the storage operation %s: %w", id, err)
	}
	return nil
}

// confirmed saves that the Storage Proxy has the request of the attempt, and returns running.
func (c *Client) confirmed(ctx context.Context, id string, a vfolder.Attempt) (vfolder.Status, error) {
	if a.Unconfirmed {
		if err := c.confirm(ctx, id, a.Number); err != nil {
			return vfolder.Status{}, err
		}
	}
	return vfolder.Status{ID: id, State: vfolder.ObservedRunning}, nil
}

// planInput is what plan decides on: the keys, the operation and its attempt state.
type planInput struct {
	set keySet
	q   vfolder.OperationQuery
	cur attemptOf
}

// plan decides where the request of an operation begins. An operation with no attempt state was
// never requested (the state is saved before the first request): it begins with the first attempt.
// An attempt known dead is followed by the next one, after its backoff. A live attempt whose
// request has not expired is sent again as it was. Otherwise the Storage Proxy is asked, and its
// state of the operation decides, as judge says.
func (c *Client) plan(ctx context.Context, t *target, in planInput) (start, error) {
	now := c.opts.Now()
	a := in.cur
	switch {
	case !a.found:
		return start{attempt: 1, fresh: true}, nil
	case a.Dead:
		return c.after(a.Attempt, now), nil
	case now.Before(a.ExpiresAt):
		return start{attempt: a.Number}, nil
	}
	ans, err := c.read(ctx, t, readInput{set: in.set, queries: []vfolder.OperationQuery{in.q}, known: map[string]vfolder.Attempt{in.q.ID: a.Attempt}})
	if err != nil {
		return start{}, err
	}
	r := ans.found[in.q.ID]
	if r.err != nil {
		return start{}, r.err
	}
	out := c.judge(r.v, a, ans.beat)
	if out.next != nil {
		if err := c.keep(ctx, in.q.ID, a, *out.next); err != nil {
			return start{}, err
		}
		a = attemptOf{*out.next, true}
	}
	if out.confirm {
		if err := c.confirm(ctx, in.q.ID, a.Number); err != nil {
			return start{}, err
		}
	}
	switch {
	case out.report:
		st := out.status
		return start{known: &st}, nil
	case out.resend:
		return c.after(a.Attempt, now), nil
	}
	return start{wait: true}, nil
}

// after is the start that follows the dead attempt a: the next attempt, or a wait until its
// backoff has passed.
func (c *Client) after(a vfolder.Attempt, now time.Time) start {
	if now.Before(a.NextAt) {
		return start{wait: true}
	}
	return start{attempt: a.Number + 1, fresh: true, failures: a.Failures}
}

// expiry is the expiry of a request made now, cut to the expiry step.
func (c *Client) expiry() time.Time {
	step := int64(c.opts.ExpiryStep / time.Second)
	return time.Unix(c.opts.Now().Unix()/step*step+int64(c.opts.RequestTTL/time.Second), 0)
}

// backoff is the wait after the failures-th failed state of the operation (the count never goes
// down): RetryBase, doubled for each failure before it, at most RetryMax.
func (c *Client) backoff(failures int) time.Duration {
	d := c.opts.RetryBase
	for i := 1; i < failures && d < c.opts.RetryMax; i++ {
		d *= 2
	}
	return min(d, c.opts.RetryMax)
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

// listChunk asks one Storage Proxy about the operations of queries, and judges each state with the
// attempt state of the operation. The state judge says to keep is saved.
func (c *Client) listChunk(ctx context.Context, t *target, set keySet, queries []vfolder.OperationQuery) []vfolder.Listing {
	ids := make([]string, 0, len(queries))
	for _, q := range queries {
		ids = append(ids, q.ID)
	}
	rows, err := c.load(ctx, ids)
	if err != nil {
		return failedAll(queries, err)
	}
	ans, err := c.read(ctx, t, readInput{set: set, queries: queries, known: rows})
	if err != nil {
		return failedAll(queries, err)
	}
	now := c.opts.Now()
	out := make([]vfolder.Listing, 0, len(queries))
	for _, q := range queries {
		r := ans.found[q.ID]
		if r.err != nil {
			out = append(out, vfolder.Listing{ID: q.ID, Err: r.err})
			continue
		}
		cur, found := rows[q.ID]
		o := c.judge(r.v, attemptOf{cur, found}, ans.beat)
		if o.next != nil {
			if err := c.keep(ctx, q.ID, attemptOf{cur, found}, *o.next); err != nil {
				out = append(out, vfolder.Listing{ID: q.ID, Err: err})
				continue
			}
			cur = *o.next
		}
		if o.confirm {
			if err := c.confirm(ctx, q.ID, cur.Number); err != nil {
				out = append(out, vfolder.Listing{ID: q.ID, Err: err})
				continue
			}
		}
		switch {
		case o.resend:
			if now.Before(cur.NextAt) {
				continue
			}
			l := vfolder.Listing{ID: q.ID, Resend: true}
			if r.v != nil && r.v.status.State == vfolder.ObservedFailed {
				l.Status = r.v.status
			}
			out = append(out, l)
		case o.report:
			out = append(out, vfolder.Listing{ID: q.ID, Status: o.status})
		}
	}
	return out
}

// verified is a state that passed the verification.
type verified struct {
	status  vfolder.Status
	attempt int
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

// readInput is what a read asks: the keys, the operations, and their attempt state.
type readInput struct {
	set     keySet
	queries []vfolder.OperationQuery
	known   map[string]vfolder.Attempt
}

// read asks one Storage Proxy for the states of the operations of in.queries and verifies each: the
// state is of the operation asked, of this Storage Proxy and of the volume of its query, and its
// signature is made with a worker key. It also returns the heartbeat of the Storage Proxy worker.
// An error is the failure of the whole answer. A state that does not verify is the error of its own
// operation. A state of an older attempt than the one saved is left out; a state of a newer attempt
// was requested by another Client and is adopted: judge saves it with an estimated expiry (now plus
// the request ttl), since the expiry it was signed with is not known.
func (c *Client) read(ctx context.Context, t *target, in readInput) (answer, error) {
	ids := make([]string, 0, len(in.queries))
	volumes := make(map[string]string, len(in.queries))
	for _, q := range in.queries {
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
	found := make(map[string]reading, len(in.queries))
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
		found[head.OperationID] = c.verify(t, in, raw, vfolder.OperationQuery{ID: head.OperationID, Volume: volume})
	}
	return answer{found: found, beat: list.Heartbeat.UpdatedAt}, nil
}

func (c *Client) verify(t *target, in readInput, raw []byte, q vfolder.OperationQuery) reading {
	id, volume := q.ID, q.Volume
	peek, err := in.set.verifier.ParseState(raw)
	if err != nil {
		return reading{err: fmt.Errorf("the state of %s of the Storage Proxy %s: %w", id, t.cfg.Name, err)}
	}
	st, err := in.set.verifier.VerifyState(raw, storageproxy.ExpectedState{
		FileID:         storageproxy.FileID{OperationID: id, Attempt: peek.Attempt},
		StorageProxyID: t.cfg.ID, Volume: volume,
	})
	if err != nil {
		return reading{err: fmt.Errorf("the state of %s of the Storage Proxy %s: %w", id, t.cfg.Name, err)}
	}
	if last, ok := in.known[id]; ok && st.Attempt < last.Number {
		return reading{}
	}
	status, err := statusOf(st)
	if err != nil {
		return reading{err: err}
	}
	return reading{v: &verified{status: status, attempt: st.Attempt}}
}

// outcome is what the state of an operation, with its attempt state and the heartbeat, comes to: a
// status to report, or a request of the next attempt, or nothing. next is the attempt state to
// save, when it changes.
type outcome struct {
	status vfolder.Status
	report bool
	resend bool
	// confirm is set when the attempt held is answered: the caller calls ConfirmAttempt.
	confirm bool
	next    *vfolder.Attempt
}

// judge decides what the state v of an operation (nil when none), its attempt state and the
// heartbeat mean. It saves nothing; the caller saves next.
//
//   - A succeeded state is reported, and a failed state with a code the next attempt does not fix
//     is reported and makes the attempt dead, so the request made after it takes the next attempt.
//   - A failed state with a code the next attempt fixes makes the attempt dead and counts a
//     failure; the next attempt is not before the backoff of the failures, and the operation is to
//     be requested again.
//   - A running state is reported. The same attempt keeps its failures, and a dead attempt stays
//     dead; it is only confirmed (confirm). An attempt that is not the saved one was requested by
//     another Client: it is saved with an estimated expiry and the failures inherited.
//   - With no state: an operation with no attempt state, a dead attempt and an attempt not yet
//     confirmed are requested again. An attempt whose request has expired is dead when the
//     heartbeat is later than the expiry by the margin, so the Storage Proxy worker was alive and
//     left it unrun; before that it is waited for.
func (c *Client) judge(v *verified, a attemptOf, beat time.Time) outcome {
	now := c.opts.Now()
	if v != nil {
		cur := a.Attempt
		if !a.found || a.Number != v.attempt {
			cur = vfolder.Attempt{Number: v.attempt, ExpiresAt: now.Add(c.opts.RequestTTL), Failures: cur.Failures}
		}
		switch {
		case v.status.State == vfolder.ObservedSucceeded:
			return outcome{status: v.status, report: true}
		case v.status.State == vfolder.ObservedFailed && transient(v.status.Code):
			if !cur.Dead {
				cur.Dead, cur.Unconfirmed = true, false
				cur.Failures++
				cur.NextAt = now.Add(c.backoff(cur.Failures))
				return outcome{resend: true, next: &cur}
			}
			return outcome{resend: true}
		case v.status.State == vfolder.ObservedFailed:
			if cur.Dead {
				return outcome{status: v.status, report: true}
			}
			cur.Dead, cur.Unconfirmed = true, false
			return outcome{status: v.status, report: true, next: &cur}
		}
		switch {
		case !a.found || a.Number != v.attempt:
			// The attempt was requested by another Client: it is saved with an estimated expiry and the
			// failures inherited.
			return outcome{status: v.status, report: true, next: &cur}
		case cur.Unconfirmed && !cur.Dead:
			return outcome{status: v.status, report: true, confirm: true}
		}
		return outcome{status: v.status, report: true}
	}
	switch {
	case !a.found, a.Dead, a.Unconfirmed && now.Before(a.ExpiresAt):
		return outcome{resend: true}
	case !now.Before(a.ExpiresAt) && !beat.Before(a.ExpiresAt.Add(c.opts.HeartbeatMargin)):
		a.Dead = true
		return outcome{resend: true, next: &a.Attempt}
	}
	return outcome{}
}

// statusOf converts a verified state to the status of the Machine. A succeeded create or clone of a
// folder has the relative path of the folder; with none, it is a failed status with
// vfolder.CodePathMissing, so the operation ends and the folder is not mounted at an unknown path.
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
		if (parts.Operation == storageproxy.OperationCreateFolder || parts.Operation == storageproxy.OperationCloneFolder) && st.RelativePath == "" {
			return vfolder.Status{ID: st.OperationID, State: vfolder.ObservedFailed, Code: vfolder.CodePathMissing,
				Message: "the Storage Proxy reported the folder made with no relative path"}, nil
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
	began := c.opts.Now()
	if cur.verifier != nil && began.Sub(at) < c.opts.KeyRefresh {
		return cur, nil
	}
	fresh, err := c.loadKeys(ctx, t)
	if err != nil {
		if cur.verifier != nil {
			// The keys in use stay, and the next read waits KeyRefresh from now.
			t.store(cur, began)
			return cur, nil
		}
		return keySet{}, err
	}
	t.store(fresh, began)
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
	// timedOut is set with the error of a call that got no answer in time.
	timedOut bool
	// tooLarge is set with the error of an answer over MaxResponseBytes.
	tooLarge bool
	status   int
	body     []byte
	problem  problem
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
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, application/problem+json")
	return c.send(t, req)
}

// send sends req with the component token and reads the response, at most MaxResponseBytes of it.
func (c *Client) send(t *target, req *http.Request) (response, error) {
	req.Header.Set("Authorization", "Bearer "+t.cfg.Token)
	resp, err := c.opts.HTTPClient.Do(req)
	t.unanswered.Store(err != nil)
	if err != nil {
		// os.IsTimeout does not unwrap, so it is asked of the error as it comes.
		return response{timedOut: os.IsTimeout(err)}, fmt.Errorf("the Storage Proxy %s did not answer: %w", t.cfg.Name, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.opts.MaxResponseBytes+1))
	if err != nil {
		t.unanswered.Store(true)
		return response{timedOut: os.IsTimeout(err)}, fmt.Errorf("read the answer of the Storage Proxy %s: %w", t.cfg.Name, err)
	}
	if int64(len(data)) > c.opts.MaxResponseBytes {
		return response{tooLarge: true}, fmt.Errorf("the answer of the Storage Proxy %s is over %d bytes", t.cfg.Name, c.opts.MaxResponseBytes)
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
