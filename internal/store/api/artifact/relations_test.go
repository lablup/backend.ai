package artifactstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func (e env) search(t *testing.T, f artifact.Filter) map[entity.ArtifactID]bool {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, artifact.SearchInput{Filter: f, Page: query.Page{Limit: new(100)}})
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[entity.ArtifactID]bool, len(res.Items))
	for _, it := range res.Items {
		out[it.ID] = true
	}
	return out
}

func wantArtifacts(t *testing.T, what string, got map[entity.ArtifactID]bool, want ...entity.ArtifactID) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d artifacts, want %d", what, len(got), len(want))
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s: artifact %s is missing", what, id)
		}
	}
}

func TestSearchFiltersOnTheRevisionsOfAnArtifact(t *testing.T) {
	e := newEnv(t)
	available, scanned, none := e.seed(t, "rev-available"), e.seed(t, "rev-scanned"), e.seed(t, "rev-none")
	e.addRevision(t, available, "available")
	e.addRevision(t, scanned, "scanned")
	isAvailable := &artifact.RevisionFilter{State: &query.EnumFilter[string]{Equals: new("available")}}
	yes, no := true, false
	wantArtifacts(t, "some", e.search(t, artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Some: isAvailable}}), available)
	wantArtifacts(t, "none", e.search(t, artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{None: isAvailable}}), scanned, none)
	wantArtifacts(t, "every", e.search(t, artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Every: isAvailable}}), available, none)
	wantArtifacts(t, "exists", e.search(t, artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Exists: &yes}}), available, scanned)
	wantArtifacts(t, "does not exist", e.search(t, artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Exists: &no}}), none)
}

func TestSearchFiltersOnTheRegistryOfAnArtifact(t *testing.T) {
	e := newEnv(t)
	a, b := e.seed(t, "reg-a"), e.seed(t, "reg-b")
	rel := func(r query.Relation[artifact.RegistryFilter]) artifact.Filter { return artifact.Filter{Registry: &r} }
	name := func(n string) *artifact.RegistryFilter {
		return &artifact.RegistryFilter{Name: &query.StringFilter{Equals: &n}}
	}
	yes, no := true, false
	wantArtifacts(t, "some", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Some: name("reg-a")})), a)
	wantArtifacts(t, "another", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Some: name("reg-b")})), b)
	wantArtifacts(t, "unknown", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Some: name("reg-c")})))
	wantArtifacts(t, "none", e.search(t, rel(query.Relation[artifact.RegistryFilter]{None: name("reg-a")})), b)
	wantArtifacts(t, "every", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Every: name("reg-a")})), a)
	wantArtifacts(t, "exists", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Exists: &yes})), a, b)
	wantArtifacts(t, "does not exist", e.search(t, rel(query.Relation[artifact.RegistryFilter]{Exists: &no})))
}

func TestSearchFiltersOnTheSettingsOfTheRegistryOfAnArtifact(t *testing.T) {
	e := newEnv(t)
	var ids [2]entity.ArtifactID
	for i, v := range []string{"v1", "v2"} {
		var registry, id uuid.UUID
		err := e.pool.QueryRow(t.Context(),
			`INSERT INTO artifact_registries (name, type, url, settings) VALUES ($1, 'reservoir', 'https://r', jsonb_build_object('api_version', $2::text)) RETURNING id`,
			"res-"+v, v).Scan(&registry)
		if err != nil {
			t.Fatal(err)
		}
		err = e.pool.QueryRow(t.Context(),
			`INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', $1, $2, false, 'ready') RETURNING id`,
			"m-"+v, registry).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = entity.NewID[entity.ArtifactKind](id)
	}
	settings := &query.Relation[artifact.RegistryFilter]{Some: &artifact.RegistryFilter{
		Settings: []entityext.KeyValue{{Key: "api_version", Value: entityext.StringValue("v2")}},
	}}
	wantArtifacts(t, "api_version", e.search(t, artifact.Filter{Registry: settings}), ids[1])
}
