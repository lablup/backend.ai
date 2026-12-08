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

	r := a.post(t, link, pair)
	wantStatus(t, r, http.StatusOK, "")
	if r.body["domain_id"] != idOf(d) || r.body["container_registry_id"] != reg {
		t.Errorf("link = %v", r.body)
	}
	wantStatus(t, a.post(t, link, pair), http.StatusConflict, "domain_create_conflict")
	wantStatus(t, a.post(t, link, absentDomain), http.StatusNotFound, "domain_create_not-found")
	wantStatus(t, a.post(t, link, absentRegistry), http.StatusNotFound, "domain_create_not-found")
	wantStatus(t, a.post(t, link, `{"domain_id":"not-a-uuid","container_registry_id":"`+reg+`"}`), http.StatusBadRequest, "")

	r = a.post(t, unlink, pair)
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

// A property the schema requires and the body leaves out is a 400, not the zero value of its
// Go type, in every operation that takes the body.
func TestARequiredPropertyLeftOutIsABadRequest(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg").UUID().String()
	missingDomain, missingRegistry := `{"container_registry_id":"`+reg+`"}`, `{"domain_id":"`+idOf(d)+`"}`
	const prefix = "/v2/domain-container-registries/"
	for _, op := range []string{"link", "unlink"} {
		t.Run(op, func(t *testing.T) {
			wantStatus(t, a.post(t, prefix+op, missingRegistry), http.StatusBadRequest, "request_validate_bad-request")
			wantStatus(t, a.post(t, prefix+op, missingDomain), http.StatusBadRequest, "request_validate_bad-request")
			wantStatus(t, a.post(t, prefix+op, `{}`), http.StatusBadRequest, "request_validate_bad-request")
		})
	}
	for _, op := range []string{"partial-bulk-link", "partial-bulk-unlink"} {
		t.Run(op, func(t *testing.T) {
			wantStatus(t, a.post(t, prefix+op, `{"items":[`+missingRegistry+`]}`), http.StatusBadRequest, "request_validate_bad-request")
		})
	}
	t.Run("a nil UUID is the same as a missing one", func(t *testing.T) {
		nilID := "00000000-0000-0000-0000-000000000000"
		wantStatus(t, a.post(t, prefix+"link", `{"domain_id":"`+nilID+`","container_registry_id":"`+reg+`"}`), http.StatusBadRequest, "request_validate_bad-request")
	})
}
