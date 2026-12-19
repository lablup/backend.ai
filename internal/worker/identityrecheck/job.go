package identityrecheckjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/identityrecheck"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job: one worker runs it at a time. A kind with no Refresher is claimed
// too, since the kinds that refresh are known only after the method is configured; it is skipped
// and its rechecked_at moves like any other.
const Name = "identity-recheck"

// Store reads the due identities and writes what the answers say.
type Store interface {
	// Claim takes at most limit identities of the kinds that were last rechecked more than
	// interval ago.
	Claim(ctx context.Context, kinds []string, interval time.Duration, limit int) ([]identityrecheck.Target, error)
	// Confirm resets the count of unavailable answers.
	Confirm(ctx context.Context, t identityrecheck.Target) error
	// CountUnavailable adds one to the count of unavailable answers.
	CountUnavailable(ctx context.Context, t identityrecheck.Target) (int, error)
	// ReplaceToken stores a new refresh token while the stored one is the one Claim read.
	ReplaceToken(ctx context.Context, t identityrecheck.Target, token string) (bool, error)
	// Revoke revokes the login sessions and tokens of the user of the identity.
	Revoke(ctx context.Context, t identityrecheck.Target, reason string) (identityrecheck.Revoked, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Tick is the time between two passes. Zero means 1m; it is 1s to 1h.
	Tick time.Duration
	// Interval is the time between two rechecks of an identity. Zero means 1h; it is 1m to 24h.
	Interval time.Duration
	// Batch is the number of identities a pass takes at most. Zero means 100; it is 1 to 10000.
	Batch int
	// UnavailableLimit is the number of unavailable answers in a row that revoke. Zero means 3.
	UnavailableLimit int
}

const (
	defaultTick  = time.Minute
	minTick      = time.Second
	maxTick      = time.Hour
	minInterval  = time.Minute
	maxInterval  = 24 * time.Hour
	defaultBatch = 100
	maxBatch     = 10000
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Tick == 0 {
		o.Tick = defaultTick
	}
	if o.Interval == 0 {
		o.Interval = identityrecheck.DefaultInterval
	}
	if o.Batch == 0 {
		o.Batch = defaultBatch
	}
	if o.UnavailableLimit == 0 {
		o.UnavailableLimit = identityrecheck.DefaultUnavailableLimit
	}
	switch {
	case o.Tick < minTick || o.Tick > maxTick:
		return Options{}, fmt.Errorf("identity recheck tick must be %s to %s: %s", minTick, maxTick, o.Tick)
	case o.Interval < minInterval || o.Interval > maxInterval:
		return Options{}, fmt.Errorf("identity recheck interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("identity recheck batch must be 1 to %d: %d", maxBatch, o.Batch)
	case o.UnavailableLimit < 1:
		return Options{}, fmt.Errorf("identity recheck unavailable limit must be at least 1: %d", o.UnavailableLimit)
	}
	return o, nil
}

// Deps are what the job reads and calls.
type Deps struct {
	Store Store
	// Registry holds the kinds the job rechecks.
	Registry *authplugin.Registry
	// Env is what the plugins reach outside themselves.
	Env   authplugin.Env
	Clock reconcile.Clock
}

// Job is the recheck. Build it with New.
type Job struct {
	Deps
	opts Options
}

// New returns a Job. opts is checked with Options.Complete.
func New(d Deps, opts Options) (*Job, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("identity recheck job: store is required")
	case d.Registry == nil:
		return nil, errors.New("identity recheck job: registry is required")
	case d.Clock == nil:
		return nil, errors.New("identity recheck job: clock is required")
	}
	if err := d.Env.Validate(); err != nil {
		return nil, fmt.Errorf("identity recheck job: %w", err)
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{Deps: d, opts: opts}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run rechecks at once and then every Options.Tick until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "identity recheck failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.Clock.After(j.opts.Tick):
		}
	}
}

