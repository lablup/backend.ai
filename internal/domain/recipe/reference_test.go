package recipe_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestSplitJoin(t *testing.T) {
	const id = `"0199a000-0000-7000-8000-000000000001"`
	const other = `"0199a000-0000-7000-8000-000000000002"`
	cases := []struct {
		kind  recipe.Kind
		raw   string
		paths []string
	}{
		{
			recipe.KindSession,
			`{"kernelGroups":[{"role":"main","imageId":` + id + `},{"role":"sub"}]}`,
			[]string{"kernelGroups.main.imageId"},
		},
		{recipe.KindDeployment, `{"initialRevision":{"imageId":` + id + `}}`, []string{"initialRevision.imageId"}},
		{
			recipe.KindModelDeployment,
			`{"initialRevision":{"runtimeVariantId":` + id + `,"presetValues":[{"value":"a"},` +
				`{"runtimeVariantPresetId":` + other + `,"value":"b"}]}}`,
			[]string{"initialRevision.runtimeVariantId", "initialRevision.presetValues.1.runtimeVariantPresetId"},
		},
	}
	for _, tc := range cases {
		s := parse(t, tc.kind, tc.raw)
		stored, refs := recipe.Split(s)
		var paths []string
		for _, r := range refs {
			paths = append(paths, r.Path)
		}
		if !slices.Equal(paths, tc.paths) {
			t.Errorf("%s: paths = %v, want %v", tc.kind, paths, tc.paths)
		}
		raw, err := recipe.Marshal(stored)
		if err != nil || regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`).Match(raw) {
			t.Errorf("%s: stored = %s, %v, want no id", tc.kind, raw, err)
		}
		joined, err := recipe.Join(parse(t, tc.kind, string(raw)), refs)
		if err != nil {
			t.Fatalf("%s: Join: %v", tc.kind, err)
		}
		if same, err := recipe.Equal(s, joined); err != nil || !same {
			t.Errorf("%s: joined settings differ: %v", tc.kind, err)
		}
		if same, err := recipe.Equal(s, stored); err != nil || same {
			t.Errorf("%s: Split changed the input: %v", tc.kind, err)
		}
	}
}

func TestDeletedReference(t *testing.T) {
	refs := []recipe.PlacedReference{{
		Kind: recipe.ReferenceImage, Path: "imageId", Reference: recipe.DeletedReference(),
	}}
	joined, err := recipe.Join(parse(t, recipe.KindSession, `{}`), refs)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := recipe.Equal(joined, parse(t, recipe.KindSession, `{}`)); err != nil || same {
		t.Errorf("a deleted reference reads as a field left out: %v", err)
	}
	if _, got := recipe.Split(joined); !slices.Equal(got, refs) {
		t.Errorf("Split = %v, want %v", got, refs)
	}
	refs[0].Path = "kernelGroups.main.imageId"
	if _, err := recipe.Join(joined, refs); err == nil {
		t.Error("Join of a path the settings do not have, want an error")
	}
}
