package networksrest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/networkapi"
	"github.com/lablup/backend.ai/internal/api/rest/networks/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// fakeOps answers every operation with one network and records the scopes of a scoped search.
type fakeOps struct {
	net     network.Network
	scopes  []network.Scope
	input   network.SearchInput
	created network.CreateInput
	updated network.UpdateInput
}

// Create checks the input as the store does.
func (f *fakeOps) Create(_ context.Context, in network.CreateInput) (network.Network, error) {
	if err := in.Validate(); err != nil {
		return network.Network{}, err
	}
	f.created = in
	f.net.AllowedScope = in.Scope()
	return f.net, nil
}

func (f *fakeOps) Get(context.Context, entity.NetworkID) (network.Network, error) { return f.net, nil }

func (f *fakeOps) BulkGet(context.Context, []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error) {
	return query.Partial[entity.NetworkID, network.Network]{Successes: []network.Network{f.net}}, nil
}

// Update checks the input as the store does.
func (f *fakeOps) Update(_ context.Context, _ entity.NetworkID, in network.UpdateInput) (network.Network, error) {
	if err := in.Validate(); err != nil {
		return network.Network{}, err
	}
	f.updated = in
	if in.AllowedScope != nil {
		f.net.AllowedScope = *in.AllowedScope
	}
	return f.net, nil
}

func (f *fakeOps) Purge(context.Context, entity.NetworkID) (network.Network, error) {
	n := f.net
	n.DesiredState = network.DesiredPurged
	return n, nil
}

func (f *fakeOps) PartialBulkPurge(context.Context, []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error) {
	return query.Partial[entity.NetworkID, network.Network]{Successes: []network.Network{f.net}}, nil
}

func (f *fakeOps) GlobalSearch(_ context.Context, in network.SearchInput) (query.Result[network.Network], error) {
	f.input = in
	return query.Result[network.Network]{Items: []network.Network{f.net}, Total: 1}, nil
}

func (f *fakeOps) ListUnder(ctx context.Context, scope network.Scope, in network.SearchInput) (query.Result[network.Network], error) {
	return f.ScopedSearch(ctx, []network.Scope{scope}, in)
}

func (f *fakeOps) ScopedSearch(_ context.Context, scopes []network.Scope, in network.SearchInput) (query.Result[network.Network], error) {
	f.scopes, f.input = scopes, in
	return query.Result[network.Network]{Items: []network.Network{f.net}, Total: 1}, nil
}

func newFake() *fakeOps {
	return &fakeOps{net: network.Network{
		ID: entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7())), Name: "n", Driver: "bridge",
		ProjectID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())),
		State: network.StateCreating, CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(2, 0),
	}}
}

func serve(t *testing.T, ops networkapi.Ops, c call) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Mount(mux, "", ops, validate.New())
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// call is one request and the status it is answered with.
type call struct {
	method, path, body string
	status             int
}

// Every path of the tag has a handler: none answers 404.
func TestEveryRouteAnswers(t *testing.T) {
	ops := newFake()
	id, project := ops.net.ID.UUID().String(), ops.net.ProjectID.UUID().String()
	for _, c := range []call{
		{http.MethodPost, "/v2/networks", `{"project_id":"` + project + `","name":"n"}`, http.StatusAccepted},
		{http.MethodGet, "/v2/networks/" + id, "", http.StatusOK},
		{http.MethodPatch, "/v2/networks/" + id, `{"name":"m"}`, http.StatusOK},
		{http.MethodPost, "/v2/networks/" + id + "/purge", "", http.StatusAccepted},
		{http.MethodPost, "/v2/networks/partial-bulk-purge", `{"ids":["` + id + `"]}`, http.StatusAccepted},
		{http.MethodPost, "/v2/networks/search", `{}`, http.StatusOK},
		{http.MethodPost, "/v2/networks/scoped/search", `{"scope":{"project_ids":["` + project + `"]}}`, http.StatusOK},
	} {
		if rec := serve(t, ops, c); rec.Code != c.status {
			t.Errorf("%s %s = %d (%s), want %d", c.method, c.path, rec.Code, rec.Body.String(), c.status)
		}
	}
}