// Once runs one pass over the due identities. A failed identity does not stop the others; the
// errors are joined.
func (j *Job) Once(ctx context.Context) error {
	targets, err := j.Store.Claim(ctx, j.kinds(), j.opts.Interval, j.opts.Batch)
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if err := j.recheck(ctx, t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// kinds are the login method kinds the job rechecks: every enabled kind the registry holds.
func (j *Job) kinds() []string {
	names := j.Registry.Names()
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, string(n))
	}
	return out
}

// recheck asks the login method of the identity and writes what it said.
func (j *Job) recheck(ctx context.Context, t identityrecheck.Target) error {
	refresher, ok, err := j.refresher(t)
	var refreshed authplugin.Refreshed
	switch {
	case err != nil:
		// A method that cannot be configured is a setting of the administrator that is wrong, not
		// an IdP that is down: the identity is left as it is and the sessions of its user stay.
		slog.WarnContext(ctx, "an identity recheck skipped a login method that does not configure", "provider", t.Slug, "identity", t.ID, "error", err)
		return nil
	case !ok:
		return nil
	default:
		refreshed, err = refresher.Refresh(ctx, authplugin.Session{Issuer: t.Issuer, Subject: t.Subject, RefreshToken: t.RefreshToken})
	}
	answer := answerOf(err)
	if answer == identityrecheck.AnswerUnavailable {
		slog.WarnContext(ctx, "an identity recheck could not reach the identity provider", "provider", t.Slug, "identity", t.ID, "count", t.Unavailable+1, "error", err)
	}
	switch identityrecheck.Decide(answer, t.Unavailable, j.opts.UnavailableLimit) {
	case identityrecheck.ActionConfirm:
		return j.confirm(ctx, t, refreshed)
	case identityrecheck.ActionRevoke:
		return j.revoke(ctx, t, answer)
	case identityrecheck.ActionCount:
		if _, err := j.Store.CountUnavailable(ctx, t); err != nil {
			return err
		}
	case identityrecheck.ActionNone:
	}
	return nil
}

// refresher configures the login method of the identity and returns it when it rechecks. A kind
// without the contract keeps its sessions until their lifetime ends. The error is a method that
// does not configure.
func (j *Job) refresher(t identityrecheck.Target) (authplugin.Refresher, bool, error) {
	ext, ok := j.Registry.Get(entityext.Name(t.Kind))
	if !ok {
		return nil, false, nil
	}
	m, err := ext.Spec.Provider.Configure(j.Env, authplugin.Config{Slug: t.Slug, Settings: t.Settings, Secret: t.Secret})
	if err != nil {
		return nil, false, err
	}
	r, ok := m.(authplugin.Refresher)
	return r, ok, nil
}

func (j *Job) confirm(ctx context.Context, t identityrecheck.Target, refreshed authplugin.Refreshed) error {
	if refreshed.RefreshToken != "" {
		replaced, err := j.Store.ReplaceToken(ctx, t, refreshed.RefreshToken)
		if err != nil {
			return err
		}
		if replaced {
			return nil
		}
	}
	return j.Store.Confirm(ctx, t)
}

func (j *Job) revoke(ctx context.Context, t identityrecheck.Target, answer identityrecheck.Answer) error {
	reason := "the identity provider no longer accepts the account"
	if answer == identityrecheck.AnswerUnavailable {
		reason = fmt.Sprintf("the identity provider was unavailable %d times in a row", j.opts.UnavailableLimit)
	}
	revoked, err := j.Store.Revoke(ctx, t, reason)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "an identity recheck revoked the sessions and tokens of a user", "provider", t.Slug, "user", t.UserID, "sessions", revoked.Sessions, "tokens", revoked.Tokens)
	return nil
}

// answerOf tells what the error of Refresh says about the account.
func answerOf(err error) identityrecheck.Answer {
	if err == nil {
		return identityrecheck.AnswerActive
	}
	switch authclassify.Classify(err) {
	case authclassify.ClassRevoked:
		return identityrecheck.AnswerRevoked
	case authclassify.ClassUndecided:
		return identityrecheck.AnswerUndecided
	case authclassify.ClassInvalidCredentials, authclassify.ClassRejected, authclassify.ClassUnavailable, authclassify.ClassInputRequired, authclassify.ClassOther:
	}
	return identityrecheck.AnswerUnavailable
}
