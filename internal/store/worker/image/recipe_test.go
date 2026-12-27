package workerimage_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	workerimage "github.com/lablup/backend.ai/internal/store/worker/image"
)

// verifiedRecipe inserts a public recipe with one verified configuration and returns the ids of
// the revision and the configuration.
func verifiedRecipe(t *testing.T, pool *pgxpool.Pool) (revision, configuration uuid.UUID) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `WITH r AS (INSERT INTO recipes (name, kind, scope_type, updated_at)
			VALUES ('r', 'session', 'public', '2020-01-01') RETURNING id),
		v AS (INSERT INTO recipe_revisions (recipe_id, number) SELECT id, 1 FROM r RETURNING id),
		c AS (INSERT INTO recipe_configurations (revision_id, name, rank, device_condition)
			SELECT id, 'c', 1, 'cpu' FROM v RETURNING id, revision_id),
		s AS (INSERT INTO recipe_device_supports (revision_id, configuration_id, status, verified_at)
			SELECT revision_id, id, 'verified', '2020-01-01' FROM c)
		SELECT revision_id, id FROM c`).Scan(&revision, &configuration)
	if err != nil {
		t.Fatal(err)
	}
	return revision, configuration
}

func recipeState(t *testing.T, pool *pgxpool.Pool, revision uuid.UUID) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(t.Context(), `SELECT concat_ws('|', r.updated_at, s.status, s.verified_at)
		FROM recipe_revisions v JOIN recipes r ON r.id = v.recipe_id JOIN recipe_device_supports s ON s.revision_id = v.id
		WHERE v.id = $1`, revision).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// imageSettings joins the image reference stored for the configuration (nil: the common
// settings) to empty session settings.
func imageSettings(t *testing.T, pool *pgxpool.Pool, revision uuid.UUID, configuration *uuid.UUID) recipe.Settings {
	t.Helper()
	var kind recipe.ReferenceKind
	var image *uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT kind, image_id FROM recipe_references
		WHERE revision_id = $1 AND configuration_id IS NOT DISTINCT FROM $2 AND location = 'imageId'`,
		revision, configuration).Scan(&kind, &image); err != nil {
		t.Fatal(err)
	}
	reference := recipe.DeletedReference()
	if image != nil {
		reference = recipe.NewReference(*image)
	}
	empty, err := recipe.Parse(recipe.KindSession, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := recipe.Join(empty, []recipe.PlacedReference{{Kind: kind, Path: "imageId", Reference: reference}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPurgeOfAnImageARecipeNamesLeavesADeletedReference(t *testing.T) {
	pool := dbtest.New(t)
	api := imagestoretest.New(t, pool)
	store, err := workerimage.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	ns := api.Namespace(t, "reg")
	common, own, group := api.Image(t, ns, "common", `{}`), api.Image(t, ns, "own", `{}`), api.Image(t, ns, "group", `{}`)
	revision, configuration := verifiedRecipe(t, pool)
	if _, err := pool.Exec(t.Context(), `INSERT INTO recipe_references (revision_id, configuration_id, location, kind, image_id)
		VALUES ($1, NULL, 'imageId', 'image', $3), ($1, $2, 'imageId', 'image', $4), ($1, $2, 'kernelGroups.main.imageId', 'image', $5)`,
		revision, configuration, common.UUID(), own.UUID(), group.UUID()); err != nil {
		t.Fatal(err)
	}
	before := recipeState(t, pool, revision)

	ids := []entity.ImageID{own, group}
	for _, id := range ids {
		if _, err := api.Store.SoftDelete(api.Admin, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := api.Store.Purge(api.Admin, own); err != nil {
		t.Fatal(err)
	}
	if res, err := api.Store.PartialBulkPurge(api.Admin, []entity.ImageID{group}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkPurge = %+v, %v", res, err)
	}
	if _, err := store.BeginPurge(ctx, ids); err != nil {
		t.Fatal(err)
	}
	res, err := store.Purge(ctx, ids)
	if err != nil || len(res.Purged) != len(ids) || !slices.Contains(res.Purged, own) {
		t.Fatalf("Purge = %+v, %v, want both images", res, err)
	}

	var rows string
	if err := pool.QueryRow(t.Context(), `SELECT string_agg(kind || ':' || location || '=' || COALESCE(image_id::text, 'deleted'), ','
		ORDER BY configuration_id NULLS FIRST, location) FROM recipe_references WHERE revision_id = $1`, revision).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"image:imageId=" + common.UUID().String(), "image:imageId=deleted", "image:kernelGroups.main.imageId=deleted",
	}, ",")
	if rows != want {
		t.Errorf("references = %s, want %s", rows, want)
	}
	// The deleted image of the configuration does not give way to the image of the common settings.
	_, err = recipe.Merge(recipe.MergeInput{
		Common:        imageSettings(t, pool, revision, nil),
		Configuration: imageSettings(t, pool, revision, &configuration),
	})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "imageId") {
		t.Errorf("Merge = %v, want a bad request naming imageId", err)
	}
	if after := recipeState(t, pool, revision); after != before {
		t.Errorf("recipe = %s, want %s", after, before)
	}
}
