package registrynamespace_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func pair(isDefault bool) registrynamespace.ProjectRelation {
	return registrynamespace.ProjectRelation{
		ProjectID:   entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())),
		NamespaceID: entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7())),
		IsDefault:   isDefault,
	}
}

func TestValidateProjectRelations(t *testing.T) {
	a, b := pair(false), pair(true)
	dup := a
	dup.IsDefault = true
	tooMany := make([]registrynamespace.ProjectRelation, registrynamespace.MaxBulkItems+1)
	for i := range tooMany {
		tooMany[i] = pair(false)
	}
	tests := []struct {
		name    string
		items   []registrynamespace.ProjectRelation
		invalid bool
	}{
		{"one pair", []registrynamespace.ProjectRelation{a}, false},
		{"two pairs", []registrynamespace.ProjectRelation{a, b}, false},
		{"empty", nil, true},
		{"pair named twice with another default", []registrynamespace.ProjectRelation{a, dup}, true},
		{"over the limit", tooMany, true},
	}
	for _, tt := range tests {
		err := registrynamespace.ValidateProjectRelations(errcode.Create, tt.items)
		if (err != nil) != tt.invalid {
			t.Errorf("%s: err = %v, want invalid %v", tt.name, err, tt.invalid)
			continue
		}
		if tt.invalid {
			if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
				t.Errorf("%s: kind = %v, want InvalidInput", tt.name, k)
			}
		}
	}
}

func TestLinkableChecks(t *testing.T) {
	tests := []struct {
		name     string
		state    lifecycle.State
		desired  lifecycle.DesiredState
		conflict bool
	}{
		{"ready", lifecycle.StateReady, lifecycle.NoRequest, false},
		{"purge requested", lifecycle.StateReady, lifecycle.DesiredPurged, true},
		{"purging", lifecycle.StatePurging, lifecycle.NoRequest, true},
	}
	for _, tt := range tests {
		for name, check := range map[string]func(errcode.Operation, lifecycle.State, lifecycle.DesiredState) error{
			"project":   registrynamespace.CheckProjectLinkable,
			"namespace": registrynamespace.CheckNamespaceLinkable,
		} {
			err := check(errcode.Create, tt.state, tt.desired)
			if (err != nil) != tt.conflict {
				t.Errorf("%s %s: err = %v, want conflict %v", name, tt.name, err, tt.conflict)
				continue
			}
			if tt.conflict {
				if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
					t.Errorf("%s %s: kind = %v, want Conflict", name, tt.name, k)
				}
			}
		}
	}
}

func TestRelationErrorKinds(t *testing.T) {
	p := pair(false)
	tests := []struct {
		name string
		err  error
		want errcode.Kind
	}{
		{"default taken", registrynamespace.DefaultTaken(errcode.Create), errcode.Conflict},
		{"related already", registrynamespace.RelatedAlready(errcode.Create), errcode.Conflict},
		{"not related", registrynamespace.NotRelated(errcode.Purge), errcode.NotFound},
		{"project not found", registrynamespace.ProjectNotFound(errcode.Create, p.ProjectID), errcode.NotFound},
		{"namespace not found", registrynamespace.NamespaceNotFound(errcode.Create, p.NamespaceID), errcode.NotFound},
	}
	for _, tt := range tests {
		if k, ok := errcode.KindOf(tt.err); !ok || k != tt.want {
			t.Errorf("%s: kind = %v, want %v", tt.name, k, tt.want)
		}
	}
}
