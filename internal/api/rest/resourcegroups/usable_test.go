package resourcegroupsrest_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func TestSearchUsableConvertsTheProjectTheFilterAndTheOrder(t *testing.T) {
	mux, f := newAPI(t)
	project := uuid.Must(uuid.NewV7())
	status, body := post(t, mux, "/projects/"+project.String()+"/usable-resource-groups/search", `{"filter":{"name":{"starts_with":"g"},"is_active":true},"limit":5,"order_by":[{"name":"asc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if f.Usable.UUID() != project {
		t.Errorf("project = %s, want %s", f.Usable.UUID(), project)
	}
	in := f.UsableIn
	if in.Filter.Name == nil || *in.Filter.Name.StartsWith != "g" || in.Filter.IsActive == nil || !*in.Filter.IsActive ||
		*in.Page.Limit != 5 || len(in.Order) != 1 || in.Order[0].Field != resourcegroup.OrderName {
		t.Errorf("input = %+v", in)
	}
	if items, _ := body["items"].([]any); len(items) != 1 || body["total_count"] != float64(1) {
		t.Errorf("page = %v", body)
	}
}

func TestSearchUsableRejectsAnEmptyOrder(t *testing.T) {
	mux, _ := newAPI(t)
	project := uuid.Must(uuid.NewV7())
	if status, _ := post(t, mux, "/projects/"+project.String()+"/usable-resource-groups/search", `{"order_by":[]}`); status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
}
