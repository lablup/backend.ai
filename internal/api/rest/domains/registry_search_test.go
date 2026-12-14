package domainsrest_test

import (
	"net/http"
	"testing"
)

const registrySearch = "/v2/domain-container-registries/search"

func TestGlobalSearchDomainContainerRegistries(t *testing.T) {
	a := newAPI(t)
	d1, d2 := a.env.Create(t, "d1"), a.env.Create(t, "d2")
	r1, r2 := a.env.Registry(t, "r1").UUID().String(), a.env.Registry(t, "r2").UUID().String()
	for _, p := range [][2]string{{idOf(d1), r1}, {idOf(d1), r2}, {idOf(d2), r1}} {
		wantStatus(t, a.post(t, "/v2/domain-container-registries/link", `{"domain_id":"`+p[0]+`","container_registry_id":"`+p[1]+`"}`), http.StatusOK, "")
	}
	count := func(body string) float64 {
		t.Helper()
		r := a.post(t, registrySearch, body)
		wantStatus(t, r, http.StatusOK, "")
		n, _ := r.body["total_count"].(float64)
		return n
	}
	if got := count(`{}`); got != 3 {
		t.Errorf("all = %v, want 3", got)
	}
	if got := count(`{"filter":{"domain_id":{"equals":"` + idOf(d1) + `"}}}`); got != 2 {
		t.Errorf("by domain = %v, want 2", got)
	}
	if got := count(`{"filter":{"container_registry_id":{"equals":"` + r1 + `"},"NOT":[{"domain_id":{"equals":"` + idOf(d1) + `"}}]}}`); got != 1 {
		t.Errorf("and not = %v, want 1", got)
	}
	r := a.post(t, registrySearch, `{"limit":1,"offset":1}`)
	wantStatus(t, r, http.StatusOK, "")
	if items, _ := r.body["items"].([]any); len(items) != 1 || r.body["total_count"] != float64(3) {
		t.Errorf("page = %v", r.body)
	}
	wantStatus(t, a.post(t, registrySearch, `{"limit":-1}`), http.StatusBadRequest, "")
	wantStatus(t, a.postAs(t, a.env.User, registrySearch, `{}`), http.StatusForbidden, "domain_search_forbidden")
}

func TestSearchDomainsByTheRegistryRelations(t *testing.T) {
	a := newAPI(t)
	linked := a.env.Create(t, "linked")
	a.env.Create(t, "bare")
	reg := a.env.Registry(t, "r").UUID().String()
	wantStatus(t, a.post(t, "/v2/domain-container-registries/link", `{"domain_id":"`+idOf(linked)+`","container_registry_id":"`+reg+`"}`), http.StatusOK, "")
	total := func(filter string) float64 {
		t.Helper()
		r := a.post(t, "/v2/domains/search", `{"filter":{"container_registries":`+filter+`}}`)
		wantStatus(t, r, http.StatusOK, "")
		n, _ := r.body["total_count"].(float64)
		return n
	}
	byRegistry := `{"container_registry_id":{"equals":"` + reg + `"}}`
	for filter, want := range map[string]float64{
		`{"exists":true}`:              1,
		`{"exists":false}`:             1,
		`{"some":` + byRegistry + `}`:  1,
		`{"none":` + byRegistry + `}`:  1,
		`{"every":` + byRegistry + `}`: 2,
	} {
		if got := total(filter); got != want {
			t.Errorf("%s = %v, want %v", filter, got, want)
		}
	}
	for _, bad := range []string{`{"some":{}}`, `{"every":{}}`, `{"none":{}}`, `{}`} {
		wantStatus(t, a.post(t, "/v2/domains/search", `{"filter":{"container_registries":`+bad+`}}`), http.StatusBadRequest, "domain_search_bad-request")
	}
}
