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

func TestRelationNegationsKeepTheRowsWithoutAValue(t *testing.T) {
	e := newEnv(t)
	set, none := e.seed(t, "null-set"), e.seed(t, "null-none")
	e.addRevision(t, set, "scanned")
	e.addRevision(t, none, "scanned")
	namespace, folder, credential := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ctx := t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The namespace, the folder and the credential are not created: the foreign keys are off.
	for _, st := range []struct {
		sql  string
		args []any
	}{
		{`SET LOCAL session_replication_role = replica`, nil},
		{`UPDATE artifact_revisions SET desired_state = 'scanned', remote_state = 'scanned', size_bytes = 10,
			storage_namespace_id = $2, target_vfolder_id = $3 WHERE artifact_id = $1`, []any{set.UUID(), namespace, folder}},
		{`UPDATE artifact_registries SET credential_id = $2 WHERE name = $1`, []any{"null-set", credential}},
	} {
		if _, err := tx.Exec(ctx, st.sql, st.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	ten := int64(10)
	state := "scanned"
	revision := func(f artifact.RevisionFilter) artifact.Filter {
		return artifact.Filter{Revisions: &query.Relation[artifact.RevisionFilter]{Some: &f}}
	}
	registry := func(f artifact.RegistryFilter) artifact.Filter {
		return artifact.Filter{Registry: &query.Relation[artifact.RegistryFilter]{Some: &f}}
	}
	for name, c := range map[string]struct{ positive, negative artifact.Filter }{
		"desired state": {
			revision(artifact.RevisionFilter{DesiredState: &query.EnumFilter[string]{Equals: &state}}),
			revision(artifact.RevisionFilter{DesiredState: &query.EnumFilter[string]{NotEquals: &state}}),
		},
		"remote state": {
			revision(artifact.RevisionFilter{RemoteState: &query.EnumFilter[string]{Equals: &state}}),
			revision(artifact.RevisionFilter{RemoteState: &query.EnumFilter[string]{NotEquals: &state}}),
		},
		"size": {
			revision(artifact.RevisionFilter{SizeBytes: &query.IntFilter{Equals: &ten}}),
			revision(artifact.RevisionFilter{SizeBytes: &query.IntFilter{NotEquals: &ten}}),
		},
		"storage namespace": {
			revision(artifact.RevisionFilter{StorageNamespaceID: &query.UUIDFilter{Equals: &namespace}}),
			revision(artifact.RevisionFilter{StorageNamespaceID: &query.UUIDFilter{NotEquals: &namespace}}),
		},
		"target vfolder": {
			revision(artifact.RevisionFilter{TargetVFolderID: &query.UUIDFilter{Equals: &folder}}),
			revision(artifact.RevisionFilter{TargetVFolderID: &query.UUIDFilter{NotEquals: &folder}}),
		},
		"registry credential": {
			registry(artifact.RegistryFilter{CredentialID: &query.UUIDFilter{Equals: &credential}}),
			registry(artifact.RegistryFilter{CredentialID: &query.UUIDFilter{NotEquals: &credential}}),
		},
	} {
		wantArtifacts(t, name+" positive", e.search(t, c.positive), set)
		wantArtifacts(t, name+" negative", e.search(t, c.negative), none)
	}
}
