package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// A session create keeps the command of the image of every kernel group when it chooses it, over
// both APIs.
func TestServerKeepsTheImageCommandOfASessionThatChoosesIt(t *testing.T) {
	t.Parallel()
	e := newRecipeStartEnv(t)
	w, post := e.w, e.post
	resources := []any{map[string]any{"slot_name": "cpu", "quantity": "1"}}
	create := func(name string, input map[string]any) reply {
		input["project_id"], input["name"] = w.Project, name
		return post("user", "/v2/sessions", input)
	}
	graphql := func(name string, input map[string]any) reply {
		input["projectId"], input["name"], input["imageId"] = w.Project, name, w.Image
		input["resources"] = []any{map[string]any{"slotName": "cpu", "quantity": "1"}}
		return post("user", "/admin/gql", map[string]any{
			"query":     `mutation ($input: CreateSessionInput!) { createSession(input: $input) { entityId } }`,
			"variables": map[string]any{"input": input},
		})
	}
	// groups are the roles of the session with the choice and the saved command.
	groups := func(id any) string {
		var out string
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT string_agg(role || ' ' || runs_image_command || ' ' || coalesce(image_command::text, 'NULL'), ', ' ORDER BY role)
			FROM kernel_groups WHERE session_id = $1`, id).Scan(&out))
		return out
	}
	sessions := func() (n int) {
		require.NoError(t, e.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions`).Scan(&n))
		return n
	}
	chosen := func() map[string]any {
		return map[string]any{"image_id": w.Image, "resources": resources, "runs_image_command": true}
	}

	r := create("unsaved", chosen())
	require.Equal(t, http.StatusConflict, r.status, "%v", r.body)
	require.Contains(t, e.text(r.body), "scan the image again")
	r = graphql("unsaved-gql", map[string]any{"runsImageCommand": true})
	require.Contains(t, e.text(r.body["errors"]), "scan the image again")
	require.Contains(t, e.text(r.body["errors"]), "conflict")

	w.Exec(t, `UPDATE images SET entrypoint = '{/entry}', cmd = '{serve}' WHERE id = @id`, pgx.NamedArgs{"id": w.Image})
	batch := chosen()
	batch["session_type"], batch["batch"] = "batch", map[string]any{"startup_command": "true"}
	r = create("batch", batch)
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
	r = graphql("batch-gql", map[string]any{"runsImageCommand": true, "sessionType": "BATCH", "batch": map[string]any{"startupCommand": "true"}})
	require.Contains(t, e.text(r.body["errors"]), "only an interactive session")
	require.Zero(t, sessions(), "a refused create keeps nothing")

	r = create("plain", map[string]any{"image_id": w.Image, "resources": resources})
	wantStatus(t, "plain", r, http.StatusCreated)
	require.Equal(t, "main false NULL", groups(r.body["id"]))

	cluster := chosen()
	cluster["cluster_size"] = 3
	r = create("cluster", cluster)
	wantStatus(t, "cluster", r, http.StatusCreated)
	id := r.body["id"]
	saved := "main true {/entry,serve}, sub true {/entry,serve}"
	require.Equal(t, saved, groups(id))
	r = post("user", "/v2/sessions/"+id.(string)+"/kernel-groups/search", map[string]any{})
	wantStatus(t, "kernel groups", r, http.StatusOK)
	require.Contains(t, e.text(r.body), `"runs_image_command":true`)
	require.NotContains(t, e.text(r.body), "/entry", "the answer holds no command")

	r = graphql("gql", map[string]any{"runsImageCommand": true})
	require.Nil(t, r.body["errors"], e.text(r.body))
	require.Equal(t, "main true {/entry,serve}", groups(r.body["data"].(map[string]any)["createSession"].(map[string]any)["entityId"]))

	// A recipe keeps the choice of the request.
	recipeID := e.made("plain", "session", map[string]any{"imageId": w.Image, "resources": []any{e.slot("cpu", "1")}}, []any{},
		e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
	r = create("recipe", map[string]any{"recipe": map[string]any{"recipe_id": recipeID}, "runs_image_command": true})
	wantStatus(t, "recipe", r, http.StatusCreated)
	require.Equal(t, "main true {/entry,serve}", groups(r.body["id"]))

	// Each role takes the command of its own image, and every one of them needs it saved.
	var other uuid.UUID
	w.Scan(t, &other, `INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT name || '-other', registry, project, image, 'other', namespace_id, architecture, config_digest, size_bytes, type, labels
		FROM images WHERE id = @id RETURNING id`, pgx.NamedArgs{"id": w.Image})
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ImageKind](other).Runtime(),
			[]entity.RuntimeID{entity.NewID[entity.ProjectKind](w.Project).Runtime()})
	}))
	roles := func() map[string]any {
		return map[string]any{"runs_image_command": true, "kernel_groups": []any{
			map[string]any{"role": "main", "image_id": w.Image, "resources": resources},
			map[string]any{"role": "sub", "image_id": other, "resources": resources},
		}}
	}
	before := sessions()
	r = create("one-unsaved", roles())
	require.Equal(t, http.StatusConflict, r.status, "%v", r.body)
	require.Contains(t, e.text(r.body), "kernel group sub")
	require.Equal(t, before, sessions())
	// An image with no command is accepted.
	w.Exec(t, `UPDATE images SET entrypoint = '{}', cmd = '{}' WHERE id = @id`, pgx.NamedArgs{"id": other})
	r = create("none", roles())
	wantStatus(t, "none", r, http.StatusCreated)
	require.Equal(t, "main true {/entry,serve}, sub true {}", groups(r.body["id"]))

	// A later scan changes nothing of a session.
	w.Exec(t, `UPDATE images SET entrypoint = '{/new}', cmd = '{}'`)
	require.Equal(t, saved, groups(id))
}
