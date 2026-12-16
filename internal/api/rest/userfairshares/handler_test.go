package userfairsharesrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/fairshareapi"
	userfairsharesrest "github.com/lablup/backend.ai/internal/api/rest/userfairshares"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
)

const (
	scopedPath = "/api/v2/user-fair-shares/scoped/search"
	weightPath = "/api/v2/user-fair-shares/weight"
	rg1        = "0192f4a0-0000-7000-8000-0000000000a1"
	rg2        = "0192f4a0-0000-7000-8000-0000000000a2"
	target     = "0192f4a0-0000-7000-8000-0000000000d1"
	project    = "0192f4a0-0000-7000-8000-0000000000b1"
)

// fake records the calls of the handler.
type fake struct {
	fairshareapi.UserOps
	scoped *fairshare.ScopedSearchInput
	upsert *fairshare.UpsertUserWeight
}

func (f *fake) ScopedSearch(_ context.Context, in fairshare.ScopedSearchInput) (query.Result[fairshare.UserShare], error) {
	f.scoped = &in
	return query.Result[fairshare.UserShare]{Items: []fairshare.UserShare{share()}, Total: 3}, nil
}

func (f *fake) Upsert(_ context.Context, in fairshare.UpsertUserWeight) (fairshare.UserShare, error) {
	f.upsert = &in
	return share(), nil
}

func share() fairshare.UserShare {
	w, eff := query.Decimal("2.5"), query.Decimal("2.5")
	return fairshare.UserShare{
		Share:  fairshare.Share{ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.MustParse(rg1)), Weight: &w, EffectiveWeight: eff, Snapshot: fairshare.DefaultSnapshot()},
		UserID: entity.NewID[entity.UserKind](uuid.MustParse(target)), ProjectID: entity.NewID[entity.ProjectKind](uuid.MustParse(project)),
	}
}

func serve(ops *fake, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	userfairsharesrest.Mount(mux, "/api", ops, validate.New())
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	return out
}

func TestScopedSearchConvertsTheRequestAndThePage(t *testing.T) {
	ops := &fake{}
	rec := serve(ops, http.MethodPost, scopedPath, `{"scope":{"resource_group_ids":["`+rg1+`","`+rg2+`"]},"limit":5,"offset":2,
		"order_by":[{"fair_share_factor":"desc"}],"filter":{"user_id":{"equals":"`+target+`"},"fair_share_factor":{"greater_than":"0.5"}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.scoped
	if in == nil || len(in.ResourceGroups) != 2 || in.ResourceGroups[1].UUID() != uuid.MustParse(rg2) {
		t.Fatalf("scoped input = %+v", in)
	}
	if *in.Page.Limit != 5 || *in.Page.Offset != 2 {
		t.Errorf("page = %+v", in.Page)
	}
	if len(in.Order) != 1 || in.Order[0] != (query.Order[fairshare.OrderField]{Field: fairshare.OrderFairShareFactor, Direction: query.Desc}) {
		t.Errorf("order = %+v", in.Order)
	}
	if in.Filter.UserID == nil || in.Filter.FairShareFactor == nil || in.Filter.FairShareFactor.GreaterThan == nil {
		t.Errorf("filter = %+v", in.Filter)
	}
	got := decode(t, rec)
	if got["total_count"] != float64(3) {
		t.Errorf("total_count = %v", got["total_count"])
	}
	item := got["items"].([]any)[0].(map[string]any)
	if item["resource_group_id"] != rg1 || item["weight"] != "2.5" || item["effective_weight"] != "2.5" || item["user_id"] != target || item["project_id"] != project {
		t.Errorf("item = %v", item)
	}
	if _, ok := item["calculation_snapshot"].(map[string]any); !ok {
		t.Errorf("calculation_snapshot = %v", item["calculation_snapshot"])
	}
}

func TestScopedSearchWithoutAScopeIsABadRequest(t *testing.T) {
	ops := &fake{}
	if rec := serve(ops, http.MethodPost, scopedPath, `{"scope":{"resource_group_ids":[]}}`); rec.Code != http.StatusBadRequest || ops.scoped != nil {
		t.Fatalf("status = %d, scoped = %v, want 400 and no call", rec.Code, ops.scoped)
	}
}

func TestUpsertPassesTheWeight(t *testing.T) {
	ops := &fake{}
	rec := serve(ops, http.MethodPut, weightPath, `{"resource_group_id":"`+rg1+`","user_id":"`+target+`","project_id":"`+project+`","weight":"2.5"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if ops.upsert == nil || ops.upsert.ResourceGroupID.UUID() != uuid.MustParse(rg1) || ops.upsert.Weight == nil || *ops.upsert.Weight != "2.5" || ops.upsert.UserID.UUID() != uuid.MustParse(target) || ops.upsert.ProjectID.UUID() != uuid.MustParse(project) {
		t.Fatalf("upsert = %+v", ops.upsert)
	}
	if got := decode(t, rec); got["weight"] != "2.5" {
		t.Errorf("weight = %v", got["weight"])
	}
}

func TestUpsertWithANullWeightUsesTheDefault(t *testing.T) {
	ops := &fake{}
	if rec := serve(ops, http.MethodPut, weightPath, `{"resource_group_id":"`+rg1+`","user_id":"`+target+`","project_id":"`+project+`","weight":null}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if ops.upsert == nil || ops.upsert.Weight != nil {
		t.Fatalf("upsert = %+v, want no weight", ops.upsert)
	}
}

func TestUpsertWithAWeightThatIsNotADecimalIsABadRequest(t *testing.T) {
	ops := &fake{}
	if rec := serve(ops, http.MethodPut, weightPath, `{"resource_group_id":"`+rg1+`","user_id":"`+target+`","project_id":"`+project+`","weight":"heavy"}`); rec.Code != http.StatusBadRequest || ops.upsert != nil {
		t.Fatalf("status = %d, upsert = %v, want 400 and no call", rec.Code, ops.upsert)
	}
}
