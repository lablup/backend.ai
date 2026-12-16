package namespacestore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// linkDomain relates the namespace to the domain.
func (e env) linkDomain(t *testing.T, ns entity.ContainerRegistryNamespaceID, domain entity.DomainID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO domain_container_registry_relations (domain_id, namespace_id) VALUES ($1, $2)`, domain.UUID(), ns.UUID()); err != nil {
		t.Fatal(err)
	}
}

// newImage inserts a ready image of the namespace.
func (e env) newImage(t *testing.T, ns entity.ContainerRegistryNamespaceID, name string) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO images
		(name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		VALUES ($1, 'registry.example.com', 'lib', $1, 'latest', $2, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json)`, name, ns.UUID()); err != nil {
		t.Fatal(err)
	}
}

// newCredential inserts a ready credential with its graph node and links it to the namespaces.
func (e env) newCredential(t *testing.T, namespaces ...entity.ContainerRegistryNamespaceID) entity.CredentialID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, settings, secret) VALUES ($1, 'token', '{}', 'x') RETURNING id`, "c-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	cred := entity.NewID[entity.CredentialKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, cred.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, ns := range namespaces {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id) VALUES ($1, $2)`, id, ns.UUID()); err != nil {
			t.Fatal(err)
		}
	}
	return cred
}

func idsOf(items []registrynamespace.Namespace) map[entity.ContainerRegistryNamespaceID]bool {
	out := make(map[entity.ContainerRegistryNamespaceID]bool, len(items))
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func wantIDs(t *testing.T, what string, items []registrynamespace.Namespace, want ...entity.ContainerRegistryNamespaceID) {
	t.Helper()
	got := idsOf(items)
	if len(got) != len(want) {
		t.Fatalf("%s: %d namespaces, want %d", what, len(got), len(want))
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: namespace %s is missing", what, id)
		}
	}
}

// A domain scope reads the namespaces related to the domain and a project scope those related
// to the project: the roles of one do not show the namespaces of the other.
func TestScopedSearchReadsTheRelationsOfEachScope(t *testing.T) {
	e := newEnv(t)
	project, domain := e.newProjectIn(t)
	byDomain, byProject, unrelated := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com"), e.newNamespace(t, "c.example.com")
	e.linkDomain(t, byDomain, domain)
	if _, err := e.store.Projects().Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: byProject}); err != nil {
		t.Fatal(err)
	}
	search := func(scopes ...registrynamespace.Scope) []registrynamespace.Namespace {
		t.Helper()
		res, err := e.store.ScopedSearch(e.admin, scopes, registrynamespace.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		return res.Items
	}
	wantIDs(t, "domain scope", search(registrynamespace.DomainScope(domain)), byDomain)
	wantIDs(t, "project scope", search(registrynamespace.ProjectScope(project)), byProject)
	wantIDs(t, "domain and project scope", search(registrynamespace.DomainScope(domain), registrynamespace.ProjectScope(project)), byDomain, byProject)
	if idsOf(search(registrynamespace.DomainScope(domain), registrynamespace.ProjectScope(project)))[unrelated] {
		t.Error("an unrelated namespace is in the scope")
	}
	if _, err := e.store.ScopedSearch(e.user, []registrynamespace.Scope{registrynamespace.DomainScope(domain)}, registrynamespace.SearchInput{}); err == nil {
		t.Error("a user with no permission in the scope cannot search it")
	}
}

func TestScopedSearchWithNoScopeIsInvalid(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.ScopedSearch(e.admin, nil, registrynamespace.SearchInput{})
	wantKind(t, "a search with no scope", err, errcode.InvalidInput)
}

func (e env) search(t *testing.T, f registrynamespace.Filter) []registrynamespace.Namespace {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, registrynamespace.SearchInput{Filter: f, Page: query.Page{Limit: new(100)}})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

func TestSearchFiltersOnTheProjectsOfANamespace(t *testing.T) {
	e := newEnv(t)
	project := e.newProject(t)
	linked, other := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	if _, err := e.store.Projects().Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: linked}); err != nil {
		t.Fatal(err)
	}
	pid := project.UUID()
	match := &registrynamespace.ProjectFilter{ProjectID: &query.UUIDFilter{Equals: &pid}}
	yes, no := true, false
	wantIDs(t, "some", e.search(t, registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{Some: match}}), linked)
	wantIDs(t, "none", e.search(t, registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{None: match}}), other)
	wantIDs(t, "every", e.search(t, registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{Every: match}}), linked, other)
	wantIDs(t, "exists", e.search(t, registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{Exists: &yes}}), linked)
	wantIDs(t, "not exists", e.search(t, registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{Exists: &no}}), other)
	_, err := e.store.GlobalSearch(e.admin, registrynamespace.SearchInput{Filter: registrynamespace.Filter{Projects: &registrynamespace.ProjectRelationFilter{Some: &registrynamespace.ProjectFilter{}}}})
	wantKind(t, "an empty some", err, errcode.InvalidInput)
}

