package identityrecheckjob_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/identityrecheck"
	"github.com/lablup/backend.ai/internal/reconcile"
	identityrecheckjob "github.com/lablup/backend.ai/internal/worker/identityrecheck"
)

// fakeProvider is a kind whose refresh answers are set by the test.
type fakeProvider struct {
	name    string
	refresh func(authplugin.Session) (authplugin.Refreshed, error)
	// plain is true for a kind that has no Refresher.
	plain bool
	// configure is the error of Configure.
	configure error
}

type empty struct{}

func (p *fakeProvider) Descriptor() authplugin.Descriptor {
	shape, err := entityext.NewShape[empty](func(empty) entityext.FieldErrors { return nil })
	if err != nil {
		panic(err)
	}
	return authplugin.Descriptor{Name: entityext.Name(p.name), Settings: shape}
}

func (p *fakeProvider) Configure(authplugin.Env, authplugin.Config) (authplugin.Method, error) {
	if p.configure != nil {
		return nil, p.configure
	}
	if p.plain {
		return plainMethod{}, nil
	}
	return refreshMethod{p: p}, nil
}

type plainMethod struct{}

func (plainMethod) Check(context.Context) error { return nil }
func (plainMethod) Authenticate(context.Context, authplugin.Credential) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}
func (plainMethod) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}

type refreshMethod struct {
	plainMethod
	p *fakeProvider
}

func (m refreshMethod) Refresh(_ context.Context, s authplugin.Session) (authplugin.Refreshed, error) {
	return m.p.refresh(s)
}

// fakeStore keeps the identities in memory.
type fakeStore struct {
	targets  []identityrecheck.Target
	unavail  map[uuid.UUID]int
	revoked  []uuid.UUID
	reasons  []string
	replaced map[uuid.UUID]string
	// stored is the token in the database: ReplaceToken fails while it differs from the read one.
	stored  map[uuid.UUID]string
	confirm int
}

func (s *fakeStore) Claim(context.Context, []string, time.Duration, int) ([]identityrecheck.Target, error) {
	out := s.targets
	for i := range out {
		out[i].Unavailable = s.unavail[out[i].ID]
	}
	return out, nil
}

func (s *fakeStore) Confirm(_ context.Context, t identityrecheck.Target) error {
	s.confirm++
	s.unavail[t.ID] = 0
	return nil
}

func (s *fakeStore) CountUnavailable(_ context.Context, t identityrecheck.Target) (int, error) {
	s.unavail[t.ID]++
	return s.unavail[t.ID], nil
}

func (s *fakeStore) ReplaceToken(_ context.Context, t identityrecheck.Target, token string) (bool, error) {
	if s.stored[t.ID] != t.RefreshToken {
		return false, nil
	}
	s.stored[t.ID] = token
	s.replaced[t.ID] = token
	s.unavail[t.ID] = 0
	return true, nil
}

func (s *fakeStore) Revoke(_ context.Context, t identityrecheck.Target, reason string) (identityrecheck.Revoked, error) {
	s.revoked = append(s.revoked, t.ID)
	s.reasons = append(s.reasons, reason)
	s.unavail[t.ID] = 0
	return identityrecheck.Revoked{Sessions: 1, Tokens: 2}, nil
}

type world struct {
	store *fakeStore
	job   *identityrecheckjob.Job
	id    uuid.UUID
}

func newWorld(t *testing.T, p *fakeProvider) *world {
	t.Helper()
	reg := authplugin.NewRegistry()
	if err := authplugin.Register(reg, p); err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{
		targets: []identityrecheck.Target{{
			ID: id, UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Kind: p.name, Slug: "dir", Settings: settings,
			Issuer: "ldap:dc=x", Subject: "sub", RefreshToken: "old",
		}},
		unavail: map[uuid.UUID]int{}, replaced: map[uuid.UUID]string{}, stored: map[uuid.UUID]string{id: "old"},
	}
	job, err := identityrecheckjob.New(identityrecheckjob.Deps{Store: store, Registry: reg, Env: authplugintest.NewEnv().Env, Clock: reconcile.SystemClock{}}, identityrecheckjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return &world{store: store, job: job, id: id}
}

func TestAnAccountTheIdPNoLongerAcceptsRevokesAtOnce(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", refresh: func(authplugin.Session) (authplugin.Refreshed, error) {
		return authplugin.Refreshed{}, fmt.Errorf("the user is gone: %w", authplugin.ErrRevoked)
	}})
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.revoked) != 1 || w.store.revoked[0] != w.id {
		t.Fatalf("revoked = %v, want the identity", w.store.revoked)
	}
}

func TestUnavailableKeepsTwiceAndRevokesTheThirdTimeInARow(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", refresh: func(authplugin.Session) (authplugin.Refreshed, error) {
		return authplugin.Refreshed{}, fmt.Errorf("down: %w", authplugin.ErrUnavailable)
	}})
	for i := 1; i <= 2; i++ {
		if err := w.job.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(w.store.revoked) != 0 || w.store.unavail[w.id] != i {
			t.Fatalf("pass %d: revoked = %v, count = %d, want kept with count %d", i, w.store.revoked, w.store.unavail[w.id], i)
		}
	}
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.revoked) != 1 || w.store.unavail[w.id] != 0 {
		t.Fatalf("third pass: revoked = %v, count = %d, want revoked and the count reset", w.store.revoked, w.store.unavail[w.id])
	}
}

