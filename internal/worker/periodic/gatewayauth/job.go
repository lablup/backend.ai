package gatewayauthjob

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// Name is the lease of the job.
const Name = "ingress_gateway_auth"

const (
	defaultInterval    = 15 * time.Second
	defaultRotateAfter = 7 * 24 * time.Hour
	defaultGrace       = time.Minute
	defaultCallTimeout = 10 * time.Second
)

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 15s.
	Interval time.Duration
	// RotateAfter is the age from which an applied token is replaced. Default 7 days.
	RotateAfter time.Duration
	// Grace is how long the settings of a Gateway stay after it became unused, and the old tokens
	// after the new one is applied. Default 1m.
	Grace time.Duration
	// CallTimeout limits one request to a cluster. Default 10s.
	CallTimeout time.Duration
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.RotateAfter < 0 || o.Grace < 0 || o.CallTimeout < 0 {
		return Options{}, fmt.Errorf("gateway auth options must not be negative: %+v", o)
	}
	o.Interval = orDefault(o.Interval, defaultInterval)
	o.RotateAfter = orDefault(o.RotateAfter, defaultRotateAfter)
	o.Grace = orDefault(o.Grace, defaultGrace)
	o.CallTimeout = orDefault(o.CallTimeout, defaultCallTimeout)
	return o, nil
}

func orDefault(v, def time.Duration) time.Duration {
	if v == 0 {
		return def
	}
	return v
}

// API is the Service of the Manager api the Gateways check their requests with. The zero value is
// none: no settings are written.
type API struct {
	Service string
	Port    int32
}

// Store is what the job reads and saves; `store/worker/gatewayauth` implements it.
type Store interface {
	Targets(ctx context.Context, rotateAfter time.Duration) ([]gatewayauth.Target, error)
	IssueToken(ctx context.Context, target gatewayauth.Target, hash []byte) (bool, error)
	SetState(ctx context.Context, w gatewayauth.Write) (bool, error)
	MarkUnused(ctx context.Context) error
	Unused(ctx context.Context, unusedFor time.Duration) ([]gatewayauth.Record, error)
	SetUnusedReason(ctx context.Context, at gatewayauth.Location, reason string) error
	Forget(ctx context.Context, at gatewayauth.Location) error
	DeleteOldTokens(ctx context.Context, appliedFor time.Duration) (int, error)
	PublicFrontends(ctx context.Context, at gatewayauth.Location) (gatewayauth.Deletion, error)
	Deletable(ctx context.Context, at gatewayauth.Location) (bool, error)
}

// Leases reads the leases; `store/worker/lease` implements it.
type Leases interface {
	Held(ctx context.Context, name, holder string) (bool, error)
}

// Runtimes finds the runtime of an execution environment; `environment.Registry` implements it.
type Runtimes interface {
	Loaded() bool
	Lookup(id entity.ExecutionEnvironmentID) (environment.Registered, bool)
}

// Deps are what the job is built from.
type Deps struct {
	Store    Store
	Runtimes Runtimes
	Leases   Leases
	Clock    reconcile.Clock
	API      API
	// Holder names this server in the leases.
	Holder string
}

// Job keeps the settings of the Gateways. Build it with New. One Run or Once runs at a time.
type Job struct {
	deps Deps
	opts Options
	// tokens are the texts of the tokens this server issued, by the Gateway.
	tokens map[gatewayauth.Location]gatewayauth.Token
	// stalled are the execution environments a request timed out on during the running pass.
	stalled map[entity.ExecutionEnvironmentID]bool
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Runtimes == nil || deps.Leases == nil || deps.Clock == nil || deps.Holder == "" {
		return nil, errors.New("gateway auth job: store, runtimes, leases, clock and holder are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts, tokens: map[gatewayauth.Location]gatewayauth.Token{}}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "ingress gateway auth" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "keep the settings of the Gateways failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.deps.Clock.After(j.opts.Interval):
		}
	}
}

// Once makes one pass. It does nothing before the execution environments are read.
func (j *Job) Once(ctx context.Context) error {
	if !j.deps.Runtimes.Loaded() {
		return nil
	}
	targets, err := j.deps.Store.Targets(ctx, j.opts.RotateAfter)
	if err != nil {
		return err
	}
	j.stalled = map[entity.ExecutionEnvironmentID]bool{}
	for _, t := range targets {
		if err := j.keep(ctx, t); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "keep the settings of the Gateway failed",
				"ingress_gateway", t.IngressGatewayID, "gateway", t.Location.Name, "error", err)
		}
	}
	j.forgetTokens(targets)
	if err := j.deps.Store.MarkUnused(ctx); err != nil {
		return err
	}
	if err := j.removeUnused(ctx); err != nil {
		return err
	}
	_, err = j.deps.Store.DeleteOldTokens(ctx, j.opts.Grace)
	return err
}

