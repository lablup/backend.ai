package sessionsrest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// exportOps sends total rows named s0, s1, ... to the sink of GlobalExport, or fails with err.
type exportOps struct {
	sessionapi.Ops
	total int
	err   error
	got   session.ExportInput
}

func (o *exportOps) GlobalExport(_ context.Context, in session.ExportInput, sink export.Sink[session.Session]) error {
	o.got = in
	if o.err != nil {
		return o.err
	}
	if err := sink.Begin(o.total); err != nil {
		return err
	}
	n := o.total
	if in.Limit > 0 && in.Limit < n {
		n = in.Limit
	}
	for i := range n {
		s := session.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Name: "s" + string(rune('0'+i))}
		if err := sink.Write(s); err != nil {
			return err
		}
	}
	return sink.End()
}

func postExport(t *testing.T, ops sessionapi.Ops, maxRows int, body string) *httptest.ResponseRecorder {
	t.Helper()
	exporter, err := exportapi.New(exportapi.Options{MaxRows: maxRows})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Mount(mux, "", Stores{Sessions: ops, Export: exporter}, validate.New())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v2/sessions/export", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(w, req)
	return w
}

func TestAdminExportSessions(t *testing.T) {
	t.Run("the CSV has the chosen columns in the given order", func(t *testing.T) {
		ops := &exportOps{total: 3}
		w := postExport(t, ops, 10, `{"fields":["name","id"]}`)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body.String())
		}
		lines := strings.Split(strings.TrimSuffix(w.Body.String(), "\r\n"), "\r\n")
		if len(lines) != 4 || lines[0] != "name,id" {
			t.Fatalf("lines = %q, want the header name,id and three rows", lines)
		}
		for i, l := range lines[1:] {
			if cells := strings.Split(l, ","); len(cells) != 2 || cells[0] != "s"+string(rune('0'+i)) {
				t.Errorf("row %d = %q", i, l)
			}
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("Content-Type = %q", got)
		}
	})
	t.Run("the BOM encoding", func(t *testing.T) {
		w := postExport(t, &exportOps{}, 10, `{"fields":["name"],"encoding":"utf-8-bom"}`)
		if !strings.HasPrefix(w.Body.String(), "\xEF\xBB\xBFname") {
			t.Fatalf("body = %q, want the byte order mark first", w.Body.String())
		}
	})
	t.Run("over the cap with no limit is 400 and sends nothing", func(t *testing.T) {
		w := postExport(t, &exportOps{total: 5}, 3, `{"fields":["name"]}`)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
		if strings.Contains(w.Body.String(), "name\r\n") {
			t.Fatalf("a header row was sent: %q", w.Body.String())
		}
	})
	t.Run("a limit truncates", func(t *testing.T) {
		ops := &exportOps{total: 5}
		w := postExport(t, ops, 3, `{"fields":["name"],"limit":2}`)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body.String())
		}
		if got := strings.Count(w.Body.String(), "\r\n"); got != 3 {
			t.Fatalf("lines = %d, want the header and two rows: %q", got, w.Body.String())
		}
		if ops.got.Limit != 2 {
			t.Errorf("limit = %d, want 2", ops.got.Limit)
		}
	})
	t.Run("a limit over the cap is 400", func(t *testing.T) {
		if w := postExport(t, &exportOps{total: 5}, 3, `{"fields":["name"],"limit":4}`); w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
	})
	t.Run("an unknown field is 400", func(t *testing.T) {
		if w := postExport(t, &exportOps{}, 3, `{"fields":["password"]}`); w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
	})
	t.Run("no field and a repeated field are 400", func(t *testing.T) {
		for _, body := range []string{`{"fields":[]}`, `{"fields":["name","name"]}`, `{}`} {
			if w := postExport(t, &exportOps{}, 3, body); w.Code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", body, w.Code)
			}
		}
	})
	t.Run("a refusal of the store is 403", func(t *testing.T) {
		ops := &exportOps{err: errcode.NewEntity(session.Type(), errcode.Search, errcode.Forbidden)}
		if w := postExport(t, ops, 3, `{"fields":["name"]}`); w.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", w.Code)
		}
	})
}
