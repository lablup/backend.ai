package artifactregistrystore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func (e env) search(t *testing.T, f artifactregistry.Filter) map[entity.ArtifactRegistryID]bool {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, artifactregistry.SearchInput{Filter: f, Page: query.Page{Limit: new(100)}})
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[entity.ArtifactRegistryID]bool, len(res.Items))
	for _, it := range res.Items {
		out[it.ID] = true
	}
	return out
}

func wantRegistries(t *testing.T, what string, got map[entity.ArtifactRegistryID]bool, want ...entity.ArtifactRegistryID) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d registries, want %d", what, len(got), len(want))
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: registry %s is missing", what, id)
		}
	}
}

// newRegistry inserts a registry of a type with settings.
func (e env) newRegistry(t *testing.T, name, typ, settings string) entity.ArtifactRegistryID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO artifact_registries (name, type, url, settings) VALUES ($1, $2, 'https://r', $3::jsonb) RETURNING id`,
		name, typ, settings).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ArtifactRegistryKind](id)
}

func (e env) newArtifact(t *testing.T, registry entity.ArtifactRegistryID, name string, state lifecycle.State) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO artifacts (type, name, registry_id, readonly, state, deleted_at) VALUES ('model', $1, $2, false, $3::varchar, CASE WHEN $3::varchar = 'deleted' THEN now() END)`,
		name, registry.UUID(), string(state)); err != nil {
		t.Fatal(err)
	}
}

func TestSearchFiltersOnTheSettingsOfAType(t *testing.T) {
	e := newEnv(t)
	v1 := e.newRegistry(t, "res-v1", artifactregistry.Reservoir, `{"api_version":"v1"}`)
	v2 := e.newRegistry(t, "res-v2", artifactregistry.Reservoir, `{"api_version":"v2"}`)
	e.newRegistry(t, "hf", artifactregistry.Huggingface, `{}`)
	value := func(k, v string) []entityext.KeyValue {
		return []entityext.KeyValue{{Key: k, Value: entityext.StringValue(v)}}
	}
	wantRegistries(t, "v1", e.search(t, artifactregistry.Filter{Settings: value("api_version", "v1")}), v1)
	wantRegistries(t, "v2", e.search(t, artifactregistry.Filter{Settings: value("api_version", "v2")}), v2)
	wantRegistries(t, "v3", e.search(t, artifactregistry.Filter{Settings: value("api_version", "v3")}))
	_, err := e.store.GlobalSearch(e.admin, artifactregistry.SearchInput{Filter: artifactregistry.Filter{Settings: value("token", "x")}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("an undeclared key: kind = %v (%v), want InvalidInput", k, err)
	}
}

func TestSearchFiltersOnTheArtifactsOfARegistry(t *testing.T) {
	e := newEnv(t)
	llama, empty, deleted := e.newRegistry(t, "with-llama", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "empty", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "only-deleted", artifactregistry.Huggingface, `{}`)
	e.newArtifact(t, llama, "llama", lifecycle.StateReady)
	e.newArtifact(t, deleted, "old", lifecycle.StateDeleted)
	name := func(n string) *artifactregistry.ArtifactFilter {
		return &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &n}}
	}
	yes, no := true, false
	wantRegistries(t, "some", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Some: name("llama")}}), llama)
	wantRegistries(t, "none", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{None: name("llama")}}), empty, deleted)
	wantRegistries(t, "exists", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Exists: &yes}}), llama)
	wantRegistries(t, "does not exist", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Exists: &no}}), empty, deleted)
	wantRegistries(t, "a deleted artifact by state", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Some: &artifactregistry.ArtifactFilter{
		State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)},
	}}}), deleted)
}

func TestEveryArtifactOfARegistryCountsTheReadyOnes(t *testing.T) {
	e := newEnv(t)
	ok, bad, deletedOnly, empty := e.newRegistry(t, "all-llama", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "has-other", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "only-deleted", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "empty", artifactregistry.Huggingface, `{}`)
	e.newArtifact(t, ok, "llama", lifecycle.StateReady)
	e.newArtifact(t, bad, "llama", lifecycle.StateReady)
	e.newArtifact(t, bad, "gemma", lifecycle.StateReady)
	e.newArtifact(t, deletedOnly, "gemma", lifecycle.StateDeleted)
	llama := "llama"
	every := &query.Relation[artifactregistry.ArtifactFilter]{Every: &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &llama}}}
	wantRegistries(t, "every", e.search(t, artifactregistry.Filter{Artifacts: every}), ok, deletedOnly, empty)
}

func TestArtifactModesOfARegistryDecideTheirOwnDefaultState(t *testing.T) {
	e := newEnv(t)
	both := e.newRegistry(t, "both", artifactregistry.Huggingface, `{}`)
	onlyDeleted := e.newRegistry(t, "only-deleted", artifactregistry.Huggingface, `{}`)
	other := e.newRegistry(t, "other", artifactregistry.Huggingface, `{}`)
	e.newArtifact(t, both, "a", lifecycle.StateDeleted)
	e.newArtifact(t, both, "b", lifecycle.StateReady)
	e.newArtifact(t, onlyDeleted, "a", lifecycle.StateDeleted)
	e.newArtifact(t, other, "x", lifecycle.StateReady)
	x := "x"
	mixed := &query.Relation[artifactregistry.ArtifactFilter]{
		Some: &artifactregistry.ArtifactFilter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}},
		None: &artifactregistry.ArtifactFilter{Name: &query.StringFilter{Equals: &x}},
	}
	wantRegistries(t, "some deleted, none named x", e.search(t, artifactregistry.Filter{Artifacts: mixed}), both, onlyDeleted)
	yes := true
	wantRegistries(t, "exists counts the ready", e.search(t, artifactregistry.Filter{Artifacts: &query.Relation[artifactregistry.ArtifactFilter]{Exists: &yes}}), both, other)
}

func TestSearchNegationsKeepTheRegistriesWithoutACredential(t *testing.T) {
	e := newEnv(t)
	set, none := e.newRegistry(t, "with-credential", artifactregistry.Huggingface, `{}`),
		e.newRegistry(t, "no-credential", artifactregistry.Huggingface, `{}`)
	var credential uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO credentials (name, type, secret) VALUES ('registry-token', 'token', 'x') RETURNING id`).Scan(&credential); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE artifact_registries SET credential_id = $2 WHERE id = $1`, set.UUID(), credential); err != nil {
		t.Fatal(err)
	}
	wantRegistries(t, "equals", e.search(t, artifactregistry.Filter{CredentialID: &query.UUIDFilter{Equals: &credential}}), set)
	wantRegistries(t, "not equals", e.search(t, artifactregistry.Filter{CredentialID: &query.UUIDFilter{NotEquals: &credential}}), none)
	wantRegistries(t, "not in", e.search(t, artifactregistry.Filter{CredentialID: &query.UUIDFilter{NotIn: []uuid.UUID{credential}}}), none)
}