// forgetTokens drops the tokens of the Gateways no authenticated ingress gateway uses.
func (j *Job) forgetTokens(targets []gatewayauth.Target) {
	used := make(map[gatewayauth.Location]bool, len(targets))
	for _, t := range targets {
		used[t.Location] = true
	}
	for at := range j.tokens {
		if !used[at] {
			delete(j.tokens, at)
		}
	}
}

// settings is the Gateway of one target during a pass.
type settings struct {
	target gatewayauth.Target
	// hash is the one of the record of the ingress gateway, nil with none.
	hash []byte
	// state and reason are the saved ones, empty with no record of the ingress gateway.
	state  gatewayauth.State
	reason string

	runtime environment.GatewayAuthRuntime
}

func newSettings(t gatewayauth.Target) *settings {
	s := &settings{target: t}
	if r := t.Record; r != nil && r.IngressGatewayID != nil && *r.IngressGatewayID == t.IngressGatewayID {
		s.hash, s.state, s.reason = r.TokenHash, r.State, r.Reason
	}
	return s
}

// keep brings the settings of the Gateway of one ingress gateway in step and saves their state.
func (j *Job) keep(ctx context.Context, t gatewayauth.Target) error {
	s := newSettings(t)
	runtime, reason := j.runtimeOf(t.Location)
	if j.deps.API.Service == "" {
		reason = "the worker has no address of the Manager api"
	}
	switch {
	case reason == reasonStalled:
		return nil
	// Like a failed observation, an environment the worker cannot use now says nothing of
	// settings that were applied.
	case reason == reasonUnavailable && s.state == gatewayauth.StateApplied:
		slog.WarnContext(ctx, reason, "ingress_gateway", t.IngressGatewayID, "gateway", t.Location.Name)
		return nil
	case reason != "":
		return j.save(ctx, s, gatewayauth.StateFailed, reason)
	}
	s.runtime = runtime
	token, held := j.tokens[t.Location]
	held = held && t.TokenValid && bytes.Equal(token.Hash(), s.hash)
	status, err := s.runtime.ObserveGatewayAuth(ctx, j.auth(t.Location, token))
	if err != nil {
		return fmt.Errorf("observe the settings: %w", err)
	}
	written := status.Written && bytes.Equal(status.TokenHash, s.hash)
	switch {
	case !t.TokenValid:
		return j.issue(ctx, s)
	case written && status.Applied && t.RotationDue && s.state == gatewayauth.StateApplied:
		return j.issue(ctx, s)
	case written:
		return j.saveStatus(ctx, s, status)
	}
	if s.state == gatewayauth.StateApplied {
		if err := j.save(ctx, s, gatewayauth.StatePending, "the settings of the cluster were changed"); err != nil {
			return err
		}
	}
	if !held {
		return j.issue(ctx, s)
	}
	return j.write(ctx, s, token)
}

// issue saves the hash of a new token and writes the settings with it.
func (j *Job) issue(ctx context.Context, s *settings) error {
	token := gatewayauth.NewToken()
	issued, err := j.deps.Store.IssueToken(ctx, s.target, token.Hash())
	if err != nil || !issued {
		return err
	}
	j.tokens[s.target.Location] = token
	s.hash, s.state, s.reason = token.Hash(), gatewayauth.StatePending, ""
	return j.write(ctx, s, token)
}

// write writes the settings and saves what the cluster says of them.
func (j *Job) write(ctx context.Context, s *settings, token gatewayauth.Token) error {
	auth := j.auth(s.target.Location, token)
	reply, err := s.runtime.ApplyGatewayAuth(ctx, auth)
	// The API serves the saved reason, and an error of a cluster may hold its address or an
	// account name: the text goes to the log alone.
	if err != nil {
		slog.WarnContext(ctx, "write the settings of the Gateway failed",
			"ingress_gateway", s.target.IngressGatewayID, "gateway", s.target.Location.Name, "error", redact(err.Error(), token))
		return j.save(ctx, s, gatewayauth.StateFailed, "write the settings: the request to the cluster failed")
	}
	if reply.Rejected {
		slog.WarnContext(ctx, "the cluster refused the settings of the Gateway", "ingress_gateway", s.target.IngressGatewayID,
			"gateway", s.target.Location.Name, "code", reply.Code, "message", redact(reply.Message, token))
		return j.save(ctx, s, gatewayauth.StateFailed, "the cluster refused the settings: "+reply.Code)
	}
	status, err := s.runtime.ObserveGatewayAuth(ctx, auth)
	if err != nil {
		return errors.New(redact("observe the written settings: "+err.Error(), token))
	}
	return j.saveStatus(ctx, s, status)
}

