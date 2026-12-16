package credentialstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// newOwnedDomain inserts a domain with its graph node and returns the scope of its credentials.
func newOwnedDomain(t *testing.T, e env) credential.Scope {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "rel-"+uuid.Must(uuid.NewV7()).String()[:8]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	domain := entity.NewID[entity.DomainKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, domain.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return credential.DomainScope(domain)
}

// newReachedNamespace inserts a namespace under a new server and relates the credential to it.
func newReachedNamespace(t *testing.T, e env, cred entity.CredentialID, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	registry := insertRegistry(t, e, "harbor2")
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO container_registry_namespaces (registry_id, namespace) VALUES ($1, $2) RETURNING id`, registry.UUID(), name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id) VALUES ($1, $2)`, cred.UUID(), id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ContainerRegistryNamespaceKind](id)
}

func wantCredentials(t *testing.T, what string, res query.Result[credential.Credential], want ...entity.CredentialID) {
	t.Helper()
	if len(res.Items) != len(want) {
		t.Fatalf("%s: %d credentials, want %d", what, len(res.Items), len(want))
	}
	got := map[entity.CredentialID]bool{}
	for _, it := range res.Items {
		got[it.ID] = true
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: credential %s is missing", what, id)
		}
	}
}

func TestScopedSearchFiltersOnTheNamespacesACredentialReaches(t *testing.T) {
	e := newEnv(t)
	scope := newOwnedDomain(t, e)
	create := func(name string) entity.CredentialID {
		in := basicInput(name)
		in.Scope = &scope
		v, err := e.store.Create(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	reaching, idle := create("reaching"), create("idle")
	newReachedNamespace(t, e, reaching, "library")
	search := func(f credential.Filter) query.Result[credential.Credential] {
		t.Helper()
		res, err := e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	name := "library"
	match := &credential.NamespaceFilter{Namespace: &query.StringFilter{Equals: &name}}
	yes, no := true, false
	wantCredentials(t, "some", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Some: match}}), reaching)
	wantCredentials(t, "none", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{None: match}}), idle)
	wantCredentials(t, "every", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Every: match}}), reaching, idle)
	wantCredentials(t, "exists", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Exists: &yes}}), reaching)
	wantCredentials(t, "not exists", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Exists: &no}}), idle)
	other := "elsewhere"
	notMatching := &credential.NamespaceFilter{Namespace: &query.StringFilter{Equals: &other}}
	wantCredentials(t, "every of another name", search(credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Every: notMatching}}), idle)
	wantCredentials(t, "nested", search(credential.Filter{Or: []credential.Filter{
		{Namespaces: &credential.NamespaceRelationFilter{Some: match}},
		{Namespaces: &credential.NamespaceRelationFilter{Exists: &no}},
	}}), reaching, idle)
	_, err := e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{Filter: credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Some: &credential.NamespaceFilter{}}}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("an empty some: kind = %v (%v), want InvalidInput", k, err)
	}
}

func TestScopedSearchAcceptsALabelCondition(t *testing.T) {
	e := newEnv(t)
	scope := newOwnedDomain(t, e)
	in := basicInput("plain")
	in.Scope = &scope
	v, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	no := false
	res, err := e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{Filter: credential.Filter{Labels: &query.EntityLabelRelationFilter{Exists: &no}}})
	if err != nil {
		t.Fatal(err)
	}
	wantCredentials(t, "no labels", res, v.ID)
}

// Every credential kind a server type takes is a kind of the credential domain, and the kinds
// of the server types are the kinds the credential domain declares.
func TestServerTypesTakeKnownKinds(t *testing.T) {
	infos, err := containerregistry.TypeInfos()
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range infos {
		for _, name := range info.CredentialTypes {
			if _, ok, err := credential.KindOf(name); err != nil || !ok {
				t.Errorf("%s takes the credential kind %q, which the credential domain does not declare (%v)", info.Name, name, err)
			}
		}
	}
	for _, name := range []string{containerregistry.CredentialBasic, containerregistry.CredentialToken, containerregistry.CredentialAWSKey, containerregistry.CredentialKeypair} {
		if _, ok, err := credential.KindOf(name); err != nil || !ok {
			t.Errorf("the kind %q of the server types is not a credential kind (%v)", name, err)
		}
	}
}

// The namespace condition of a search names at most 1000 namespaces: one more is invalid.
func TestTheNamespaceConditionHasALimit(t *testing.T) {
	e := newEnv(t)
	scope := newOwnedDomain(t, e)
	in := basicInput("reaching")
	in.Scope = &scope
	v, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	registry := insertRegistry(t, e, "harbor2")
	add := func(from, to int) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_namespaces (registry_id, namespace)
			SELECT $1, 'bulk-' || g FROM generate_series($2::int, $3::int) g`, registry.UUID(), from, to); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id)
			SELECT $1, n.id FROM container_registry_namespaces n WHERE n.registry_id = $2 AND n.namespace = ANY(SELECT 'bulk-' || g FROM generate_series($3::int, $4::int) g)`,
			v.ID.UUID(), registry.UUID(), from, to); err != nil {
			t.Fatal(err)
		}
	}
	prefix := "bulk-"
	search := func() (query.Result[credential.Credential], error) {
		match := &credential.NamespaceFilter{Namespace: &query.StringFilter{StartsWith: &prefix}}
		return e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{Filter: credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Some: match}}})
	}
	add(1, 1000)
	res, err := search()
	if err != nil {
		t.Fatal(err)
	}
	wantCredentials(t, "1000 namespaces", res, v.ID)
	add(1001, 1001)
	_, err = search()
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("1001 namespaces: kind = %v (%v), want InvalidInput", k, err)
	}
	// every counts the namespaces that do not match: more than 1000 of them are invalid too.
	none := "none-"
	notMatching := &credential.NamespaceFilter{Namespace: &query.StringFilter{StartsWith: &none}}
	_, err = e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{Filter: credential.Filter{Namespaces: &credential.NamespaceRelationFilter{Every: notMatching}}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput || !strings.Contains(err.Error(), "do not match") {
		t.Errorf("every over 1001 linked namespaces: kind = %v (%v), want InvalidInput naming the namespaces that do not match", k, err)
	}
}