func TestAnAnswerInBetweenResetsTheCount(t *testing.T) {
	answers := []error{authplugin.ErrUnavailable, authplugin.ErrUnavailable, nil, authplugin.ErrUnavailable, authplugin.ErrUnavailable}
	i := 0
	w := newWorld(t, &fakeProvider{name: "fake", refresh: func(authplugin.Session) (authplugin.Refreshed, error) {
		err := answers[i]
		i++
		return authplugin.Refreshed{}, err
	}})
	for range answers {
		if err := w.job.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.store.revoked) != 0 || w.store.unavail[w.id] != 2 {
		t.Fatalf("revoked = %v, count = %d, want kept with count 2", w.store.revoked, w.store.unavail[w.id])
	}
}

func TestAMethodThatDoesNotConfigureCountsAsUnavailableAndRevokesAtTheLimit(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", configure: errors.New("the settings are broken")})
	for i := 1; i <= 2; i++ {
		if err := w.job.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(w.store.revoked) != 0 || w.store.unavail[w.id] != i {
			t.Fatalf("pass %d: revoked = %v, count = %d, want kept with count %d", i, w.store.revoked, w.store.unavail[w.id], i)
		}
	}
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.revoked) != 1 {
		t.Fatalf("revoked = %v, want the third failure to revoke", w.store.revoked)
	}
}

func TestUndecidedLeavesTheIdentityAsItIs(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", refresh: func(authplugin.Session) (authplugin.Refreshed, error) {
		return authplugin.Refreshed{}, authplugin.ErrUndecided
	}})
	w.store.unavail[w.id] = 2
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.revoked) != 0 || w.store.unavail[w.id] != 2 || w.store.confirm != 0 {
		t.Fatalf("revoked = %v, count = %d, confirm = %d, want nothing written", w.store.revoked, w.store.unavail[w.id], w.store.confirm)
	}
}

func TestANewRefreshTokenReplacesTheOldOneOnlyWhileItIsTheOneRead(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", refresh: func(s authplugin.Session) (authplugin.Refreshed, error) {
		if s.RefreshToken != "old" {
			t.Errorf("the plugin got the token %q, want the stored one", s.RefreshToken)
		}
		return authplugin.Refreshed{RefreshToken: "new"}, nil
	}})
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if w.store.replaced[w.id] != "new" {
		t.Fatalf("replaced = %v, want new", w.store.replaced)
	}
	// Another pass changed the token meanwhile: the stored value is not the one read.
	w.store.stored[w.id] = "other"
	w.store.replaced = map[uuid.UUID]string{}
	w.store.targets[0].RefreshToken = "old"
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.replaced) != 0 || w.store.stored[w.id] != "other" {
		t.Fatalf("a token that changed meanwhile was replaced: %v, %q", w.store.replaced, w.store.stored[w.id])
	}
}

func TestAKindWithoutARefresherIsLeftAlone(t *testing.T) {
	w := newWorld(t, &fakeProvider{name: "fake", plain: true})
	if err := w.job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.store.revoked) != 0 || w.store.confirm != 0 || len(w.store.unavail) != 0 {
		t.Fatalf("a kind with no Refresher was written: %+v", w.store)
	}
}

func TestOptionsRejectWhatIsOutOfRange(t *testing.T) {
	for name, o := range map[string]identityrecheckjob.Options{
		"tick too short":     {Tick: time.Millisecond},
		"interval too short": {Interval: time.Second},
		"batch too large":    {Batch: 1 << 20},
		"negative limit":     {UnavailableLimit: -1},
	} {
		if _, err := o.Complete(); err == nil {
			t.Errorf("%s: Complete accepted %+v", name, o)
		}
	}
	got, err := identityrecheckjob.Options{}.Complete()
	if err != nil || got.UnavailableLimit != 3 || got.Interval != time.Hour {
		t.Errorf("defaults = %+v, %v", got, err)
	}
}

func TestNewRequiresItsParts(t *testing.T) {
	if _, err := identityrecheckjob.New(identityrecheckjob.Deps{Registry: authplugin.NewRegistry(), Env: authplugintest.NewEnv().Env, Clock: reconcile.SystemClock{}}, identityrecheckjob.Options{}); err == nil {
		t.Error("New accepted a nil store")
	}
	if _, err := identityrecheckjob.New(identityrecheckjob.Deps{Store: &fakeStore{}, Env: authplugintest.NewEnv().Env, Clock: reconcile.SystemClock{}}, identityrecheckjob.Options{}); err == nil {
		t.Error("New accepted a nil registry")
	}
	if _, err := identityrecheckjob.New(identityrecheckjob.Deps{Store: &fakeStore{}, Registry: authplugin.NewRegistry(), Clock: reconcile.SystemClock{}}, identityrecheckjob.Options{}); err == nil {
		t.Error("New accepted an empty env")
	}
}
