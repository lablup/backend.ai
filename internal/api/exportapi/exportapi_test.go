package exportapi_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
)

type row struct{ name, note string }

type cols []string

func (c cols) Header() []string { return c }

func (c cols) Row(r row) []string {
	out := make([]string, len(c))
	for i, name := range c {
		out[i] = map[string]string{"name": r.name, "note": r.note}[name]
	}
	return out
}

// rowsSource sends total as the row count and the first n rows.
func rowsSource(total, n int) exportapi.Source[row] {
	return exportapi.SourceFunc[row](func(_ context.Context, sink export.Sink[row]) error {
		if err := sink.Begin(total); err != nil {
			return err
		}
		for i := range n {
			if err := sink.Write(row{name: fmt.Sprintf("n%d", i), note: "x,y"}); err != nil {
				return err
			}
		}
		return sink.End()
	})
}

// request is the part of a Response a test varies.
type request struct {
	table cols
	enc   export.Encoding
	limit int
}

func response(e *exportapi.Exporter, r request, src exportapi.Source[row]) exportapi.Response[row] {
	return exportapi.Response[row]{
		Context: context.Background(), Exporter: e, Entity: "session", File: "sessions",
		Table: r.table, Encoding: r.enc, Limit: r.limit, Source: src,
	}
}

func newExporter(t *testing.T, o exportapi.Options) *exportapi.Exporter {
	t.Helper()
	e, err := exportapi.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("got %v, want the error code %s", err, want)
	}
}

func TestWrite(t *testing.T) {
	t.Run("the header and the columns follow the order given", func(t *testing.T) {
		w := httptest.NewRecorder()
		if err := response(newExporter(t, exportapi.Options{}), request{cols{"note", "name"}, export.EncodingUTF8, 0}, rowsSource(2, 2)).Write(w); err != nil {
			t.Fatal(err)
		}
		want := "note,name\r\n\"x,y\",n0\r\n\"x,y\",n1\r\n"
		if got := w.Body.String(); got != want {
			t.Fatalf("body = %q, want %q", got, want)
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("Content-Type = %q", got)
		}
		if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, "sessions.csv") {
			t.Errorf("Content-Disposition = %q", got)
		}
	})
	t.Run("the BOM encoding starts with the byte order mark", func(t *testing.T) {
		w := httptest.NewRecorder()
		if err := response(newExporter(t, exportapi.Options{}), request{cols{"name"}, export.EncodingUTF8BOM, 0}, rowsSource(0, 0)).Write(w); err != nil {
			t.Fatal(err)
		}
		if got := w.Body.String(); !strings.HasPrefix(got, "\xEF\xBB\xBFname") {
			t.Fatalf("body = %q, want the byte order mark first", got)
		}
	})
	t.Run("no mark with the default encoding", func(t *testing.T) {
		w := httptest.NewRecorder()
		if err := response(newExporter(t, exportapi.Options{}), request{cols{"name"}, export.EncodingUTF8, 0}, rowsSource(0, 0)).Write(w); err != nil {
			t.Fatal(err)
		}
		if got := w.Body.String(); strings.HasPrefix(got, "\xEF\xBB\xBF") {
			t.Fatalf("body = %q has the byte order mark", got)
		}
	})
	t.Run("over the cap without a limit is a bad request before the header", func(t *testing.T) {
		w := httptest.NewRecorder()
		e := newExporter(t, exportapi.Options{MaxRows: 3})
		err := response(e, request{cols{"name"}, export.EncodingUTF8, 0}, rowsSource(4, 4)).Write(w)
		wantCode(t, err, "session_search_bad-request")
		if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" {
			t.Fatalf("something was sent: %q %v", w.Body.String(), w.Header())
		}
	})
	t.Run("at the cap is accepted", func(t *testing.T) {
		w := httptest.NewRecorder()
		e := newExporter(t, exportapi.Options{MaxRows: 3})
		if err := response(e, request{cols{"name"}, export.EncodingUTF8, 0}, rowsSource(3, 3)).Write(w); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(w.Body.String(), "\r\n"); got != 4 {
			t.Fatalf("lines = %d, want the header and three rows", got)
		}
	})
	t.Run("a limit truncates what the store sends", func(t *testing.T) {
		w := httptest.NewRecorder()
		e := newExporter(t, exportapi.Options{MaxRows: 3})
		if err := response(e, request{cols{"name"}, export.EncodingUTF8, 2}, rowsSource(10, 2)).Write(w); err != nil {
			t.Fatal(err)
		}
		if got := w.Body.String(); got != "name\r\nn0\r\nn1\r\n" {
			t.Fatalf("body = %q, want the header and two rows", got)
		}
	})
	t.Run("a limit over the cap is a bad request", func(t *testing.T) {
		w := httptest.NewRecorder()
		e := newExporter(t, exportapi.Options{MaxRows: 3})
		err := response(e, request{cols{"name"}, export.EncodingUTF8, 4}, rowsSource(10, 4)).Write(w)
		wantCode(t, err, "session_search_bad-request")
		if w.Body.Len() != 0 {
			t.Fatalf("body = %q, want nothing", w.Body.String())
		}
	})
	t.Run("a refusal of the store before the header is returned", func(t *testing.T) {
		w := httptest.NewRecorder()
		refused := errcode.NewEntity("session", errcode.Search, errcode.Forbidden)
		src := exportapi.SourceFunc[row](func(context.Context, export.Sink[row]) error { return refused })
		err := response(newExporter(t, exportapi.Options{}), request{cols{"name"}, export.EncodingUTF8, 0}, src).Write(w)
		wantCode(t, err, "session_search_forbidden")
		if w.Body.Len() != 0 {
			t.Fatalf("body = %q, want nothing", w.Body.String())
		}
	})
	t.Run("a failure after the header aborts the connection", func(t *testing.T) {
		w := httptest.NewRecorder()
		boom := errors.New("boom")
		src := exportapi.SourceFunc[row](func(_ context.Context, sink export.Sink[row]) error {
			if err := sink.Begin(2); err != nil {
				return err
			}
			if err := sink.Write(row{name: "n0"}); err != nil {
				return err
			}
			return boom
		})
		defer func() {
			if r := recover(); r != http.ErrAbortHandler {
				t.Fatalf("recovered %v, want http.ErrAbortHandler", r)
			}
		}()
		_ = response(newExporter(t, exportapi.Options{}), request{cols{"name"}, export.EncodingUTF8, 0}, src).Write(w)
		t.Fatal("the failure after the header was returned as an error")
	})
}

