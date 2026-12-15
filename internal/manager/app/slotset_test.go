package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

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

func (f *firstSlot) openPaths() []string { return []string{"/api/first/open"} }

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
	if !slices.Equal(got, []string{"/api/first/open"}) {
		t.Fatalf("authentication got %v, want the open path of the slot", got)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nothing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 from the replaced authentication", rec.Code)
	}
}
