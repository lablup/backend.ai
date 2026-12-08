package domainsrest_test

import (
	"net/http"
	"testing"
)

func TestLinkAndUnlinkRegistry(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg").UUID().String()
	pair := `{"domain_id":"` + idOf(d) + `","container_registry_id":"` + reg + `"}`
	absentDomain := `{"domain_id":"` + newID() + `","container_registry_id":"` + reg + `"}`
	absentRegistry := `{"domain_id":"` + idOf(d) + `","container_registry_id":"` + newID() + `"}`
	const link, unlink = "/v2/domain-container-registries/link", "/v2/domain-container-registries/unlink"

	for _, round := range []string{"first", "again"} {
		r := a.post(t, link, pair)
		wantStatus(t, r, http.StatusOK, "")
		if r.body["domain_id"] != idOf(d) || r.body["container_registry_id"] != reg {
			t.Errorf("link %s = %v", round, r.body)
		}
	}
	wantStatus(t, a.post(t, link, absentDomain), http.StatusNotFound, "domain_create_not-found")
	wantStatus(t, a.post(t, link, absentRegistry), http.StatusNotFound, "domain_create_not-found")
	wantStatus(t, a.post(t, link, `{"domain_id":"not-a-uuid","container_registry_id":"`+reg+`"}`), http.StatusBadRequest, "")

	r := a.post(t, unlink, pair)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["domain_id"] != idOf(d) || r.body["container_registry_id"] != reg {
		t.Errorf("unlink = %v", r.body)
	}
	wantStatus(t, a.post(t, unlink, pair), http.StatusNotFound, "domain_purge_not-found")
}

func TestLinkAndUnlinkRegistryByAUser(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg").UUID().String()
	pair := `{"domain_id":"` + idOf(d) + `","container_registry_id":"` + reg + `"}`
	for _, op := range []struct{ path, code string }{
		{"/v2/domain-container-registries/link", "domain_create_forbidden"},
		{"/v2/domain-container-registries/unlink", "domain_purge_forbidden"},
	} {
		wantStatus(t, a.postAs(t, a.env.User, op.path, pair), http.StatusForbidden, op.code)
	}
}
