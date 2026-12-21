package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi/resourcegroupapitest"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/api/vfolderautomountapi"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

// The fakes answer the parent and the list under it. ScopedSearch is not set, so a field that
// calls it panics: a list field under a parent reads with ListUnder.

type parentVFolders struct{ vfolderapi.Ops }

func (parentVFolders) Get(_ context.Context, id entity.VFolderID) (vfolder.VFolder, error) {
	return vfolder.VFolder{ID: id}, nil
}

func (parentVFolders) ListUnder(context.Context, vfolder.Scope, vfolder.SearchInput) (query.Result[vfolder.VFolder], error) {
	return query.Result[vfolder.VFolder]{Items: []vfolder.VFolder{}}, nil
}

type parentProjects struct{ projectapi.Ops }

func (parentProjects) Get(_ context.Context, id entity.ProjectID) (project.Project, error) {
	return project.Project{ID: id}, nil
}

func (parentProjects) ListUnder(context.Context, project.Scope, project.SearchInput) (query.Result[project.Project], error) {
	return query.Result[project.Project]{Items: []project.Project{}}, nil
}

func (parentProjects) SearchDeployments(context.Context, entity.ProjectID, deployment.SearchInput) (query.Result[deployment.Deployment], error) {
	return query.Result[deployment.Deployment]{Items: []deployment.Deployment{}}, nil
}

type parentUsers struct{ userapi.Ops }

func (parentUsers) Get(_ context.Context, id entity.UserID) (user.User, error) {
	return user.User{ID: id}, nil
}

func (parentUsers) ListUnder(context.Context, user.Scope, user.SearchInput) (query.Result[user.User], error) {
	return query.Result[user.User]{Items: []user.User{}}, nil
}

type parentAutoMounts struct{ vfolderautomountapi.Ops }

func (parentAutoMounts) ListUnder(context.Context, vfolderautomount.Scope, vfolderautomount.SearchInput) (query.Result[vfolderautomount.AutoMount], error) {
	return query.Result[vfolderautomount.AutoMount]{Items: []vfolderautomount.AutoMount{}}, nil
}

// A list field under a parent the acting user may read is an empty page when the user may not
// read the children: the parent still reads, and the field is not an error.
func TestListFieldsUnderAParentAnswerAnEmptyPage(t *testing.T) {
	res := &resolver.Resolver{History: &historyapitest.Fake{}}
	res.UseVFolders(parentVFolders{})
	res.UseProjects(parentProjects{})
	res.UseUsers(parentUsers{})
	res.UseResourceGroups((&resourcegroupapitest.Fake{}).Stores())
	res.UseVFolderAutoMounts(parentAutoMounts{})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	id := newID()
	for name, q := range map[string]string{
		"VFolder.autoMounts":     `query { vfolder(id: "` + id + `") { autoMounts { totalCount items { entityId } } } }`,
		"Project.autoMounts":     `query { project(id: "` + id + `") { vfolderAutoMounts { totalCount } } }`,
		"Project.resourceGroups": `query { project(id: "` + id + `") { resourceGroups { totalCount } } }`,
		"User.resourceGroups":    `query { user(id: "` + id + `") { resourceGroups { totalCount } } }`,
		"Project.deployments":    `query { project(id: "` + id + `") { deployments { totalCount } } }`,
		"Project.users":          `query { project(id: "` + id + `") { users { totalCount } } }`,
		"Project.vfolders":       `query { project(id: "` + id + `") { vfolders { totalCount } } }`,
		"User.autoMounts":        `query { user(id: "` + id + `") { vfolderAutoMounts { totalCount } } }`,
		"User.projects":          `query { user(id: "` + id + `") { projects { totalCount } } }`,
		"User.vfolders":          `query { user(id: "` + id + `") { vfolders { totalCount } } }`,
	} {
		t.Run(name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"query": q})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var out response
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("body %q: %v", rec.Body, err)
			}
			if len(out.Errors) > 0 {
				t.Fatalf("errors = %+v", out.Errors)
			}
		})
	}
}
