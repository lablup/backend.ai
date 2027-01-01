package logqueryservice_test

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

// newStoredFixture has the stored output of two kernels and no log data source. The first output
// has an empty line and ends with a newline, the second one has none at its end.
func newStoredFixture() *fixture {
	f := newFixture()
	first := entity.NewFieldID[entity.KernelKind](uuid.MustParse("0192a000-0000-7000-8000-000000000003"))
	second := entity.NewFieldID[entity.KernelKind](uuid.MustParse("0192a000-0000-7000-8000-000000000004"))
	f.authorizer.decided.Sources = nil
	f.authorizer.decided.Grant.Stored = []sessionlog.StoredLog{
		{Kernel: first, Content: []byte("one\n\nthree\nfour\n")},
		{Kernel: second, Content: []byte("five\nsix")},
	}
	return f
}

func storedLines() []string { return []string{"one", "", "three", "four", "five", "six"} }

func TestPagesOfAStoredOutput(t *testing.T) {
	newest := storedLines()
	slices.Reverse(newest)
	for order, want := range map[logquery.Order][]string{logquery.OldestFirst: storedLines(), logquery.NewestFirst: newest} {
		for limit := 1; limit <= len(want)+1; limit++ {
			f := newStoredFixture()
			got := readAll(t, f.service(t, logqueryservice.Options{}), sessionlog.Input{Order: order, Limit: &limit}, func() {})
			if !slices.Equal(got, want) {
				t.Errorf("%s, limit %d: got %q, want %q", order, limit, got, want)
			}
			if len(f.logs.queries) != 0 {
				t.Errorf("%s, limit %d: a store was queried", order, limit)
			}
		}
	}
}

func TestLinesOfAStoredOutput(t *testing.T) {
	f := newStoredFixture()
	// The time range does not apply.
	since := start()
	page, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(),
		sessionlog.Input{Filter: logquery.Filter{Since: &since, Until: &since, Contains: "f"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"four", "five"}; !slices.Equal(bodies(page.Lines), want) || page.HasNextPage {
		t.Fatalf("got %q, want %q and no next page", bodies(page.Lines), want)
	}
	stored := f.authorizer.decided.Grant.Stored
	for i, l := range page.Lines {
		if l.Time != nil || l.Stream != "" || l.SessionID.UUID() != sessionScope().ID || l.KernelID != stored[i].Kernel {
			t.Errorf("line %+v, want no time, no stream and the ids", l)
		}
	}

	page, err = f.service(t, logqueryservice.Options{MaxResponseBytes: 8}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if err != nil || !slices.Equal(bodies(page.Lines), storedLines()[:3]) || !page.HasNextPage {
		t.Errorf("got %q and %v, want the first 3 and a next page", bodies(page.Lines), err)
	}
}

func TestRefusalsOfAStoredOutput(t *testing.T) {
	limit := 1
	stored, queried := newStoredFixture(), newFixture()
	first := func(f *fixture) string {
		page, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{Limit: &limit})
		if err != nil {
			t.Fatal(err)
		}
		return page.Lines[0].Cursor
	}
	ofStored, ofStores := first(stored), first(queried)
	b, err := base64.RawURLEncoding.DecodeString(ofStored)
	if err != nil {
		t.Fatal(err)
	}
	changed := func(from, to string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(b), from, to, 1)))
	}
	queried.logs.queries = nil
	for _, c := range []struct {
		name string
		f    *fixture
		in   sessionlog.Input
	}{
		{"a stream", stored, sessionlog.Input{Filter: logquery.Filter{Stream: logquery.StreamStdout}}},
		{"a cursor of the log stores", stored, sessionlog.Input{Cursor: ofStores}},
		{"a cursor of a stored output", queried, sessionlog.Input{Cursor: ofStored}},
		{"a line after the last", stored, sessionlog.Input{Cursor: changed(`"n":0`, `"n":4`)}},
		{"a negative line", stored, sessionlog.Input{Cursor: changed(`"n":0`, `"n":-1`)}},
		{"another kernel", stored, sessionlog.Input{Cursor: changed("000000000003", "000000000009")}},
	} {
		_, err := c.f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), c.in)
		if !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: got %v, want InvalidInput", c.name, err)
		}
	}
	if len(stored.logs.queries)+len(queried.logs.queries) != 0 {
		t.Error("a store was queried")
	}
}

// The outputs of a v1 terminal end their lines with \r\n.
func TestCarriageReturnsOfAStoredOutput(t *testing.T) {
	f := newStoredFixture()
	f.authorizer.decided.Grant.Stored = f.authorizer.decided.Grant.Stored[:1]
	f.authorizer.decided.Grant.Stored[0].Content = []byte("one\r\n\r\nin\rside\r\nend\r\n")
	s := f.service(t, logqueryservice.Options{})
	for contains, want := range map[string][]string{"": {"one", "", "in\rside", "end"}, "one": {"one"}, "e\r": nil} {
		page, err := s.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{Filter: logquery.Filter{Contains: contains}})
		if err != nil || !slices.Equal(bodies(page.Lines), want) {
			t.Errorf("%q: got %q, %v, want %q", contains, bodies(page.Lines), err, want)
		}
	}
}

func TestFirstAndLastPageOfManyEmptyLines(t *testing.T) {
	const empty = 1 << 20
	f := newStoredFixture()
	kernel := f.authorizer.decided.Grant.Stored[0].Kernel
	f.authorizer.decided.Grant.Stored = []sessionlog.StoredLog{{Kernel: kernel, Content: []byte(strings.Repeat("\n", empty) + "last\n")}}
	s := f.service(t, logqueryservice.Options{})
	limit := 2
	for _, c := range []struct {
		order logquery.Order
		// after is the line of the cursor, below zero for the first page.
		after int
		want  []string
		more  bool
	}{
		{logquery.OldestFirst, -1, []string{"", ""}, true},
		{logquery.OldestFirst, empty - 2, []string{"", "last"}, false},
		{logquery.NewestFirst, -1, []string{"last", ""}, true},
		{logquery.NewestFirst, 2, []string{"", ""}, false},
	} {
		in := sessionlog.Input{Order: c.order, Limit: &limit}
		if c.after >= 0 {
			cursor, err := sessionlog.EncodeCursor(sessionScope(), in, sessionlog.CursorState{
				Stored: &sessionlog.StoredPosition{Kernel: kernel, Line: c.after},
			})
			if err != nil {
				t.Fatal(err)
			}
			in.Cursor = cursor
		}
		page, err := s.ScopedQuery(userContext(), sessionScope(), in)
		if err != nil || !slices.Equal(bodies(page.Lines), c.want) || page.HasNextPage != c.more {
			t.Errorf("%s after %d: got %q, %v, more %v", c.order, c.after, bodies(page.Lines), err, page.HasNextPage)
		}
	}
}
