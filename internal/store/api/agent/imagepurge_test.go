package agentstore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// purgeSetup is an env with the agent agent-1 and two images.
type purgeSetup struct {
	*env
	agent  agent.Agent
	images []entity.ImageID
}

func purgeEnv(t *testing.T) purgeSetup {
	t.Helper()
	e := newEnv(t)
	if _, err := e.reporter.Report(t.Context(), report("agent-1", epoch())); err != nil {
		t.Fatal(err)
	}
	return purgeSetup{env: e, agent: e.agentByName(t, "agent-1"), images: []entity.ImageID{e.image(t, "img-a"), e.image(t, "img-b")}}
}

func (e purgeSetup) purges(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM agent_image_purges WHERE agent_id = $1`, e.agent.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPurgeImagesInsertsAPendingRequestAndAnswersWithTheAgent(t *testing.T) {
	e := purgeEnv(t)
	got, err := e.store.PurgeImages(e.admin, agent.PurgeImagesInput{ID: e.agent.ID, ImageIDs: e.images, Force: true})
	if err != nil || got.ID != e.agent.ID {
		t.Fatalf("PurgeImages = %+v, %v, want the agent", got, err)
	}
	var status string
	var force, noPrune bool
	err = e.pool.QueryRow(t.Context(), `SELECT status, force, no_prune FROM agent_image_purges WHERE agent_id = $1`, e.agent.ID).Scan(&status, &force, &noPrune)
	if err != nil || status != "pending" || !force || noPrune {
		t.Fatalf("row = %s force=%v no_prune=%v, %v, want pending with force", status, force, noPrune, err)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT i.image_id, i.name FROM agent_image_purge_images i JOIN agent_image_purges p ON p.id = i.purge_id WHERE p.agent_id = $1 ORDER BY i.ordinal`, e.agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err := rows.Scan(&id, &name); err != nil || id != e.images[len(names)].UUID() {
			t.Fatalf("image %d = %v %s, %v", len(names), id, name, err)
		}
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"img-a", "img-b"}) {
		t.Fatalf("names = %v, want the canonical names in the order of the request", names)
	}
}

func TestPurgeImagesIsForASuperadminOnly(t *testing.T) {
	e := purgeEnv(t)
	if _, err := e.store.PurgeImages(e.user, agent.PurgeImagesInput{ID: e.agent.ID, ImageIDs: e.images}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PurgeImages by a user = %v, want Forbidden", err)
	}
	if n := e.purges(t); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}

func TestPurgeImagesOfAnUnknownAgentIsNotFound(t *testing.T) {
	e := purgeEnv(t)
	missing := entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.PurgeImages(e.admin, agent.PurgeImagesInput{ID: missing, ImageIDs: e.images}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("PurgeImages of an unknown agent = %v, want NotFound", err)
	}
}

func TestPurgeImagesRefusesAnUnknownImageAndABadList(t *testing.T) {
	e := purgeEnv(t)
	unknown := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	for name, list := range map[string][]entity.ImageID{
		"unknown image": {e.images[0], unknown}, "no image": nil, "a repeated image": {e.images[0], e.images[0]},
	} {
		if _, err := e.store.PurgeImages(e.admin, agent.PurgeImagesInput{ID: e.agent.ID, ImageIDs: list}); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: PurgeImages = %v, want InvalidInput", name, err)
		}
	}
	if n := e.purges(t); n != 0 {
		t.Fatalf("requests = %d, want 0 after the refused requests", n)
	}
}

func TestPurgingAnAgentDeletesItsImagePurgeRequests(t *testing.T) {
	e := purgeEnv(t)
	if _, err := e.store.PurgeImages(e.admin, agent.PurgeImagesInput{ID: e.agent.ID, ImageIDs: e.images}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE runtime_objects SET observed_state = 'lost' WHERE target_type = 'agent' AND target_id = $1`, e.agent.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, e.agent.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.purges(t); n != 0 {
		t.Fatalf("requests of the purged agent = %d, want 0", n)
	}
}

func TestDeletingAnImageKeepsItsNameInTheRequest(t *testing.T) {
	e := purgeEnv(t)
	if _, err := e.store.PurgeImages(e.admin, agent.PurgeImagesInput{ID: e.agent.ID, ImageIDs: e.images}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM images WHERE id = $1`, e.images[0].UUID()); err != nil {
		t.Fatal(err)
	}
	var withImage, total int
	err := e.pool.QueryRow(t.Context(), `SELECT count(image_id), count(*) FROM agent_image_purge_images`).Scan(&withImage, &total)
	if err != nil || withImage != 1 || total != 2 {
		t.Fatalf("images with a row = %d of %d, %v, want 1 of 2", withImage, total, err)
	}
}
