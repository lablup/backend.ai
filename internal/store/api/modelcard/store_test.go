package modelcardstore_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	modelcardstore "github.com/lablup/backend.ai/internal/store/api/modelcard"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func createInput(r storeRows, name string) modelcard.CreateInput {
	return modelcard.CreateInput{ProjectID: r.project, Name: name, VFolderID: r.folder}
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "crud")
	admin := ctxOf(r.creator, rbac.Superadmin)
	title := "A model"
	in := createInput(r, "card")
	in.Title = &title
	in.Framework = []string{"pytorch"}
	in.Requirements = []modelcard.Requirement{{SlotName: "cpu", MinQuantity: "2"}}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	created, err := e.store.Create(admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if created.CreatorID == nil || *created.CreatorID != r.creator || created.AccessLevel != modelcard.AccessInternal || len(created.Requirements) != 1 {
		t.Fatalf("created = %+v", created)
	}
	updated, err := e.store.Update(admin, created.ID, modelcard.UpdateInput{Title: patch.Null[string](), Requirements: []modelcard.Requirement{}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != nil || len(updated.Requirements) != 0 {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

// A second card of the same name in the project is a conflict.
func TestNameConflictInTheProject(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "dup")
	admin := ctxOf(r.creator, rbac.Superadmin)
	if _, err := e.store.Create(admin, createInput(r, "card")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(admin, createInput(r, "card")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
}

func TestCreateRefusesAProjectAndAFolderThatDoNotFit(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "fit")
	admin := ctxOf(r.creator, rbac.Superadmin)
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET type = 'general' WHERE id = $1`, r.project.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(admin, createInput(r, "card")); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a project that is not a model store = %v, want InvalidInput", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET type = 'model-store' WHERE id = $1`, r.project.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE vfolders SET usage_mode = 'general' WHERE id = $1`, r.folder.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(admin, createInput(r, "card")); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a folder that is not a model folder = %v, want InvalidInput", err)
	}
}

// A user with no relation to the project of a card cannot read it.
func TestUserOfAnotherProjectCannotRead(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "other")
	created, err := e.store.Create(ctxOf(r.creator, rbac.Superadmin), createInput(r, "card"))
	if err != nil {
		t.Fatal(err)
	}
	stranger := ctxOf(newUserID(), rbac.User)
	if _, err := e.store.Get(stranger, created.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("Get by a user of another project = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(stranger, modelcard.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.ScopedSearch(stranger, []modelcard.Scope{modelcard.ProjectScope(r.project)}, modelcard.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("scoped search of another project = %v, want Forbidden", err)
	}
}

func TestScopedSearchByProjectAndDomain(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "scoped")
	admin := ctxOf(r.creator, rbac.Superadmin)
	if _, err := e.store.Create(admin, createInput(r, "one")); err != nil {
		t.Fatal(err)
	}
	name := "one"
	in := modelcard.SearchInput{Filter: modelcard.Filter{Name: &query.StringFilter{Equals: &name}}}
	for _, scope := range []modelcard.Scope{modelcard.ProjectScope(r.project), modelcard.DomainScope(r.domain), modelcard.UserScope(r.creator)} {
		res, err := e.store.ScopedSearch(admin, []modelcard.Scope{scope}, in)
		if err != nil || len(res.Items) != 1 || res.Items[0].Name != "one" {
			t.Fatalf("ScopedSearch(%v) = %+v, %v", scope, res, err)
		}
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := modelcardstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