func TestTimeLimit(t *testing.T) {
	e := newExporter(t, exportapi.Options{MaxDuration: 20 * time.Millisecond})
	t.Run("before the header is a 503 on a real connection", func(t *testing.T) {
		src := exportapi.SourceFunc[row](func(ctx context.Context, _ export.Sink[row]) error {
			<-ctx.Done()
			return ctx.Err()
		})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := exportapi.Response[row]{
				Context: r.Context(), Exporter: e, Entity: "session", File: "sessions",
				Table: cols{"name"}, Source: src,
			}.Write(w)
			if err != nil {
				problem.ResponseError(w, r, err)
			}
		}))
		defer srv.Close()
		res, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", res.StatusCode)
		}
	})
	t.Run("after the header aborts the connection", func(t *testing.T) {
		src := exportapi.SourceFunc[row](func(ctx context.Context, sink export.Sink[row]) error {
			if err := sink.Begin(1); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		})
		defer func() {
			if r := recover(); r != http.ErrAbortHandler {
				t.Fatalf("recovered %v, want http.ErrAbortHandler", r)
			}
		}()
		_ = response(e, request{cols{"name"}, export.EncodingUTF8, 0}, src).Write(httptest.NewRecorder())
		t.Fatal("the timeout after the header was returned as an error")
	})
}

func TestDeadlineEndsWithTheExport(t *testing.T) {
	const limit = 300 * time.Millisecond
	e := newExporter(t, exportapi.Options{MaxDuration: limit})
	mux := http.NewServeMux()
	mux.HandleFunc("/export", func(w http.ResponseWriter, r *http.Request) {
		err := exportapi.Response[row]{
			Context: r.Context(), Exporter: e, Entity: "session", File: "sessions",
			Table: cols{"name"}, Source: rowsSource(1, 1),
		}.Write(w)
		if err != nil {
			problem.ResponseError(w, r, err)
		}
	})
	// plain is a request of the same connection that starts no export, so nothing sets a new deadline.
	mux.HandleFunc("/plain", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := srv.Client()
	get := func(path string) (reused bool) {
		trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace), http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if _, err := io.Copy(io.Discard, res.Body); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", res.StatusCode)
		}
		return reused
	}
	get("/export")
	time.Sleep(2 * limit)
	if !get("/plain") {
		t.Fatal("the second request did not reuse the connection, so the test does not check the deadline")
	}
}

func TestConcurrentCap(t *testing.T) {
	e := newExporter(t, exportapi.Options{MaxConcurrent: 1})
	started, release := make(chan struct{}), make(chan struct{})
	first := exportapi.SourceFunc[row](func(_ context.Context, sink export.Sink[row]) error {
		if err := sink.Begin(0); err != nil {
			return err
		}
		close(started)
		<-release
		return sink.End()
	})
	done := make(chan error, 1)
	go func() {
		done <- response(e, request{cols{"name"}, export.EncodingUTF8, 0}, first).Write(httptest.NewRecorder())
	}()
	<-started
	err := response(e, request{cols{"name"}, export.EncodingUTF8, 0}, rowsSource(0, 0)).Write(httptest.NewRecorder())
	wantCode(t, err, "session_search_too-many-requests")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := response(e, request{cols{"name"}, export.EncodingUTF8, 0}, rowsSource(0, 0)).Write(httptest.NewRecorder()); err != nil {
		t.Fatalf("the place was not released: %v", err)
	}
}

func TestNew(t *testing.T) {
	if _, err := exportapi.New(exportapi.Options{MaxRows: -1}); err == nil {
		t.Error("a negative row cap was accepted")
	}
	if _, err := exportapi.New(exportapi.Options{MaxDuration: -1}); err == nil {
		t.Error("a negative time limit was accepted")
	}
	if _, err := exportapi.New(exportapi.Options{MaxConcurrent: -1}); err == nil {
		t.Error("a negative concurrency was accepted")
	}
	if got := newExporter(t, exportapi.Options{}).MaxRows(); got != exportapi.DefaultMaxRows {
		t.Errorf("MaxRows = %d, want the default", got)
	}
}
