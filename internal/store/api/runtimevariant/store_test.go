package runtimevariantstore_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	runtimevariantstore "github.com/lablup/backend.ai/internal/store/api/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func (e *env) variant(t *testing.T, name string) runtimevariant.Variant {
	t.Helper()
	v, err := e.variants.Create(e.admin, runtimevariant.VariantCreateInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (e *env) preset(t *testing.T, variant entity.RuntimeVariantID, name string, edit func(*runtimevariant.PresetCreateInput)) runtimevariant.Preset {
	t.Helper()
	in := runtimevariant.PresetCreateInput{
		RuntimeVariantID: variant, Name: name, Key: "--" + name,
		Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueStr,
	}
	if edit != nil {
		edit(&in)
	}
	p, err := e.presets.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVariantCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	desc := "an engine"
	created, err := e.variants.Create(e.admin, runtimevariant.VariantCreateInput{Name: "vllm", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "vllm" || created.Description == nil || created.ReadsVfolderConfigFiles ||
		string(created.DefaultModelDefinition) != "{}" {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.variants.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.variants.Update(e.admin, created.ID, runtimevariant.VariantUpdateInput{
		Name: patch.Set("vllm2"), Description: patch.Null[string](),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "vllm2" || updated.Description != nil || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.variants.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.variants.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

func TestVariantNameIsUnique(t *testing.T) {
	e := newEnv(t)
	first := e.variant(t, "vllm")
	if _, err := e.variants.Create(e.admin, runtimevariant.VariantCreateInput{Name: "vllm"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a repeated name = %v, want Conflict", err)
	}
	other := e.variant(t, "sglang")
	if _, err := e.variants.Update(e.admin, other.ID, runtimevariant.VariantUpdateInput{Name: patch.Set(first.Name)}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name on update = %v, want Conflict", err)
	}
}

func TestCreateNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	if _, err := e.variants.Create(e.user, runtimevariant.VariantCreateInput{Name: "vllm"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create of a runtime variant by a user = %v, want Forbidden", err)
	}
	v := e.variant(t, "vllm")
	in := runtimevariant.PresetCreateInput{RuntimeVariantID: v.ID, Name: "a", Key: "--a", Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueStr}
	if _, err := e.presets.Create(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create of a preset by a user = %v, want Forbidden", err)
	}
}

func TestPublicReadForAnOrdinaryUser(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	p := e.preset(t, v.ID, "dtype", nil)
	res, err := e.variants.PublicSearch(e.reader, runtimevariant.VariantSearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != v.ID {
		t.Fatalf("PublicSearch of the runtime variants by a reader = %+v, %v", res, err)
	}
	if _, err := e.variants.Get(e.reader, v.ID); err != nil {
		t.Fatalf("Get by a reader = %v", err)
	}
	pres, err := e.presets.PublicSearch(e.reader, runtimevariant.PresetSearchInput{})
	if err != nil || len(pres.Items) != 1 || pres.Items[0].ID != p.ID {
		t.Fatalf("PublicSearch of the presets by a reader = %+v, %v", pres, err)
	}
	if _, err := e.variants.PublicSearch(e.user, runtimevariant.VariantSearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("public search by a user without a role = %v, want Forbidden", err)
	}
	if _, err := e.variants.GlobalSearch(e.reader, runtimevariant.VariantSearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a reader = %v, want Forbidden", err)
	}
	if _, err := e.variants.Update(e.reader, v.ID, runtimevariant.VariantUpdateInput{Name: patch.Set("x")}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("update by a reader = %v, want Forbidden", err)
	}
}

func TestPresetRankStepsByOneHundred(t *testing.T) {
	e := newEnv(t)
	v, other := e.variant(t, "vllm"), e.variant(t, "sglang")
	first := e.preset(t, v.ID, "a", nil)
	second := e.preset(t, v.ID, "b", nil)
	otherFirst := e.preset(t, other.ID, "a", nil)
	if first.Rank != 100 || second.Rank != 200 || otherFirst.Rank != 100 {
		t.Fatalf("ranks = %d, %d, %d; want 100, 200, 100", first.Rank, second.Rank, otherFirst.Rank)
	}
}

func TestPresetCreateRefusals(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	e.preset(t, v.ID, "a", nil)
	in := runtimevariant.PresetCreateInput{RuntimeVariantID: v.ID, Name: "a", Key: "--b", Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueStr}
	if _, err := e.presets.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a name taken in the runtime variant = %v, want Conflict", err)
	}
	in.Name = "b"
	in.ValueType, in.Target = runtimevariant.ValueFlag, runtimevariant.TargetEnv
	if _, err := e.presets.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a flag on env = %v, want InvalidInput", err)
	}
	in.ValueType, in.Target = runtimevariant.ValueStr, runtimevariant.TargetArgs
	in.RuntimeVariantID = entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7()))
	if _, err := e.presets.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a runtime variant that does not exist = %v, want InvalidInput", err)
	}
}

func TestPresetUpdateChecksTheRowItEndsWith(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	p := e.preset(t, v.ID, "dtype", func(in *runtimevariant.PresetCreateInput) {
		in.ValueType, in.DefaultValue = runtimevariant.ValueInt, ptr("4")
	})
	if _, err := e.presets.Update(e.admin, p.ID, runtimevariant.PresetUpdateInput{ValueType: patch.Set(runtimevariant.ValueFlag)}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a flag with the default value 4 = %v, want InvalidInput", err)
	}
	if _, err := e.presets.Update(e.admin, p.ID, runtimevariant.PresetUpdateInput{DefaultValue: patch.Set("four")}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a default value that is not an int = %v, want InvalidInput", err)
	}
	got, err := e.presets.Update(e.admin, p.ID, runtimevariant.PresetUpdateInput{
		DefaultValue: patch.Null[string](), ValueType: patch.Set(runtimevariant.ValueFlag),
		Rank: patch.Set(7), UIOption: patch.Set(json.RawMessage(`{"ui_type":"checkbox"}`)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ValueType != runtimevariant.ValueFlag || got.DefaultValue != nil || got.Rank != 7 || got.UIOption == nil {
		t.Fatalf("updated = %+v", got)
	}
	cleared, err := e.presets.Update(e.admin, p.ID, runtimevariant.PresetUpdateInput{UIOption: patch.Null[json.RawMessage]()})
	if err != nil || cleared.UIOption != nil {
		t.Fatalf("a cleared ui option = %+v, %v", cleared, err)
	}
	if got.RuntimeVariantID != v.ID {
		t.Fatalf("the runtime variant changed to %v", got.RuntimeVariantID)
	}
}

func TestRuntimeVersionFilter(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	named := func(name string, added, deprecated *string) {
		e.preset(t, v.ID, name, func(in *runtimevariant.PresetCreateInput) { in.AddedVersion, in.DeprecatedVersion = added, deprecated })
	}
	named("always", nil, nil)
	named("from-0-9", ptr("0.9.0"), nil)
	named("until-1-0", nil, ptr("1.0.0"))
	named("window", ptr("0.8.0"), ptr("0.10.0"))
	named("short", ptr("0.9"), nil)
	names := func(version string) map[string]bool {
		res, err := e.presets.GlobalSearch(e.admin, runtimevariant.PresetSearchInput{Filter: runtimevariant.PresetFilter{RuntimeVersion: &version}})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, p := range res.Items {
			out[p.Name] = true
		}
		return out
	}
	cases := []struct {
		version string
		want    []string
	}{
		{"0.7.0", []string{"always", "until-1-0"}},
		{"0.8.5", []string{"always", "until-1-0", "window"}},
		{"0.9.0", []string{"always", "from-0-9", "until-1-0", "window", "short"}},
		{"0.10.0", []string{"always", "from-0-9", "until-1-0", "short"}},
		{"1.0.0", []string{"always", "from-0-9", "short"}},
		{"1", []string{"always", "from-0-9", "short"}},
	}
	for _, c := range cases {
		got := names(c.version)
		if len(got) != len(c.want) {
			t.Errorf("version %s = %v, want %v", c.version, got, c.want)
			continue
		}
		for _, n := range c.want {
			if !got[n] {
				t.Errorf("version %s = %v, want %v", c.version, got, c.want)
			}
		}
	}
	bad := "latest"
	if _, err := e.presets.GlobalSearch(e.admin, runtimevariant.PresetSearchInput{Filter: runtimevariant.PresetFilter{RuntimeVersion: &bad}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a version that is not a version = %v, want InvalidInput", err)
	}
}

func TestPresetFilterAndEnums(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	e.preset(t, v.ID, "env-one", func(in *runtimevariant.PresetCreateInput) {
		in.Target, in.Category = runtimevariant.TargetEnv, ptr("perf")
	})
	e.preset(t, v.ID, "args-one", nil)
	target := runtimevariant.TargetEnv
	res, err := e.presets.GlobalSearch(e.admin, runtimevariant.PresetSearchInput{Filter: runtimevariant.PresetFilter{
		Target: &query.EnumFilter[runtimevariant.PresetTarget]{Equals: &target},
	}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "env-one" {
		t.Fatalf("filter by target = %+v, %v", res, err)
	}
	res, err = e.presets.GlobalSearch(e.admin, runtimevariant.PresetSearchInput{Filter: runtimevariant.PresetFilter{
		Target: &query.EnumFilter[runtimevariant.PresetTarget]{NotEquals: &target},
	}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "args-one" {
		t.Fatalf("filter by not target = %+v, %v", res, err)
	}
	res, err = e.presets.GlobalSearch(e.admin, runtimevariant.PresetSearchInput{Filter: runtimevariant.PresetFilter{
		Category: &query.StringFilter{Equals: ptr("perf")},
	}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "env-one" {
		t.Fatalf("filter by category = %+v, %v", res, err)
	}
}

func TestVariantPresetRelationFilter(t *testing.T) {
	e := newEnv(t)
	with := e.variant(t, "vllm")
	e.variant(t, "sglang")
	e.preset(t, with.ID, "dtype", nil)
	names := func(f runtimevariant.PresetRelationFilter) ([]string, error) {
		res, err := e.variants.GlobalSearch(e.admin, runtimevariant.VariantSearchInput{Filter: runtimevariant.VariantFilter{Presets: &f}})
		if err != nil {
			return nil, err
		}
		var out []string
		for _, v := range res.Items {
			out = append(out, v.Name)
		}
		return out, nil
	}
	one := func(name string) *runtimevariant.PresetFilter {
		return &runtimevariant.PresetFilter{Name: stringEq(name)}
	}
	cases := []struct {
		name   string
		filter runtimevariant.PresetRelationFilter
		want   []string
	}{
		{"some", runtimevariant.PresetRelationFilter{Some: one("dtype")}, []string{"vllm"}},
		{"none", runtimevariant.PresetRelationFilter{None: one("dtype")}, []string{"sglang"}},
		{"every", runtimevariant.PresetRelationFilter{Every: one("dtype")}, []string{"vllm", "sglang"}},
		{"exists", runtimevariant.PresetRelationFilter{Exists: ptr(true)}, []string{"vllm"}},
		{"not exists", runtimevariant.PresetRelationFilter{Exists: ptr(false)}, []string{"sglang"}},
	}
	for _, c := range cases {
		got, err := names(c.filter)
		if err != nil || len(got) != len(c.want) {
			t.Errorf("%s = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	if _, err := names(runtimevariant.PresetRelationFilter{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a filter with no mode = %v, want InvalidInput", err)
	}
	if _, err := names(runtimevariant.PresetRelationFilter{Some: &runtimevariant.PresetFilter{}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("some with no condition = %v, want InvalidInput", err)
	}
}

func TestListByVariant(t *testing.T) {
	e := newEnv(t)
	v, empty := e.variant(t, "vllm"), e.variant(t, "sglang")
	for _, n := range []string{"b", "a", "c"} {
		e.preset(t, v.ID, n, nil)
	}
	lists, err := e.presets.ListByVariant(e.reader, runtimevariant.VariantListInput{Variants: []entity.RuntimeVariantID{v.ID, empty.ID}})
	if err != nil || len(lists.Successes) != 2 {
		t.Fatalf("ListByVariant = %+v, %v", lists, err)
	}
	for _, l := range lists.Successes {
		switch l.VariantID {
		case v.ID:
			if len(l.Page.Items) != 3 || l.Page.Items[0].Name != "b" || l.Page.Items[2].Name != "c" {
				t.Fatalf("the presets in rank order = %+v", l.Page.Items)
			}
		case empty.ID:
			if len(l.Page.Items) != 0 {
				t.Fatalf("the empty runtime variant has %d presets", len(l.Page.Items))
			}
		}
	}
}

func TestPurgeVariantDeletesItsPresets(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	p := e.preset(t, v.ID, "dtype", nil)
	if _, err := e.variants.Purge(e.admin, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.presets.Get(e.admin, p.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get of a preset of the purged runtime variant = %v, want NotFound", err)
	}
}

func TestBulk(t *testing.T) {
	e := newEnv(t)
	ids := make([]entity.RuntimeVariantID, 0, 2)
	for _, n := range []string{"a", "b"} {
		ids = append(ids, e.variant(t, n).ID)
	}
	res, err := e.variants.PartialBulkUpdate(e.admin, []runtimevariant.VariantUpdateItem{
		{ID: ids[0], Input: runtimevariant.VariantUpdateInput{Description: patch.Set("d")}},
		{ID: ids[1], Input: runtimevariant.VariantUpdateInput{Name: patch.Set("a")}},
	})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("PartialBulkUpdate = %+v, %v", res, err)
	}
	if _, err := e.variants.PartialBulkPurge(e.admin, []entity.RuntimeVariantID{ids[0], ids[0]}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %v, want InvalidInput", err)
	}
	purged, err := e.variants.PartialBulkPurge(e.admin, ids)
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, all := runtimevariantstore.VariantSpecOf(e.variants)
	searchtest.CheckOrderIndexes(t, e.pool, spec, all)
	pspec, porders := runtimevariantstore.PresetSpecOf(e.presets)
	searchtest.CheckOrderIndexes(t, e.pool, pspec, porders)
}

// dropForeignKeys drops the foreign keys of the table that do not point at the runtime variants,
// so a test can insert a row whose other references (an image, a deployment) do not exist.
func (e *env) dropForeignKeys(t *testing.T, table string) {
	t.Helper()
	_, err := e.pool.Exec(t.Context(), fmt.Sprintf(`
DO $$
DECLARE c record;
BEGIN
  FOR c IN SELECT conname FROM pg_constraint
    WHERE conrelid = '%[1]s'::regclass AND contype = 'f' AND confrelid <> 'runtime_variants'::regclass
  LOOP
    EXECUTE format('ALTER TABLE %[1]s DROP CONSTRAINT %%I', c.conname);
  END LOOP;
END $$`, table))
	if err != nil {
		t.Fatal(err)
	}
}

// revision inserts a deployment revision that runs on the runtime variant.
func (e *env) revision(t *testing.T, variant entity.RuntimeVariantID) {
	t.Helper()
	e.dropForeignKeys(t, "deployment_revisions")
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO deployment_revisions (deployment_id, revision_number, runtime_variant_id) VALUES ($1, 1, $2)`,
		uuid.Must(uuid.NewV7()), variant.UUID()); err != nil {
		t.Fatal(err)
	}
}

// deploymentPreset inserts a deployment revision preset of the runtime variant with its graph node.
func (e *env) deploymentPreset(t *testing.T, variant entity.RuntimeVariantID) entity.DeploymentPresetID {
	t.Helper()
	e.dropForeignKeys(t, "deployment_revision_presets")
	id := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO deployment_revision_presets (id, runtime_variant_id, name, rank, image_id) VALUES ($1, $2, 'p', 100, $3)`,
		id, variant.UUID(), uuid.Must(uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	preset := entity.NewID[entity.DeploymentPresetKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(t.Context(), tx, preset.Runtime(), []entity.RuntimeID{e.public}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return preset
}

func (e *env) nodes(t *testing.T, id entity.RuntimeID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, id.UUID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPurgeVariantUsedByARevisionIsAConflict(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	p := e.preset(t, v.ID, "dtype", nil)
	e.revision(t, v.ID)
	if _, err := e.variants.Purge(e.admin, v.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of a runtime variant a revision uses = %v, want Conflict", err)
	}
	if _, err := e.variants.Get(e.admin, v.ID); err != nil {
		t.Fatalf("the runtime variant after the refused purge = %v", err)
	}
	if _, err := e.presets.Get(e.admin, p.ID); err != nil {
		t.Fatalf("the preset after the refused purge = %v", err)
	}
}

func TestPurgeVariantDeletesItsDeploymentRevisionPresets(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	d := e.deploymentPreset(t, v.ID)
	if got := e.nodes(t, d.Runtime()); got == 0 {
		t.Fatal("the graph node of the deployment revision preset was not made")
	}
	if _, err := e.variants.Purge(e.admin, v.ID); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM deployment_revision_presets WHERE id = $1`, d.UUID()).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("%d deployment revision presets stay", rows)
	}
}

func TestPurgeVariantTearsDownTheGraphNodes(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	p := e.preset(t, v.ID, "dtype", nil)
	d := e.deploymentPreset(t, v.ID)
	if e.nodes(t, p.ID.Runtime()) == 0 || e.nodes(t, d.Runtime()) == 0 {
		t.Fatal("a graph node was not made")
	}
	if _, err := e.variants.Purge(e.admin, v.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.nodes(t, p.ID.Runtime()); n != 0 {
		t.Fatalf("the graph node of the preset stays: %d", n)
	}
	if n := e.nodes(t, d.Runtime()); n != 0 {
		t.Fatalf("the graph node of the deployment revision preset stays: %d", n)
	}
	if n := e.nodes(t, v.ID.Runtime()); n != 0 {
		t.Fatalf("the graph node of the runtime variant stays: %d", n)
	}
}

func TestPurgeVariantUsedByAModelRevisionIsAConflict(t *testing.T) {
	e := newEnv(t)
	v := e.variant(t, "vllm")
	e.dropForeignKeys(t, "model_revisions")
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO model_revisions (model_deployment_id, revision_number, model_vfolder_id, runtime_variant_id) VALUES ($1, 1, $2, $3)`,
		uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.variants.Purge(e.admin, v.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of a runtime variant a model revision uses = %v, want Conflict", err)
	}
}
