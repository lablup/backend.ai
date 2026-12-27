package sessionstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// recipe inserts a public session recipe of one revision and one configuration and returns what a
// start from it keeps.
func (e *env) recipe(t *testing.T) *recipeentity.Start {
	t.Helper()
	var id, revision, configuration uuid.UUID
	require.NoError(t, e.Pool.QueryRow(t.Context(), `INSERT INTO recipes (name, kind, scope_type) VALUES (gen_random_uuid()::text, 'session', 'public') RETURNING id`).Scan(&id))
	require.NoError(t, e.Pool.QueryRow(t.Context(), `INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs) VALUES ($1, 1, '{}', '[]') RETURNING id`, id).Scan(&revision))
	require.NoError(t, e.Pool.QueryRow(t.Context(), `INSERT INTO recipe_configurations (revision_id, name, rank, settings, device_condition)
		VALUES ($1, 'cpu', 1, '{}', 'cpu') RETURNING id`, revision).Scan(&configuration))
	return &recipeentity.Start{RecipeID: entity.NewID[recipeentity.Kind](id), Source: recipeentity.Source{
		RevisionID:      new(entity.NewFieldID[recipeentity.RevisionKind](revision)),
		ConfigurationID: new(entity.NewFieldID[recipeentity.ConfigurationKind](configuration)),
		ChangedFields:   []string{"tag"},
	}}
}

func (e *env) start(name string, from *recipeentity.Start) (session.Session, error) {
	image := entity.NewID[entity.ImageKind](e.Image)
	return e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name, Started: from,
		ResourceGroupID: new(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "1"}}},
	})
}

// A create keeps the revision it was settled from though the recipe moved on, and refuses a
// recipe deleted after it was settled.
func TestCreateKeepsTheSettledRevisionOfARecipe(t *testing.T) {
	e := newEnv(t)
	from := e.recipe(t)
	var later uuid.UUID
	require.NoError(t, e.Pool.QueryRow(t.Context(), `INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs) VALUES ($1, 2, '{}', '[]') RETURNING id`, from.RecipeID.UUID()).Scan(&later))
	_, err := e.Pool.Exec(t.Context(), `UPDATE recipes SET current_revision_id = $2 WHERE id = $1`, from.RecipeID.UUID(), later)
	require.NoError(t, err)

	made, err := e.start("kept", from)
	require.NoError(t, err)
	var revision uuid.UUID
	var changed []string
	require.NoError(t, e.Pool.QueryRow(t.Context(), `SELECT recipe_revision_id, recipe_changed_fields FROM sessions WHERE id = $1`,
		made.ID.UUID()).Scan(&revision, &changed))
	require.Equal(t, from.Source.RevisionID.UUID(), revision)
	require.Equal(t, []string{"tag"}, changed)

	_, err = e.Pool.Exec(t.Context(), `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, from.RecipeID.UUID())
	require.NoError(t, err)
	_, err = e.start("deleted", from)
	wantKind(t, err, errcode.Conflict)
}

// A create that overlaps the purge of its recipe waits for it and tells the recipe is gone.
func TestCreateOverlappingAPurgeOfItsRecipe(t *testing.T) {
	e := newEnv(t)
	from := e.recipe(t)
	purge, err := e.Pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = purge.Rollback(t.Context()) }()
	_, err = purge.Exec(t.Context(), `DELETE FROM recipes WHERE id = $1`, from.RecipeID.UUID())
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := e.start("overlap", from)
		done <- err
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.Pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)
	require.NoError(t, purge.Commit(t.Context()))
	wantKind(t, <-done, errcode.NotFound)
}
