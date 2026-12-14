package resolver_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func offsetFake() *historyapitest.Fake {
	res := query.Result[history.Record]{Total: 7}
	for _, it := range historyapitest.Items(2) {
		res.Items = append(res.Items, it.Record)
	}
	return &historyapitest.Fake{Offset: res}
}

func TestGlobalOffsetConvertsThePageAndReadsWhatIsSelected(t *testing.T) {
	ops := offsetFake()
	res := post(t, ops, `query { adminTransitionHistories(limit: 2, offset: 4, filter: {result: {equals: FAILURE}}) { totalCount items { id toState } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	in := ops.OffsetGlobal
	if in == nil || *in.Page.Limit != 2 || *in.Page.Offset != 4 || in.Filter.Result == nil || in.Skip != (query.Skip{}) {
		t.Fatalf("input = %+v", in)
	}
	var page struct {
		TotalCount int
		Items      []struct{ ToState string }
	}
	if err := json.Unmarshal(res.Data["adminTransitionHistories"], &page); err != nil || page.TotalCount != 7 || len(page.Items) != 2 || page.Items[0].ToState != "deleted" {
		t.Errorf("page = %+v, %v", page, err)
	}
}

func TestGlobalOffsetSkipsWhatIsNotSelected(t *testing.T) {
	ops := offsetFake()
	post(t, ops, `query { adminTransitionHistories { totalCount } }`, nil)
	if in := ops.OffsetGlobal; in == nil || in.Skip != (query.Skip{Items: true}) {
		t.Errorf("count only: input = %+v", in)
	}
	post(t, ops, `query { adminTransitionHistories { items { id } } }`, nil)
	if in := ops.OffsetGlobal; in == nil || in.Skip != (query.Skip{Total: true}) {
		t.Errorf("rows only: input = %+v", in)
	}
}

func TestScopedOffsetConvertsTheTarget(t *testing.T) {
	ops := offsetFake()
	res := post(t, ops, `query { scopedTransitionHistories(target: {type: "domain", id: "0192f4a0-0000-7000-8000-00000000aaaa"}, limit: 1) { totalCount items { id } } }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("errors = %+v", res.Errors)
	}
	in := ops.OffsetScoped
	if in == nil || len(ops.Targets) != 1 || ops.Targets[0].Type != "domain" || *in.Page.Limit != 1 {
		t.Errorf("input = %+v", in)
	}
}

func TestOffsetRejectsANegativeLimit(t *testing.T) {
	ops := offsetFake()
	res := post(t, ops, `query { adminTransitionHistories(limit: -1) { totalCount } }`, nil)
	if len(res.Errors) != 1 || ops.OffsetGlobal != nil {
		t.Errorf("errors = %+v, called = %v", res.Errors, ops.OffsetGlobal != nil)
	}
}
