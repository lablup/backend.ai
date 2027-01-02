package domainstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
)

// modelStore is the row of the model-store project of a domain.
type modelStore struct {
	name, kind, description, state    string
	noCreator, defaultResource        bool
	defaultStorage                    bool
	id, resourcePolicy, storagePolicy uuid.UUID
}

func (e *env) modelStoreOf(t *testing.T, id entity.DomainID) modelStore {
	t.Helper()
	var m modelStore
	err := e.pool.QueryRow(t.Context(), `SELECT p.id, p.name, p.type, p.description, p.state, p.creator_id IS NULL,
		rp.is_project_default, sp.is_project_default, rp.id, sp.id
		FROM projects p
		JOIN resource_policies rp ON rp.id = p.resource_policy_id
		JOIN storage_policies sp ON sp.id = p.storage_policy_id
		WHERE p.domain_id = $1`, id.UUID()).Scan(&m.id, &m.name, &m.kind, &m.description, &m.state, &m.noCreator,
		&m.defaultResource, &m.defaultStorage, &m.resourcePolicy, &m.storagePolicy)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCreateMakesTheModelStoreProjectOfTheDomain(t *testing.T) {
	e := newEnv(t)
	var preset uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO role_presets (name, scope_type, auto_assign) VALUES ('store-member', 'project', true) RETURNING id`).Scan(&preset); err != nil {
		t.Fatal(err)
	}
	d := e.create(t, "team")

	if n := e.count(t, `SELECT count(*) FROM projects WHERE domain_id = $1`, d.ID.UUID()); n != 1 {
		t.Fatalf("projects of the domain = %d, want 1", n)
	}
	m := e.modelStoreOf(t, d.ID)
	if m.name != project.ModelStoreName || m.kind != string(project.KindModelStore) ||
		m.description != project.ModelStoreDescription || m.state != "ready" {
		t.Errorf("project = %+v", m)
	}
	if !m.noCreator || !m.defaultResource || !m.defaultStorage {
		t.Errorf("creator and policies = %+v, want no creator and the default policies", m)
	}

	// The domain and the global scope own and govern the project.
	if n := e.count(t, `SELECT count(*) FROM virtual_entities p
		JOIN entity_memberships em ON em.member_entity_id = p.id
		JOIN scope_bindings b ON b.virtual_entity_id = p.id AND b.scope_entity_id = em.virtual_entity_id
		JOIN virtual_entities o ON o.id = em.virtual_entity_id
		WHERE p.entity_type = 'project' AND p.entity_id = $1
			AND ((o.entity_type = 'domain' AND o.entity_id = $2) OR o.entity_type = 'global')`, m.id, d.ID.UUID()); n != 2 {
		t.Errorf("owners that govern = %d, want the domain and global", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities p
		JOIN entity_memberships em ON em.virtual_entity_id = p.id AND em.capped
		JOIN entity_membership_caps c ON c.membership_id = em.id AND c.permission = 1
		JOIN virtual_entities pol ON pol.id = em.member_entity_id
		WHERE p.entity_type = 'project' AND p.entity_id = $1 AND pol.entity_id = ANY($2)`,
		m.id, []uuid.UUID{m.resourcePolicy, m.storagePolicy}); n != 2 {
		t.Errorf("READ shares of the policies = %d, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM roles WHERE scope_type = 'project' AND scope_id = $1 AND role_preset_id = $2`, m.id, preset); n != 1 {
		t.Errorf("preset roles = %d, want 1", n)
	}
	holder := entity.NewID[entity.ProjectKind](m.id).Runtime()
	if got, want := allowedGroups(t, e.pool, holder), "default-authenticated:true:true"; got != want {
		t.Errorf("groups of the project = %q, want %q", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history
		WHERE target_type = 'project' AND target_id = $1 AND category = 'state' AND from_state IS NULL AND to_state = 'ready' AND result = 'success'`, m.id); n != 1 {
		t.Errorf("first state rows = %d, want 1", n)
	}
	if got := e.audits(t); len(got) != 1 || len(got[0].targets) != 1 || got[0].targets[0] != "domain:"+d.ID.UUID().String() {
		t.Errorf("audits = %+v, want one that names the domain alone", got)
	}
}

func TestCreateKeepsNoDomainWhenTheModelStoreFails(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE projects ADD CONSTRAINT no_model_store CHECK (type <> 'model-store')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, domain.CreateInput{Name: "team"}); err == nil {
		t.Fatal("Create succeeded though the model-store project cannot be inserted")
	}
	if n := e.count(t, `SELECT count(*) FROM domains WHERE name = 'team'`); n != 0 {
		t.Errorf("domains = %d, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type IN ('domain', 'project')`); n != 0 {
		t.Errorf("graph nodes = %d, want 0", n)
	}
}

func TestCreateWithNoDefaultProjectPolicyMakesAModelStoreWithoutPolicies(t *testing.T) {
	e := newEnv(t)
	e.markDefaultProjectPolicies(t, false)
	d := e.create(t, "team")

	if n := e.count(t, `SELECT count(*) FROM projects
		WHERE domain_id = $1 AND type = 'model-store' AND resource_policy_id IS NULL AND storage_policy_id IS NULL`, d.ID.UUID()); n != 1 {
		t.Errorf("model-store projects without policies = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities p
		JOIN entity_memberships em ON em.virtual_entity_id = p.id
		JOIN virtual_entities pol ON pol.id = em.member_entity_id
		WHERE p.entity_type = 'project' AND pol.entity_type IN ('resource_policy', 'storage_policy')`); n != 0 {
		t.Errorf("shares of policies = %d, want 0", n)
	}
}