func TestSearchFiltersOnTheImagesOfANamespace(t *testing.T) {
	e := newEnv(t)
	withImage, without := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	e.newImage(t, withImage, "python")
	name := "python"
	match := &registrynamespace.ImageFilter{Name: &query.StringFilter{Equals: &name}}
	yes := true
	wantIDs(t, "some", e.search(t, registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{Some: match}}), withImage)
	wantIDs(t, "none", e.search(t, registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{None: match}}), without)
	wantIDs(t, "exists", e.search(t, registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{Exists: &yes}}), withImage)
	deleted := lifecycle.StatePurging
	purging := &registrynamespace.ImageFilter{State: &query.EnumFilter[lifecycle.State]{Equals: &deleted}}
	wantIDs(t, "an image state", e.search(t, registrynamespace.Filter{Images: &registrynamespace.ImageRelationFilter{Some: purging}}))
}

func TestSearchAcceptsALabelCondition(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	no := false
	wantIDs(t, "no labels", e.search(t, registrynamespace.Filter{Labels: &query.EntityLabelRelationFilter{Exists: &no}}), ns)
}

func TestPurgeRequestsTheDeletion(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	if _, err := e.store.Purge(e.user, ns); err == nil {
		t.Error("a user with no permission cannot purge")
	}
	got, err := e.store.Purge(e.admin, ns)
	if err != nil || got.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("Purge() = %+v, %v", got, err)
	}
	again, err := e.store.Purge(e.admin, ns)
	if err != nil || again.ID != ns || again.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("a repeated Purge() = %+v, %v", again, err)
	}
	missing := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	_, err = e.store.Purge(e.admin, missing)
	wantKind(t, "a namespace that does not exist", err, errcode.NotFound)
}

func TestPartialBulkPurgeKeepsTheFailedItemsApart(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	missing := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	res, err := e.store.PartialBulkPurge(e.admin, []entity.ContainerRegistryNamespaceID{ns, missing})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != ns || res.Successes[0].DesiredState != lifecycle.DesiredPurged {
		t.Errorf("Successes = %+v", res.Successes)
	}
	if len(res.Failed) != 1 || res.Failed[0].ID != missing {
		t.Fatalf("Failed = %+v", res.Failed)
	}
	if k, ok := errcode.KindOf(res.Failed[0].Err); !ok || k != errcode.NotFound {
		t.Errorf("failure kind = %v, want NotFound", k)
	}
}

func TestListByRegistryPagesEachServer(t *testing.T) {
	e := newEnv(t)
	first, second := e.newServer(t, "a.example.com"), e.newServer(t, "b.example.com")
	var want []entity.ContainerRegistryNamespaceID
	for _, name := range []string{"x", "y"} {
		ns, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: first, Namespace: name})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, ns.ID)
	}
	other, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: second, Namespace: "z"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.ListByRegistry(e.admin, registrynamespace.RegistryListInput{Registries: []entity.ContainerRegistryID{first, second}})
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 {
		t.Fatalf("ListByRegistry() = %+v, %v", res, err)
	}
	for _, list := range res.Successes {
		switch list.RegistryID {
		case first:
			wantIDs(t, "first server", list.Page.Items, want...)
		case second:
			wantIDs(t, "second server", list.Page.Items, other.ID)
		default:
			t.Errorf("unexpected server %s", list.RegistryID)
		}
	}
}

func TestListByCredentialPagesEachCredential(t *testing.T) {
	e := newEnv(t)
	reached, unreached := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	cred := e.newCredential(t, reached)
	res, err := e.store.ListByCredential(e.admin, registrynamespace.CredentialListInput{Credentials: []entity.CredentialID{cred}})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 0 {
		t.Fatalf("ListByCredential() = %+v, %v", res, err)
	}
	wantIDs(t, "the namespaces of the credential", res.Successes[0].Page.Items, reached)
	if idsOf(res.Successes[0].Page.Items)[unreached] {
		t.Error("a namespace the credential does not reach is listed")
	}
}
