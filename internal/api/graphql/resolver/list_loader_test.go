package resolver

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vikstrous/dataloadgen"
)

func TestListLoaderReadsEachArgumentSetOnceForAllItsParents(t *testing.T) {
	var calls atomic.Int32
	l := newListLoader(func(_ context.Context, parents []string, args int) (listPages[string, string], error) {
		calls.Add(1)
		pages := map[string]string{}
		for _, p := range parents {
			pages[p] = p + ":" + string(rune('0'+args))
		}
		return listPages[string, string]{Pages: pages}, nil
	}, dataloadgen.WithWait(20*time.Millisecond))

	type result struct {
		page string
		err  error
	}
	load := func(parent, name string, args int) <-chan result {
		ch := make(chan result, 1)
		go func() {
			p, err := l.load(t.Context(), parent, name, args)
			ch <- result{p, err}
		}()
		return ch
	}
	a1, a2, b1 := load("a", "one", 1), load("b", "one", 1), load("a", "two", 2)
	for ch, want := range map[<-chan result]string{a1: "a:1", a2: "b:1", b1: "a:2"} {
		if got := <-ch; got.err != nil || got.page != want {
			t.Errorf("page = %q, %v, want %q", got.page, got.err, want)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("reads = %d, want one for each argument set", n)
	}
}

func TestListLoaderAnswersFailedParentsAndWholeErrors(t *testing.T) {
	boom, refused := errors.New("boom"), errors.New("refused")
	l := newListLoader(func(_ context.Context, _ []string, fail bool) (listPages[string, string], error) {
		if fail {
			return listPages[string, string]{}, boom
		}
		return listPages[string, string]{Pages: map[string]string{"ok": "page"}, Failed: map[string]error{"bad": refused}}, nil
	}, dataloadgen.WithWait(time.Millisecond))

	if p, err := l.load(t.Context(), "ok", "plain", false); err != nil || p != "page" {
		t.Errorf("ok = %q, %v", p, err)
	}
	if _, err := l.load(t.Context(), "bad", "plain", false); !errors.Is(err, refused) {
		t.Errorf("bad = %v, want refused", err)
	}
	if p, err := l.load(t.Context(), "missing", "plain", false); err != nil || p != "" {
		t.Errorf("missing = %q, %v, want the zero page", p, err)
	}
	if _, err := l.load(t.Context(), "ok", "failing", true); !errors.Is(err, boom) {
		t.Errorf("whole error = %v, want boom", err)
	}
}
