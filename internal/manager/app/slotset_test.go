package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// firstSlot holds a value its build sets; secondSlot reads it through slotOf.
type firstSlot struct {
	emptySlot
	value string
}

func (f *firstSlot) build(storeDeps) error {
	f.value = "built"
	return nil
}

func (f *firstSlot) openPaths() []string { return []string{"GET /api/first/open"} }

type secondSlot struct {
	emptySlot
	seen string
}

func (s *secondSlot) build(d storeDeps) error {
	first, err := slotOf[*firstSlot](d)
	if err != nil {
		return err
	}
	s.seen = first.value
	return nil
}

type cycleSlot struct {
	emptySlot
}

func (c *cycleSlot) build(d storeDeps) error {
	_, err := slotOf[*cycleSlot](d)
	return err
}

func TestSlotOfBuildsTheDependencyFirst(t *testing.T) {
	t.Parallel()
	first, second := &firstSlot{}, &secondSlot{}
	// second is listed before first: slotOf builds first on demand.
	set := newSlotSet([]slot{second, first})
	d := storeDeps{slots: set}
	if err := set.buildAll(d); err != nil {
		t.Fatal(err)
	}
	if second.seen != "built" {
		t.Fatalf("second saw %q, want the value first set in its build", second.seen)
	}
}

func TestSlotOfRejectsACycleAndAMissingSlot(t *testing.T) {
	t.Parallel()
	c := &cycleSlot{}
	set := newSlotSet([]slot{c})
	if err := set.buildAll(storeDeps{slots: set}); err == nil {
		t.Fatal("a build that depends on itself succeeded")
	}
	empty := newSlotSet([]slot{&secondSlot{}})
	if err := empty.buildAll(storeDeps{slots: empty}); err == nil {
		t.Fatal("a build that needs a slot that is not listed succeeded")
	}
}

func TestOpenPathsAreCollectedAndHandedToTheAuthentication(t *testing.T) {
	t.Parallel()
	slots := []slot{&firstSlot{}, &secondSlot{}}
	var got []string
	h := apiHandler(apiParts{
		validator: validate.New(),
		open:      openPaths(slots),
		authenticate: func(open []string) middleware.Middleware {
			got = open
			return func(next http.Handler) http.Handler { return next }
		},
	})
	if !slices.Equal(got, []string{"GET /api/first/open"}) {
		t.Fatalf("authentication got %v, want the open path of the slot", got)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nothing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 from the replaced authentication", rec.Code)
	}
}

func TestOpenPathsWithoutAuthenticateAreRejected(t *testing.T) {
	t.Parallel()
	p := apiParts{open: openPaths([]slot{&firstSlot{}}), mounts: []restMount{func(mux *http.ServeMux, _ string, _ *validate.Validator) {
		mux.HandleFunc("GET /api/first/open", func(http.ResponseWriter, *http.Request) {})
	}}}
	if err := p.check(); err == nil {
		t.Fatal("open paths without authenticate were accepted")
	}
	p.authenticate = func([]string) middleware.Middleware { return nil }
	if err := p.check(); err != nil {
		t.Fatalf("check = %v, want nil with authenticate", err)
	}
}

func TestOpenPathsMustBeRoutesOfAMount(t *testing.T) {
	t.Parallel()
	mount := func(mux *http.ServeMux, _ string, _ *validate.Validator) {
		mux.HandleFunc("GET /api/open/x", func(http.ResponseWriter, *http.Request) {})
		mux.HandleFunc("GET /api/open/{id}", func(http.ResponseWriter, *http.Request) {})
		mux.HandleFunc("POST "+graphQLPath, func(http.ResponseWriter, *http.Request) {})
	}
	for _, c := range []struct {
		open string
		ok   bool
	}{
		{"GET /api/open/x", true},
		{"POST /api/open/x", false},
		{"GET /api/open/y", false},
		{"GET /api/open/x/", false},
		{"/api/open/x", false},
		{"GET /open/x", false},
		{"POST " + graphQLPath, false},
		{"GET /api/open/{id}", true},
		{"GET /api/open/{name}", false},
		{"GET /api/open/1", false},
	} {
		p := apiParts{
			open:         []string{c.open},
			mounts:       []restMount{mount},
			validator:    validate.New(),
			authenticate: func([]string) middleware.Middleware { return nil },
		}
		if err := p.check(); (err == nil) != c.ok {
			t.Errorf("check with open %q = %v, want ok=%v", c.open, err, c.ok)
		}
	}
}

// storeSlot reads the store of the domain from the deps.
type storeSlot struct {
	emptySlot
	domain *domainstore.Store
}

func (s *storeSlot) build(d storeDeps) error {
	s.domain = d.domain
	return nil
}

func TestSlotsReadTheDomainStoreFromTheDeps(t *testing.T) {
	t.Parallel()
	d := &domainstore.Store{}
	set := newSlotSet([]slot{&storeSlot{}})
	deps := storeDeps{slots: set, domain: d}
	if err := set.buildAll(deps); err != nil || set.slots[0].(*storeSlot).domain != d {
		t.Fatalf("buildAll = %v, slot domain store is not the one in the deps", err)
	}
}

type emptyOnlySlot struct{ emptySlot }

func TestHoldsStoreSeparatesSlotsWithAStoreFromEmptySlots(t *testing.T) {
	t.Parallel()
	if !holdsStore(&storeSlot{}) {
		t.Error("a slot with a store field is treated as empty")
	}
	if holdsStore(&emptyOnlySlot{}) {
		t.Error("a slot that embeds only emptySlot is treated as holding a store")
	}
}

// The build of the agent slot reads no other slot: it builds alone, and the other slots it reads
// at mount are missing from a list that holds the agent slot only.
func TestAgentSlotBuildsAlone(t *testing.T) {
	t.Parallel()
	// wake is a nil *wakeup.Notifier; held by the Waker interface it is not a nil interface, so the store takes it.
	a := &agentSlot{}
	set := newSlotSet([]slot{a})
	env := pipeline.Env{Pools: db.NewPools(nil, nil, nil, ""), Gate: &rbacstore.Gate{}, Positions: writepos.New(), Audit: clientipmaskingstoretest.Recorder(t)}
	if err := set.buildAll(storeDeps{slots: set, env: env}); err != nil {
		t.Fatalf("the agent slot alone does not build: %v", err)
	}
	if _, err := a.peers(); err == nil {
		t.Fatal("the agent peers were found in a list that holds the agent slot only")
	}
}
