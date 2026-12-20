package resolver_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
)

const linkMutation = `mutation($input: DomainContainerRegistryPairInput!) { linkDomainContainerRegistry(input: $input) { id domainId containerRegistryId } }`
const unlinkMutation = `mutation($input: DomainContainerRegistryPairInput!) { unlinkDomainContainerRegistry(input: $input) { purgedId domainId containerRegistryId } }`

func TestLinkAndUnlinkRegistry(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg")
	pair := map[string]any{"input": map[string]any{"domainId": idOf(d), "containerRegistryId": reg.UUID().String()}}
	absent := map[string]any{"input": map[string]any{"domainId": newID(), "containerRegistryId": reg.UUID().String()}}
	want := compat.EncodePairID("DomainContainerRegistry", d.ID.UUID(), reg.UUID())

	r := a.admin(t, linkMutation, pair)
	wantOK(t, r)
	if n := node(t, r, "linkDomainContainerRegistry"); n["id"] != want || n["domainId"] != idOf(d) || n["containerRegistryId"] != reg.UUID().String() {
		t.Errorf("link = %v", n)
	}
	wantCode(t, a.admin(t, linkMutation, pair), "domain_create_conflict")
	wantCode(t, a.admin(t, linkMutation, absent), "domain_create_not-found")
	wantCode(t, a.post(t, a.env.User, linkMutation, pair), "domain_create_forbidden")

	wantCode(t, a.post(t, a.env.User, unlinkMutation, pair), "domain_purge_forbidden")
	r = a.admin(t, unlinkMutation, pair)
	wantOK(t, r)
	if n := node(t, r, "unlinkDomainContainerRegistry"); n["purgedId"] != want || n["domainId"] != idOf(d) || n["containerRegistryId"] != reg.UUID().String() {
		t.Errorf("unlink = %v", n)
	}
	wantCode(t, a.admin(t, unlinkMutation, pair), "domain_purge_not-found")
}

func TestNodeOfARelation(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	linked, other := a.env.Registry(t, "linked"), a.env.Registry(t, "other")
	wantOK(t, a.admin(t, linkMutation, map[string]any{"input": map[string]any{"domainId": idOf(d), "containerRegistryId": linked.UUID().String()}}))
	pairID := func(registry uuid.UUID) string {
		return compat.EncodePairID("DomainContainerRegistry", d.ID.UUID(), registry)
	}
	const q = `query($id: ID!) { node(id: $id) { id ... on DomainContainerRegistry { domainId containerRegistryId } } }`
	const qs = `query($ids: [ID!]!) { nodes(ids: $ids) { id ... on Domain { name } ... on DomainContainerRegistry { containerRegistryId } } }`

	r := a.admin(t, q, map[string]any{"id": pairID(linked.UUID())})
	wantOK(t, r)
	if n := node(t, r, "node"); n["id"] != pairID(linked.UUID()) || n["domainId"] != idOf(d) || n["containerRegistryId"] != linked.UUID().String() {
		t.Errorf("node = %v", n)
	}
	nulls := map[string]string{
		"a pair that is not linked":    pairID(other.UUID()),
		"a domain that does not exist": compat.EncodePairID("DomainContainerRegistry", uuid.Must(uuid.NewV7()), linked.UUID()),
		"a row id of the type":         compat.EncodeRelayID("DomainContainerRegistry", linked.UUID()),
		"a pair id of another type":    compat.EncodePairID(typeWithNoLoader, d.ID.UUID(), linked.UUID()),
		"a pair id of Domain":          compat.EncodePairID("Domain", d.ID.UUID(), linked.UUID()),
	}
	for name, id := range nulls {
		r := a.admin(t, q, map[string]any{"id": id})
		wantOK(t, r)
		if string(r.Data["node"]) != "null" {
			t.Errorf("%s = %s, want null", name, r.Data["node"])
		}
	}
	// A user with no READ on the ends gets null.
	r = a.post(t, a.env.User, q, map[string]any{"id": pairID(linked.UUID())})
	wantOK(t, r)
	if string(r.Data["node"]) != "null" {
		t.Errorf("an unreadable relation = %s, want null", r.Data["node"])
	}
	wantCode(t, a.admin(t, q, map[string]any{"id": "!"}), "relay_read_bad-request")

	// The two forms in one call keep their order.
	r = a.admin(t, qs, map[string]any{"ids": []string{pairID(linked.UUID()), relayID(d), pairID(other.UUID()), pairID(linked.UUID())}})
	wantOK(t, r)
	var nodes []map[string]any
	if err := json.Unmarshal(r.Data["nodes"], &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 4 || nodes[0]["containerRegistryId"] != linked.UUID().String() || nodes[1]["name"] != "alpha" || nodes[2] != nil || nodes[3]["id"] != pairID(linked.UUID()) {
		t.Errorf("nodes = %v", nodes)
	}
}

func TestNodesLimit(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `query($ids: [ID!]!) { nodes(ids: $ids) { id } }`
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = compat.EncodeRelayID("Domain", uuid.Must(uuid.NewV7()))
		}
		out[0] = relayID(d)
		return out
	}
	if resolver.MaxNodes != 100 {
		t.Fatalf("MaxNodes = %d, BEP-1086 says 100", resolver.MaxNodes)
	}
	r := a.admin(t, q, map[string]any{"ids": ids(100)})
	wantOK(t, r)
	var nodes []map[string]any
	if err := json.Unmarshal(r.Data["nodes"], &nodes); err != nil || len(nodes) != 100 || nodes[0]["id"] != relayID(d) {
		t.Errorf("100 ids = %d nodes, %v", len(nodes), err)
	}
	wantCode(t, a.admin(t, q, map[string]any{"ids": ids(101)}), "request_validate_bad-request")
}
