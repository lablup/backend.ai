package registrystore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func (e env) newServerOfType(t *testing.T, name, typ, settings string) entity.ContainerRegistryID {
	t.Helper()
	s, err := entityext.NewSettings([]byte(settings))
	if err != nil {
		t.Fatal(err)
	}
	in := newInput(name)
	in.Type, in.Settings = typ, s
	v, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func (e env) newNamespace(t *testing.T, registry entity.ContainerRegistryID, name string) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_namespaces (registry_id, namespace) VALUES ($1, $2)`, registry.UUID(), name); err != nil {
		t.Fatal(err)
	}
}

func (e env) search(t *testing.T, f containerregistry.Filter) map[entity.ContainerRegistryID]bool {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, containerregistry.SearchInput{Filter: f, Page: query.Page{Limit: new(100)}})
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[entity.ContainerRegistryID]bool, len(res.Items))
	for _, it := range res.Items {
		out[it.ID] = true
	}
	return out
}

func wantServers(t *testing.T, what string, got map[entity.ContainerRegistryID]bool, want ...entity.ContainerRegistryID) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d servers, want %d", what, len(got), len(want))
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: server %s is missing", what, id)
		}
	}
}

func TestPurgeRequestsTheDeletion(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("a.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.user, v.ID); err == nil {
		t.Error("a user with no permission cannot purge")
	}
	got, err := e.store.Purge(e.admin, v.ID)
	if err != nil || got.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("Purge() = %+v, %v", got, err)
	}
	again, err := e.store.Purge(e.admin, v.ID)
	if err != nil || again.ID != v.ID {
		t.Fatalf("a repeated Purge() = %+v, %v", again, err)
	}
	_, err = e.store.Purge(e.admin, entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7())))
	if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("a server that does not exist: kind = %v (%v), want NotFound", k, err)
	}
}

func TestSearchFiltersOnTheSettingsOfAType(t *testing.T) {
	e := newEnv(t)
	gitlab := e.newServerOfType(t, "gitlab.example.com", "gitlab", `{"api_endpoint":"https://gitlab.example.com/api"}`)
	ecr := e.newServerOfType(t, "ecr.example.com", "ecr", `{"region":"ap-northeast-2"}`)
	value := func(k, v string) []entityext.KeyValue {
		return []entityext.KeyValue{{Key: k, Value: entityext.StringValue(v)}}
	}
	wantServers(t, "region", e.search(t, containerregistry.Filter{Settings: value("region", "ap-northeast-2")}), ecr)
	wantServers(t, "api_endpoint", e.search(t, containerregistry.Filter{Settings: value("api_endpoint", "https://gitlab.example.com/api")}), gitlab)
	wantServers(t, "another region", e.search(t, containerregistry.Filter{Settings: value("region", "us-east-1")}))
	_, err := e.store.GlobalSearch(e.admin, containerregistry.SearchInput{Filter: containerregistry.Filter{Settings: value("password", "x")}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("an undeclared key: kind = %v (%v), want InvalidInput", k, err)
	}
}

func TestSearchFiltersOnTheNamespacesOfAServer(t *testing.T) {
	e := newEnv(t)
	with, without := e.newServerOfType(t, "a.example.com", "harbor2", `{}`), e.newServerOfType(t, "b.example.com", "harbor2", `{}`)
	e.newNamespace(t, with, "library")
	name := "library"
	match := &containerregistry.NamespaceFilter{Namespace: &query.StringFilter{Equals: &name}}
	yes, no := true, false
	wantServers(t, "some", e.search(t, containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{Some: match}}), with)
	wantServers(t, "none", e.search(t, containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{None: match}}), without)
	wantServers(t, "every", e.search(t, containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{Every: match}}), with, without)
	wantServers(t, "exists", e.search(t, containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{Exists: &yes}}), with)
	wantServers(t, "not exists", e.search(t, containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{Exists: &no}}), without)
	_, err := e.store.GlobalSearch(e.admin, containerregistry.SearchInput{Filter: containerregistry.Filter{Namespaces: &containerregistry.NamespaceRelationFilter{Some: &containerregistry.NamespaceFilter{}}}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("an empty some: kind = %v (%v), want InvalidInput", k, err)
	}
}

func TestSearchAcceptsALabelCondition(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("a.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	no := false
	wantServers(t, "no labels", e.search(t, containerregistry.Filter{Labels: &query.EntityLabelRelationFilter{Exists: &no}}), v.ID)
}
