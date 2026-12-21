package projectsrest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

type fakeImages struct {
	project entity.ProjectID
	in      image.SearchInput
	res     query.Result[image.Image]
}

func (f *fakeImages) SearchOfProject(_ context.Context, id entity.ProjectID, in image.SearchInput) (query.Result[image.Image], error) {
	f.project, f.in = id, in
	return f.res, nil
}

func searchImages(t *testing.T, f *fakeImages, project uuid.UUID, body string) gen.ImagePage {
	t.Helper()
	var in gen.SearchImagesOfProjectInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	h := &Handler{images: f}
	res, err := h.SearchImagesOfProject(t.Context(), gen.SearchImagesOfProjectRequestObject{ProjectId: project, Body: &in})
	if err != nil {
		t.Fatal(err)
	}
	return gen.ImagePage(res.(gen.SearchImagesOfProject200JSONResponse))
}

func TestSearchImagesOfProjectReadsTheNameAndArchitectureConditions(t *testing.T) {
	project, creator := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	f := &fakeImages{res: query.Result[image.Image]{Items: []image.Image{{Name: "python"}}, Total: 1}}
	page := searchImages(t, f, project, `{"filter":{"name":{"equals":"python"},"architecture":{"equals":"x86_64"}},"limit":1}`)
	if f.project.UUID() != project {
		t.Errorf("project = %v, want %v", f.project.UUID(), project)
	}
	if n := f.in.Filter.Name; n == nil || n.Equals == nil || *n.Equals != "python" {
		t.Errorf("name = %+v, want equals python", n)
	}
	if a := f.in.Filter.Architecture; a == nil || a.Equals == nil || *a.Equals != "x86_64" {
		t.Errorf("architecture = %+v, want equals x86_64", a)
	}
	if l := f.in.Page.Limit; l == nil || *l != 1 {
		t.Errorf("limit = %v, want 1", l)
	}
	if page.TotalCount != 1 || len(page.Items) != 1 || page.Items[0].Name != "python" {
		t.Errorf("page = %+v, want the one image", page)
	}

	f = &fakeImages{}
	searchImages(t, f, project, `{"filter":{"customized":true,"creator_id":{"equals":"`+creator.String()+`"}}}`)
	if c := f.in.Filter.Customized; c == nil || !*c {
		t.Errorf("customized = %v, want true", c)
	}
	if c := f.in.Filter.CreatorID; c == nil || c.Equals == nil || *c.Equals != creator {
		t.Errorf("creator = %+v, want equals %v", c, creator)
	}
}

func TestSearchImagesOfProjectReadsTheOrderKeys(t *testing.T) {
	f := &fakeImages{}
	searchImages(t, f, uuid.Must(uuid.NewV7()), `{"order_by":[{"name":"asc"}]}`)
	if got := f.in.Order; len(got) != 1 || got[0].Field != image.OrderName || got[0].Direction != query.Asc {
		t.Errorf("order = %+v, want name ascending", got)
	}
	f = &fakeImages{}
	searchImages(t, f, uuid.Must(uuid.NewV7()), `{"order_by":[{"created_at":"desc"}]}`)
	if got := f.in.Order; len(got) != 1 || got[0].Field != image.OrderCreatedAt || got[0].Direction != query.Desc {
		t.Errorf("order = %+v, want created_at descending", got)
	}
}
