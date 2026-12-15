package registrynamespace_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func mustUUID(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestCreateInputValidate(t *testing.T) {
	cases := []struct {
		name      string
		namespace string
		ok        bool
	}{
		{"empty namespace", "", true},
		{"at the limit", strings.Repeat("a", 255), true},
		{"over the limit", strings.Repeat("a", 256), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := registrynamespace.CreateInput{Namespace: c.namespace}.Validate()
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
	if !(registrynamespace.UpdateInput{}).IsEmpty() {
		t.Fatal("the zero input changes nothing")
	}
	in := registrynamespace.UpdateInput{Namespace: patch.Set("library")}
	if in.IsEmpty() || in.Validate() != nil {
		t.Fatalf("a set namespace is a change and valid: %v", in.Validate())
	}
	if err := (registrynamespace.UpdateInput{Namespace: patch.Null[string]()}).Validate(); err == nil {
		t.Fatal("a null namespace is invalid")
	}
}

func TestCheckUpdatable(t *testing.T) {
	if err := registrynamespace.CheckUpdatable(lifecycle.StateReady, lifecycle.NoRequest); err != nil {
		t.Fatalf("a ready namespace is updatable: %v", err)
	}
	wantKind(t, registrynamespace.CheckUpdatable(lifecycle.StateReady, lifecycle.DesiredPurged), errcode.Conflict)
	wantKind(t, registrynamespace.CheckUpdatable(lifecycle.StatePurging, lifecycle.DesiredPurged), errcode.Conflict)
}

func TestCheckRegistryAccepts(t *testing.T) {
	if err := registrynamespace.CheckRegistryAccepts(lifecycle.StateReady, lifecycle.NoRequest); err != nil {
		t.Fatalf("a ready server accepts a namespace: %v", err)
	}
	wantKind(t, registrynamespace.CheckRegistryAccepts(lifecycle.StateReady, lifecycle.DesiredPurged), errcode.Conflict)
	wantKind(t, registrynamespace.CheckRegistryAccepts(lifecycle.StatePurging, lifecycle.DesiredPurged), errcode.Conflict)
	wantKind(t, registrynamespace.RegistryNotFound(), errcode.NotFound)
}

func TestValidateBulkIDs(t *testing.T) {
	a, b := entity.NewID[entity.ContainerRegistryNamespaceKind](mustUUID(1)), entity.NewID[entity.ContainerRegistryNamespaceKind](mustUUID(2))
	if err := registrynamespace.ValidateBulkIDs(errcode.Update, nil); err == nil {
		t.Fatal("no id is invalid")
	}
	if err := registrynamespace.ValidateBulkIDs(errcode.Update, []entity.ContainerRegistryNamespaceID{a, a}); err == nil {
		t.Fatal("a repeated id is invalid")
	}
	if err := registrynamespace.ValidateBulkIDs(errcode.Update, []entity.ContainerRegistryNamespaceID{a, b}); err != nil {
		t.Fatalf("two ids are valid: %v", err)
	}
}

func TestFilterHasState(t *testing.T) {
	var f registrynamespace.Filter
	if f.HasState() {
		t.Fatal("the zero filter names no state")
	}
	f.Or = []registrynamespace.Filter{{State: nil}, {}}
	if f.HasState() {
		t.Fatal("a nested filter with no state names no state")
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
