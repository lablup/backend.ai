package rolepreset_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

func TestCheckTemplate(t *testing.T) {
	cases := map[string]bool{
		"{{ scope.name }}-admin":        true,
		"{{scope.id}} {{ scope.type }}": true,
		"{{ user.name }}":               false,
		"{% if x %}a{% endif %}":        false,
		"{# note #}":                    false,
		"":                              false,
	}
	for tmpl, ok := range cases {
		if err := rolepreset.CheckTemplate(errcode.Create, tmpl); (err == nil) != ok {
			t.Errorf("CheckTemplate(%q) = %v, want ok=%v", tmpl, err, ok)
		}
	}
}

func TestRoleName(t *testing.T) {
	scope := entity.NewID[entity.ProjectKind](uuid.MustParse("0197b7a0-1111-7000-8000-000000000001")).Runtime()
	tmpl := "{{ scope.type }}:{{ scope.name }}"
	got := rolepreset.RoleName(rolepreset.RolePreset{Name: "viewer", RoleNameTemplate: &tmpl}, scope, "alpha")
	if got != "project:alpha" {
		t.Errorf("name of a template = %q", got)
	}
	if got := rolepreset.RoleName(rolepreset.RolePreset{Name: "viewer"}, scope, "alpha"); got != "viewer-0197b7a0" {
		t.Errorf("name without a template = %q", got)
	}
	long := strings.Repeat("x", 100)
	if got := rolepreset.RoleName(rolepreset.RolePreset{Name: long}, scope, "alpha"); len([]rune(got)) > 64 {
		t.Errorf("name is %d characters, want at most 64", len([]rune(got)))
	}
	blank := "  "
	if got := rolepreset.RoleName(rolepreset.RolePreset{Name: "viewer", RoleNameTemplate: &blank}, scope, "alpha"); !strings.HasSuffix(got, "-role") {
		t.Errorf("name of a blank template = %q", got)
	}
}

func TestCreateInputScopeType(t *testing.T) {
	for scope, ok := range map[entity.Type]bool{
		"domain": true, "project": true, "user": true, rolepreset.PublicScopeType: true,
		"global": false, "": false, "agent": false,
	} {
		err := rolepreset.CreateInput{Name: "p", ScopeType: scope}.Validate()
		if (err == nil) != ok {
			t.Errorf("scope type %q: err = %v, want ok = %v", scope, err, ok)
		}
	}
	err := rolepreset.CreateInput{Name: "p", ScopeType: rolepreset.PublicScopeType, AutoAssignToOwner: true}.Validate()
	if err == nil {
		t.Error("autoAssignToOwner on a public preset is accepted")
	}
}
