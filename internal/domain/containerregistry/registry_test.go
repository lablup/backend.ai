package containerregistry_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func validCreate() containerregistry.CreateInput {
	return containerregistry.CreateInput{RegistryName: "cr.backend.ai", URL: "https://cr.backend.ai", Type: "harbor2"}
}

func TestCreateInputValidate(t *testing.T) {
	cases := []struct {
		name   string
		change func(in *containerregistry.CreateInput)
		ok     bool
	}{
		{"valid", func(*containerregistry.CreateInput) {}, true},
		{"empty name", func(in *containerregistry.CreateInput) { in.RegistryName = "" }, false},
		{"name over the limit", func(in *containerregistry.CreateInput) { in.RegistryName = strings.Repeat("a", 256) }, false},
		{"name at the limit", func(in *containerregistry.CreateInput) { in.RegistryName = strings.Repeat("a", 255) }, true},
		{"empty url", func(in *containerregistry.CreateInput) { in.URL = "" }, false},
		{"url over the limit", func(in *containerregistry.CreateInput) { in.URL = strings.Repeat("a", 513) }, false},
		{"unknown type", func(in *containerregistry.CreateInput) { in.Type = "quay" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := validCreate()
			c.change(&in)
			err := in.Validate()
			if c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if err != nil {
				wantKind(t, err, errcode.InvalidInput)
			}
		})
	}
}

func TestUpdateInput(t *testing.T) {
	if !(containerregistry.UpdateInput{}).IsEmpty() {
		t.Fatal("the zero input changes nothing")
	}
	in := containerregistry.UpdateInput{URL: patch.Set("https://x")}
	if in.IsEmpty() || in.Validate() != nil {
		t.Fatalf("a set url is a change and valid: %v", in.Validate())
	}
	if err := (containerregistry.UpdateInput{URL: patch.Null[string]()}).Validate(); err == nil {
		t.Fatal("a null url is invalid")
	}
	if err := (containerregistry.UpdateInput{RegistryName: patch.Set("")}).Validate(); err == nil {
		t.Fatal("an empty name is invalid")
	}
}

func TestCheckUpdatable(t *testing.T) {
	if err := containerregistry.CheckUpdatable(lifecycle.StateReady, lifecycle.NoRequest); err != nil {
		t.Fatalf("a ready server is updatable: %v", err)
	}
	for _, c := range []struct {
		state   lifecycle.State
		desired lifecycle.DesiredState
	}{{lifecycle.StateReady, lifecycle.DesiredPurged}, {lifecycle.StatePurging, lifecycle.DesiredPurged}} {
		wantKind(t, containerregistry.CheckUpdatable(c.state, c.desired), errcode.Conflict)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a, b := entity.NewID[entity.ContainerRegistryKind](mustUUID(1)), entity.NewID[entity.ContainerRegistryKind](mustUUID(2))
	if err := containerregistry.ValidateBulkIDs(errcode.Update, nil); err == nil {
		t.Fatal("no id is invalid")
	}
	if err := containerregistry.ValidateBulkIDs(errcode.Update, []entity.ContainerRegistryID{a, a}); err == nil {
		t.Fatal("a repeated id is invalid")
	}
	if err := containerregistry.ValidateBulkIDs(errcode.Update, []entity.ContainerRegistryID{a, b}); err != nil {
		t.Fatalf("two ids are valid: %v", err)
	}
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want an errcode error", err)
	}
	if got, ok := errcode.KindOf(err); !ok || got != kind {
		t.Fatalf("kind = %v, want %v", got, kind)
	}
}
