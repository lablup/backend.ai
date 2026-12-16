package projectsrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

func TestResponseTypeIsAMemberOfTheEnum(t *testing.T) {
	for _, k := range []project.Kind{project.KindGeneral, project.KindModelStore, project.KindPersonal} {
		got := response(project.Project{Type: k}).Type
		if !got.Valid() {
			t.Errorf("type of %q = %q, not a member of the enum", k, got)
		}
	}
}

func TestTypeFilterNamesTheKindOfTheDomain(t *testing.T) {
	model := gen.ProjectType("model_store")
	f, err := baseFilter(gen.AdminProjectFilter{Type: &gen.ProjectTypeEnumFilter{Equals: &model}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Type == nil || f.Type.Equals == nil || *f.Type.Equals != project.KindModelStore {
		t.Fatalf("filter = %+v, want the kind model-store", f.Type)
	}
}

type fakeOps struct {
	projectapi.Ops
	lists query.Partial[entity.ProjectID, resourcegroup.ProjectAssignmentList]
}

func (f fakeOps) ResourceGroupAssignmentLists(context.Context, []entity.ProjectID) (query.Partial[entity.ProjectID, resourcegroup.ProjectAssignmentList], error) {
	return f.lists, nil
}

type fakeStorage struct {
	lists query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList]
}

func (f fakeStorage) ProjectAssignmentLists(context.Context, []entity.ProjectID) (query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList], error) {
	return f.lists, nil
}

func TestResponsesFillBothAssignmentLists(t *testing.T) {
	id := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	rg := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	sg := entity.NewID[entity.StorageGroupKind](uuid.Must(uuid.NewV7()))
	h := &Handler{
		ops: fakeOps{lists: query.Partial[entity.ProjectID, resourcegroup.ProjectAssignmentList]{Successes: []resourcegroup.ProjectAssignmentList{
			{ProjectID: id, Items: []resourcegroup.ProjectAssignment{{ScopeID: id, ResourceGroupID: rg}}},
		}}},
		storage: fakeStorage{lists: query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList]{Successes: []storagegroup.ProjectAssignmentList{
			{ProjectID: id, Items: []storagegroup.ProjectAssignment{{ProjectID: id, Assignment: storagegroup.Assignment{StorageGroupID: sg}}}},
		}}},
	}
	got, err := h.responses(t.Context(), []project.Project{{ID: id}, {ID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].ResourceGroupAssignments) != 1 || got[0].ResourceGroupAssignments[0].ResourceGroupId != rg.UUID() {
		t.Errorf("resource group assignments = %+v, want the one of the project", got[0].ResourceGroupAssignments)
	}
	if len(got[0].StorageGroupAssignments) != 1 || got[0].StorageGroupAssignments[0].StorageGroupId != sg.UUID() {
		t.Errorf("storage group assignments = %+v, want the one of the project", got[0].StorageGroupAssignments)
	}
	if got[1].ResourceGroupAssignments == nil || got[1].StorageGroupAssignments == nil {
		t.Error("the lists of a project with no assignment are nil, want empty")
	}
}