// saveStatus saves the settings as applied when the cluster enforces them with the recorded token.
func (j *Job) saveStatus(ctx context.Context, s *settings, status gatewayauth.Status) error {
	switch {
	case !bytes.Equal(status.TokenHash, s.hash):
		return j.save(ctx, s, gatewayauth.StatePending, "the cluster does not set the issued token")
	case !status.Applied:
		return j.save(ctx, s, gatewayauth.StatePending, status.Reason)
	}
	return j.save(ctx, s, gatewayauth.StateApplied, "")
}

// save saves the state of the Gateway and logs it when it changed.
func (j *Job) save(ctx context.Context, s *settings, state gatewayauth.State, reason string) error {
	held, err := j.deps.Store.SetState(ctx, gatewayauth.Write{
		IngressGatewayID: s.target.IngressGatewayID, Location: s.target.Location, TokenHash: s.hash, State: state, Reason: reason,
	})
	if err != nil || !held {
		return err
	}
	if state != s.state || reason != s.reason {
		slog.InfoContext(ctx, "the settings of the Gateway changed their state",
			"ingress_gateway", s.target.IngressGatewayID, "gateway", s.target.Location.Name, "state", state, "reason", reason)
	}
	s.state, s.reason = state, reason
	return nil
}

func (j *Job) auth(at gatewayauth.Location, token gatewayauth.Token) gatewayauth.Auth {
	return gatewayauth.Auth{
		Gateway: at.Name, Service: j.deps.API.Service, Port: j.deps.API.Port,
		Path: gatewayauth.AuthPath, Token: token,
	}
}

const (
	reasonUnavailable = "the execution environment is not available to the worker"
	reasonStalled     = "the execution environment did not answer during this pass"
)

// runtimeOf returns the runtime that reaches the Gateway, or why there is none.
func (j *Job) runtimeOf(at gatewayauth.Location) (environment.GatewayAuthRuntime, string) {
	found, ok := j.deps.Runtimes.Lookup(at.Environment)
	if !ok {
		return nil, reasonUnavailable
	}
	// The runtime writes in the namespace of the environment: a Gateway of another one is not
	// reached, and one of the same name there must not be touched.
	if ns := found.Registration.Namespace; ns != nil && *ns != at.Namespace {
		return nil, "the Gateway namespace is not the namespace of the execution environment"
	}
	if j.stalled[at.Environment] {
		return nil, reasonStalled
	}
	return bounded{rt: found.Env.GatewayAuths(), job: j, environment: at.Environment}, ""
}

func redact(text string, token gatewayauth.Token) string {
	return strings.ReplaceAll(text, string(token), token.String())
}

// bounded limits the time of each request of a runtime. A request that runs out of it marks the
// environment, whose other Gateways then wait for the next pass, so that a cluster that does not
// answer does not hold the pass.
type bounded struct {
	rt          environment.GatewayAuthRuntime
	job         *Job
	environment entity.ExecutionEnvironmentID
}

func (b bounded) ApplyGatewayAuth(ctx context.Context, auth gatewayauth.Auth) (gatewayauth.Reply, error) {
	limited, cancel := context.WithTimeout(ctx, b.job.opts.CallTimeout)
	defer cancel()
	reply, err := b.rt.ApplyGatewayAuth(limited, auth)
	b.note(ctx, limited, err)
	return reply, err
}

func (b bounded) ObserveGatewayAuth(ctx context.Context, want gatewayauth.Auth) (gatewayauth.Status, error) {
	limited, cancel := context.WithTimeout(ctx, b.job.opts.CallTimeout)
	defer cancel()
	status, err := b.rt.ObserveGatewayAuth(limited, want)
	b.note(ctx, limited, err)
	return status, err
}

func (b bounded) DeleteGatewayAuth(ctx context.Context, deletion gatewayauth.Deletion) (gatewayauth.Removal, error) {
	limited, cancel := context.WithTimeout(ctx, b.job.opts.CallTimeout)
	defer cancel()
	removal, err := b.rt.DeleteGatewayAuth(limited, deletion)
	b.note(ctx, limited, err)
	return removal, err
}

// note marks the environment when the request failed because its own time ran out.
func (b bounded) note(ctx, limited context.Context, err error) {
	if err == nil || ctx.Err() != nil || limited.Err() == nil {
		return
	}
	b.job.stalled[b.environment] = true
	slog.WarnContext(ctx, "the execution environment did not answer; its other Gateways wait for the next pass",
		"execution_environment", b.environment)
}
