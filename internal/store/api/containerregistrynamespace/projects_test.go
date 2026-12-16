package namespacestore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// newProject inserts a ready project in a new domain and provisions the nodes of both.
func (e env) newProject(t *testing.T) entity.ProjectID {
	t.Helper()
	project, _ := e.newProjectIn(t)
	return project
}

// newProjectIn is newProject and answers the domain of the project too.
func (e env) newProjectIn(t *testing.T) (entity.ProjectID, entity.DomainID) {
	t.Helper()
	var domainID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domainID, "p"+suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	domain := entity.NewID[entity.DomainKind](domainID)
	project := entity.NewID[entity.ProjectKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	g := graph.New()
	if err := g.ProvisionGlobal(t.Context(), tx, domain.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := g.ProvisionIn(t.Context(), tx, project.Runtime(), []entity.RuntimeID{domain.Runtime()}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return project, domain
}

func (e env) newNamespace(t *testing.T, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	ns, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: e.newServer(t, name), Namespace: "library"})
	if err != nil {
		t.Fatal(err)
	}
	return ns.ID
}

func wantKind(t *testing.T, what string, err error, want errcode.Kind) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no error, want %v", what, want)
	}
	if k, ok := errcode.KindOf(err); !ok || k != want {
		t.Fatalf("%s: kind = %v (%v), want %v", what, k, err, want)
	}
}

func TestProjectLinkAndUnlink(t *testing.T) {
	e := newEnv(t)
	p := e.store.Projects()
	project, ns := e.newProject(t), e.newNamespace(t, "a.example.com")
	rel := registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: ns}
	if _, err := p.Link(e.admin, rel); err != nil {
		t.Fatal(err)
	}
	_, err := p.Link(e.admin, rel)
	wantKind(t, "link of a related pair", err, errcode.Conflict)
	got, err := p.BulkGet(e.admin, []registrynamespace.ProjectRelation{rel})
	if err != nil || len(got.Successes) != 1 {
		t.Fatalf("BulkGet() = %+v, %v", got, err)
	}
	if _, err := p.Unlink(e.admin, rel); err != nil {
		t.Fatal(err)
	}
	_, err = p.Unlink(e.admin, rel)
	wantKind(t, "unlink of a pair not related", err, errcode.NotFound)
}

func TestProjectDefaultIsOne(t *testing.T) {
	e := newEnv(t)
	p := e.store.Projects()
	project := e.newProject(t)
	first, second := e.newNamespace(t, "a.example.com"), e.newNamespace(t, "b.example.com")
	if _, err := p.Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: first, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	_, err := p.Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: second, IsDefault: true})
	wantKind(t, "a second default", err, errcode.Conflict)
	if _, err := p.Link(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: second}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpdateDefault(e.admin, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: second, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM project_container_registry_relations WHERE project_id = $1 AND is_default`, project.UUID()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("defaults = %d, want 1", n)
	}
}

func TestProjectLinkErrors(t *testing.T) {
	e := newEnv(t)
	p := e.store.Projects()
	project, ns := e.newProject(t), e.newNamespace(t, "a.example.com")
	if _, err := p.Link(e.user, registrynamespace.ProjectRelation{ProjectID: project, NamespaceID: ns}); err == nil {
		t.Error("a user with no permission cannot link")
	}
	res, err := p.PartialBulkLink(e.admin, []registrynamespace.ProjectRelation{
		{ProjectID: project, NamespaceID: ns},
		{ProjectID: project, NamespaceID: entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))},
	})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("PartialBulkLink() = %+v, %v", res, err)
	}
}

// newNamespaceOfType is newNamespace under a server of the type.
func (e env) newNamespaceOfType(t *testing.T, name, typ string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	ns, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: e.newServerOfType(t, name, typ), Namespace: "library"})
	if err != nil {
		t.Fatal(err)
	}
	return ns.ID
}

// requestNamespacePurge asks the purge of the namespace.
func (e env) requestNamespacePurge(t *testing.T, id entity.ContainerRegistryNamespaceID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registry_namespaces SET desired_state = 'purged' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
}