func TestTheAllowedScopeIsCreatedUpdatedAndRead(t *testing.T) {
	ops := newFake()
	id, project := ops.net.ID.UUID().String(), ops.net.ProjectID.UUID().String()
	rec := serve(t, ops, call{http.MethodPost, "/v2/networks", `{"project_id":"` + project + `","name":"n"}`, 0})
	if rec.Code != http.StatusAccepted || ops.created.Scope() != network.AllowedIsolated || !strings.Contains(rec.Body.String(), `"allowed_scope":"isolated"`) {
		t.Fatalf("create without a scope = %d %s, input %+v, want isolated", rec.Code, rec.Body.String(), ops.created)
	}
	rec = serve(t, ops, call{http.MethodPost, "/v2/networks", `{"project_id":"` + project + `","name":"n","allowed_scope":"project"}`, 0})
	if rec.Code != http.StatusAccepted || ops.created.Scope() != network.AllowedProject || !strings.Contains(rec.Body.String(), `"allowed_scope":"project"`) {
		t.Fatalf("create with the scope project = %d %s, input %+v", rec.Code, rec.Body.String(), ops.created)
	}
	rec = serve(t, ops, call{http.MethodPatch, "/v2/networks/" + id, `{"allowed_scope":"isolated"}`, 0})
	if rec.Code != http.StatusOK || ops.updated.AllowedScope == nil || *ops.updated.AllowedScope != network.AllowedIsolated || ops.updated.Name != nil {
		t.Fatalf("update of the scope only = %d %s, input %+v", rec.Code, rec.Body.String(), ops.updated)
	}
	if rec = serve(t, ops, call{http.MethodGet, "/v2/networks/" + id, "", 0}); !strings.Contains(rec.Body.String(), `"allowed_scope":"isolated"`) {
		t.Errorf("get = %s, want the allowed scope", rec.Body.String())
	}
}

func TestAnAllowedScopeOutsideTheEnumIsRejected(t *testing.T) {
	ops := newFake()
	id, project := ops.net.ID.UUID().String(), ops.net.ProjectID.UUID().String()
	for _, c := range []call{
		{http.MethodPost, "/v2/networks", `{"project_id":"` + project + `","name":"n","allowed_scope":"everyone"}`, http.StatusBadRequest},
		{http.MethodPatch, "/v2/networks/" + id, `{"allowed_scope":"everyone"}`, http.StatusBadRequest},
		{http.MethodPatch, "/v2/networks/" + id, `{"allowed_scope":""}`, http.StatusBadRequest},
	} {
		if rec := serve(t, ops, c); rec.Code != c.status {
			t.Errorf("%s %s %s = %d (%s), want %d", c.method, c.path, c.body, rec.Code, rec.Body.String(), c.status)
		}
	}
}

func TestResponseNamesTheDomainAndTheRequest(t *testing.T) {
	n := newFake().net
	got := response(n)
	if got.DomainId != n.DomainID.UUID() || got.State != gen.Creating || got.DesiredState != nil {
		t.Fatalf("response = %+v, want the domain, creating and no request", got)
	}
	n.DesiredState = network.DesiredPurged
	if d := response(n).DesiredState; d == nil || *d != gen.Purged {
		t.Errorf("desired state = %v, want purged", d)
	}
}

func TestScopedSearchTakesDomainsAndProjects(t *testing.T) {
	d, p := []uuid.UUID{uuid.Must(uuid.NewV7())}, []uuid.UUID{uuid.Must(uuid.NewV7())}
	ops := newFake()
	_, err := (&Handler{ops: ops}).ScopedSearchNetworks(t.Context(), gen.ScopedSearchNetworksRequestObject{Body: &gen.ScopedSearchNetworksJSONRequestBody{
		Scope: gen.NetworkScope{DomainIds: &d, ProjectIds: &p},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.scopes) != 2 || ops.scopes[0].Kind != network.ScopeDomain || ops.scopes[1].Kind != network.ScopeProject {
		t.Fatalf("scopes = %+v", ops.scopes)
	}
}

func TestScopedSearchNeedsAnId(t *testing.T) {
	_, err := (&Handler{ops: newFake()}).ScopedSearchNetworks(t.Context(), gen.ScopedSearchNetworksRequestObject{Body: &gen.ScopedSearchNetworksJSONRequestBody{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a scope with no id: %v, want invalid input", err)
	}
}

func TestFilterTakesEveryCondition(t *testing.T) {
	name, driver := "a", "bridge"
	state := gen.Ready
	got, err := adminFilter(gen.AdminNetworkFilter{
		Name: &gen.StringFilter{StartsWith: &name}, Driver: &gen.StringFilter{Equals: &driver},
		State: &gen.NetworkStateEnumFilter{Equals: &state},
		OR:    &[]gen.AdminNetworkFilter{{Name: &gen.StringFilter{Equals: &name}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name == nil || got.Driver == nil || got.State == nil || *got.State.Equals != network.StateReady || len(got.Or) != 1 || !got.HasState() {
		t.Fatalf("filter = %+v", got)
	}
}

func TestAStateOutsideTheEnumIsInvalid(t *testing.T) {
	bad := gen.NetworkState("gone")
	_, err := scopedFilter(gen.ScopedNetworkFilter{State: &gen.NetworkStateEnumFilter{Equals: &bad}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown state: %v, want invalid input", err)
	}
}

func TestOrdersKeepTheKeyOrder(t *testing.T) {
	asc, desc := gen.Asc, gen.Desc
	got, err := orders([]gen.NetworkOrderBy{{Name: &asc}, {UpdatedAt: &desc}})
	if err != nil || len(got) != 2 || got[0].Field != network.OrderName || got[0].Direction != query.Asc || got[1].Field != network.OrderUpdatedAt || got[1].Direction != query.Desc {
		t.Fatalf("orders = %+v, %v", got, err)
	}
}
