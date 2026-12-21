package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The filter of the readable search and the admin search convert the same fields, and the
// admin filter keeps its own relations.
func TestArtifactRegistryFilterConvertsTheTypeAndTheSettings(t *testing.T) {
	typ, name := "huggingface", "hf"
	base := gen.ArtifactRegistryFilter{Type: &gen.StringFilter{Equals: &typ}, Settings: map[string]any{"api_version": "v2"}}
	got, err := readableArtifactRegistryFilter(base)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type == nil || *got.Type.Equals != typ || len(got.Settings) != 1 || got.Settings[0].Key != "api_version" {
		t.Errorf("readable filter = %+v, want the type and the settings", got)
	}
	admin, err := adminArtifactRegistryFilter(gen.AdminArtifactRegistryFilter{
		Type: base.Type, Settings: base.Settings, Name: &gen.StringFilter{Equals: &name},
	})
	if err != nil {
		t.Fatal(err)
	}
	if admin.Type == nil || *admin.Type.Equals != typ || admin.Name == nil || *admin.Name.Equals != name || len(admin.Settings) != 1 {
		t.Errorf("admin filter = %+v, want the same fields as the readable one and the name", admin)
	}
}

func TestReadableArtifactRegistryFilterRejectsAnEmptySettingsObject(t *testing.T) {
	_, err := readableArtifactRegistryFilter(gen.ArtifactRegistryFilter{Settings: map[string]any{}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("kind = %v (%v), want InvalidInput", k, err)
	}
}
