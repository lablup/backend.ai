package deploymentstore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// recipe inserts a public deployment recipe of one revision and one configuration and returns
// what a start from it keeps.
func (e *env) recipe(t *testing.T) *recipeentity.Start {
	t.Helper()
	id := e.scan(t, `INSERT INTO recipes (name, kind, scope_type) VALUES (gen_random_uuid()::text, 'deployment', 'public') RETURNING id`)
	revision := e.scan(t, `INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs) VALUES ($1, 1, '{}', '[]') RETURNING id`, id)
	configuration := e.scan(t, `INSERT INTO recipe_configurations (revision_id, name, rank, settings, device_condition)
		VALUES ($1, 'cpu', 1, '{}', 'cpu') RETURNING id`, revision)
	return &recipeentity.Start{RecipeID: entity.NewID[recipeentity.Kind](id), Source: recipeentity.Source{
		RevisionID:      new(entity.NewFieldID[recipeentity.RevisionKind](revision)),
		ConfigurationID: new(entity.NewFieldID[recipeentity.ConfigurationKind](configuration)),
		ChangedFields:   []string{"environ"},
	}}
}

// recipeWrites are the creates and the adds of a revision from a recipe, of a deployment and of
// a model deployment.
func (e *env) recipeWrites(t *testing.T, from *recipeentity.Start) map[string]func() error {
	t.Helper()
	made, err := e.createOfPorts(t, portsOf{name: "base"})
	require.NoError(t, err)
	image := e.image(t)
	model, err := e.store.CreateModel(e.admin, e.modelInput(t), noFile())
	require.NoError(t, err)
	return map[string]func() error{
		"create": func() error {
			_, err := e.store.Create(e.admin, deployment.CreateInput{
				ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
				Name: "d-" + suffix(), Revision: revisionOfPorts(image), Started: from,
			}, deployment.ModelFile{})
			return err
		},
		"add": func() error {
			_, err := e.store.AddRevision(e.admin, deployment.AddRevisionInput{
				DeploymentID: made.ID, Revision: revisionOfPorts(image), Started: from,
			}, noFile())
			return err
		},
		"create model": func() error {
			in := e.modelInput(t)
			in.Name, in.Started = "m-"+suffix(), from
			_, err := e.store.CreateModel(e.admin, in, noFile())
			return err
		},
		"add model revision": func() error {
			_, err := e.store.AddModelRevision(e.admin, deployment.AddModelRevisionInput{
				ModelDeploymentID: model.ID, Revision: e.modelInput(t).Revision, Started: from,
			}, noFile())
			return err
		},
	}
}

func TestRevisionsKeepTheRecipeTheyStartFrom(t *testing.T) {
	e := newEnv(t)
	from := e.recipe(t)
	for name, write := range e.recipeWrites(t, from) {
		require.NoError(t, write(), name)
	}
	// A model revision and the deployment revision made from it both keep the recipe.
	for table, rows := range map[string]int{"deployment_revisions": 4, "model_revisions": 2} {
		require.Equal(t, rows, e.count(t, `SELECT count(*) FROM `+table+` WHERE recipe_revision_id = $1
			AND recipe_configuration_id = $2 AND recipe_changed_fields = '{environ}'`,
			from.Source.RevisionID.UUID(), from.Source.ConfigurationID.UUID()), table)
	}

	e.exec(t, `UPDATE recipes SET state = 'deleted', deleted_at = now() WHERE id = $1`, from.RecipeID.UUID())
	for name, write := range e.recipeWrites(t, from) {
		t.Run(name, func(t *testing.T) { wantKind(t, write(), errcode.Conflict) })
	}
}

// A write that overlaps the purge of its recipe waits for it and tells the recipe is gone.
func TestWritesOverlappingAPurgeOfTheirRecipe(t *testing.T) {
	for _, name := range []string{"create", "add", "create model", "add model revision"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			from := e.recipe(t)
			write := e.recipeWrites(t, from)[name]
			purge, err := e.pool.Begin(t.Context())
			require.NoError(t, err)
			defer func() { _ = purge.Rollback(t.Context()) }()
			_, err = purge.Exec(t.Context(), `DELETE FROM recipes WHERE id = $1`, uuid.UUID(from.RecipeID.UUID()))
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() { done <- write() }()
			require.Eventually(t, func() bool {
				var waiting bool
				err := e.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
				return err == nil && waiting
			}, 10*time.Second, 10*time.Millisecond)
			require.NoError(t, purge.Commit(t.Context()))
			wantKind(t, <-done, errcode.NotFound)
		})
	}
}
