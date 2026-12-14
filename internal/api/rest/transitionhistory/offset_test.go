package transitionhistoryrest_test

import (
	"net/http"
	"testing"

	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

const (
	adminOffsetPath  = "/api/v2/transition-history/search"
	scopedOffsetPath = "/api/v2/transition-history/scoped/search"
)

func offsetFake() *historyapitest.Fake {
	res := query.Result[history.Record]{Total: 7, HasNext: true, HasPrevious: true}
	for _, it := range historyapitest.Items(2) {
		res.Items = append(res.Items, it.Record)
	}
	return &historyapitest.Fake{Offset: res}
}

func TestGlobalOffsetSearchConvertsThePageAndTheFilter(t *testing.T) {
	ops := offsetFake()
	rec := serve(ops, adminOffsetPath, `{"limit":2,"offset":4,"filter":{"result":{"equals":"failure"},"OR":[{"to_state":{"equals":"deleted"}}]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.OffsetGlobal
	if in == nil || in.Page.Limit == nil || *in.Page.Limit != 2 || in.Page.Offset == nil || *in.Page.Offset != 4 {
		t.Fatalf("input = %+v", in)
	}
	if in.Filter.Result == nil || len(in.Filter.Or) != 1 {
		t.Errorf("filter = %+v", in.Filter)
	}
	body := decode(t, rec)
	items, _ := body["items"].([]any)
	if len(items) != 2 || body["total_count"] != float64(7) {
		t.Errorf("body = %v", body)
	}
}

func TestGlobalOffsetSearchWithNoFieldsReadsTheDefaultPage(t *testing.T) {
	ops := offsetFake()
	if rec := serve(ops, adminOffsetPath, `{}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if in := ops.OffsetGlobal; in == nil || in.Page.Limit != nil || in.Page.Offset != nil {
		t.Errorf("input = %+v", in)
	}
}

func TestOffsetSearchRejectsABadPage(t *testing.T) {
	for _, body := range []string{`{"limit":-1}`, `{"offset":-1}`} {
		ops := offsetFake()
		if rec := serve(ops, adminOffsetPath, body); rec.Code != http.StatusBadRequest || ops.OffsetGlobal != nil {
			t.Errorf("%s: status = %d, called = %v", body, rec.Code, ops.OffsetGlobal != nil)
		}
	}
}

func TestScopedOffsetSearchConvertsTheTarget(t *testing.T) {
	ops := offsetFake()
	rec := serve(ops, scopedOffsetPath, `{"target":{"type":"domain","id":"0192f4a0-0000-7000-8000-00000000aaaa"},"limit":1,"offset":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.OffsetScoped
	if in == nil || len(ops.Targets) != 1 || ops.Targets[0].Type != "domain" || ops.Targets[0].ID.String() != "0192f4a0-0000-7000-8000-00000000aaaa" || *in.Page.Offset != 1 {
		t.Errorf("input = %+v", in)
	}
}

func TestScopedOffsetSearchNeedsATarget(t *testing.T) {
	ops := offsetFake()
	if rec := serve(ops, scopedOffsetPath, `{}`); rec.Code != http.StatusBadRequest || ops.OffsetScoped != nil {
		t.Errorf("status = %d, called = %v", rec.Code, ops.OffsetScoped != nil)
	}
}
