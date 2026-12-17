package imagestore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
)

// addAgent inserts an agent on a new resource group and returns its id.
func addAgent(t *testing.T, e *imagestoretest.Env) entity.AgentID {
	t.Helper()
	tail := uuid.Must(uuid.NewV7()).String()[24:]
	var profile, group, agent uuid.UUID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fair-share', '{}') RETURNING id`, "sp"+tail).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail, profile).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO agents (name, resource_group_id, schedulable, version, architecture) VALUES ($1, $2, true, '1', 'x86_64') RETURNING id`, "a"+tail, group).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.AgentKind](agent)
}

func installOn(t *testing.T, e *imagestoretest.Env, agent entity.AgentID, images ...entity.ImageID) {
	t.Helper()
	for _, id := range images {
		if _, err := e.Pool.Exec(t.Context(), `INSERT INTO agent_image_relations (agent_id, image_id) VALUES ($1, $2)`, agent.UUID(), id.UUID()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSearchInstalledReturnsTheImagesOfTheAgent(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	a, b, c := e.Image(t, ns, "a", scanned), e.Image(t, ns, "b", scanned), e.Image(t, ns, "c", scanned)
	agent, other := addAgent(t, e), addAgent(t, e)
	installOn(t, e, agent, a, b)
	installOn(t, e, other, c)

	res, err := e.Store.SearchInstalled(e.Admin, agent, image.SearchInput{})
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("SearchInstalled = %+v, %v, want the two installed images", res, err)
	}
	name := "b"
	res, err = e.Store.SearchInstalled(e.Admin, agent, image.SearchInput{Filter: image.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || res.Total != 1 || res.Items[0].ID != b {
		t.Fatalf("filter by name = %+v, %v, want the image b", res, err)
	}
	res, err = e.Store.SearchInstalled(e.Admin, agent, image.SearchInput{Order: []query.Order[image.OrderField]{{Field: image.OrderName, Direction: query.Desc}}})
	if err != nil || len(res.Items) != 2 || res.Items[0].ID != b || res.Items[1].ID != a {
		t.Fatalf("order by name descending = %+v, %v, want b then a", res, err)
	}
}

func TestSearchInstalledKeepsTheImagesOfEveryState(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	a, b := e.Image(t, ns, "a", scanned), e.Image(t, ns, "b", scanned)
	agent := addAgent(t, e)
	installOn(t, e, agent, a, b)
	if _, err := e.Store.SoftDelete(e.Admin, b); err != nil {
		t.Fatal(err)
	}
	res, err := e.Store.SearchInstalled(e.Admin, agent, image.SearchInput{})
	if err != nil || res.Total != 2 {
		t.Fatalf("SearchInstalled = %+v, %v, want the deleted image too, as BulkGet reads it", res, err)
	}
}

func TestSearchInstalledNeedsTheReadOfTheAgent(t *testing.T) {
	e := newEnv(t)
	agent := addAgent(t, e)
	_, err := e.Store.SearchInstalled(e.User, agent, image.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}
