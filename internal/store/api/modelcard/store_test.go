package modelcardstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

func userCtx(id entity.UserID) context.Context { return ctxOf(id, rbac.User) }

// A project admin who may create in the project and may not read the folder is refused.
func TestCreateNeedsTheReadOfTheFolder(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "ref-create")
	create := map[entity.RuntimeID]rbac.Permission{r.project.Runtime(): rbac.PermissionCreate}
	refused := e.withReader(t, grants{governed: create})
	if _, err := refused.store.Create(userCtx(r.creator), createInput(r, "card")); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create with no READ of the folder = %v, want Forbidden", err)
	}
	allowed := e.withReader(t, grants{governed: create, owned: map[entity.RuntimeID]rbac.Permission{r.folder.Runtime(): rbac.PermissionRead}})
	made, err := allowed.store.Create(userCtx(r.creator), createInput(r, "card"))
	if err != nil || made.Name != "card" || made.VFolderID != r.folder {
		t.Fatalf("create with the READ of the folder = %+v, %v", made, err)
	}
}

// An update that changes the folder needs the READ of the new folder, one that leaves it does not.
func TestUpdateOfTheFolderNeedsItsRead(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "ref-update")
	created, err := e.store.Create(ctxOf(r.creator, rbac.Superadmin), createInput(r, "card"))
	if err != nil {
		t.Fatal(err)
	}
	var second uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('model2', $1, '/mnt/model2', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, r.project.UUID()).Scan(&second); err != nil {
		t.Fatal(err)
	}
	folder := entity.NewID[entity.VFolderKind](second)
	update := map[entity.RuntimeID]rbac.Permission{created.ID.Runtime(): rbac.PermissionUpdate}
	refused := e.withReader(t, grants{owned: update})
	if _, err := refused.store.Update(userCtx(r.creator), created.ID, modelcard.UpdateInput{VFolderID: &folder}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a new folder with no READ = %v, want Forbidden", err)
	}
	title := "t"
	if _, err := refused.store.Update(userCtx(r.creator), created.ID, modelcard.UpdateInput{Title: patch.Set(title)}); err != nil {
		t.Fatalf("an update that leaves the folder = %v", err)
	}
	read := map[entity.RuntimeID]rbac.Permission{created.ID.Runtime(): rbac.PermissionUpdate, folder.Runtime(): rbac.PermissionRead}
	allowed := e.withReader(t, grants{owned: read})
	moved, err := allowed.store.Update(userCtx(r.creator), created.ID, modelcard.UpdateInput{VFolderID: &folder})
	if err != nil || moved.VFolderID != folder {
		t.Fatalf("a new folder with the READ = %+v, %v", moved, err)
	}
	failed, err := refused.store.PartialBulkUpdate(userCtx(r.creator), []modelcard.UpdateItem{{ID: created.ID, Input: modelcard.UpdateInput{VFolderID: &folder}}})
	if err != nil || len(failed.Failed) != 1 || !errors.Is(failed.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("a bulk update of the folder with no READ = %+v, %v, want one Forbidden", failed, err)
	}
}

// A member who reads the cards of the project may not search by the domain scope.
func TestMemberCannotSearchByTheDomainScope(t *testing.T) {
	e := newEnv(t)
	r := e.seed(t, "domain-scope")
	member := e.withReader(t, grants{governed: map[entity.RuntimeID]rbac.Permission{r.project.Runtime(): rbac.PermissionRead}})
	ctx := userCtx(r.creator)
	if _, err := member.store.ScopedSearch(ctx, []modelcard.Scope{modelcard.DomainScope(r.domain)}, modelcard.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a member's search by the domain scope = %v, want Forbidden", err)
	}
	if _, err := e.store.Create(ctxOf(r.creator, rbac.Superadmin), createInput(r, "card")); err != nil {
		t.Fatal(err)
	}
	res, err := member.store.ScopedSearch(ctx, []modelcard.Scope{modelcard.ProjectScope(r.project)}, modelcard.SearchInput{})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("a member's search by the project scope = %+v, %v", res, err)
	}
}
