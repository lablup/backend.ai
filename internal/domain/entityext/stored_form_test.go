package entityext_test

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// A type with a text form (MarshalText) has a JSON form the schema cannot describe, as one
// with MarshalJSON does.
func TestNewShapeRejectsATypeWithATextForm(t *testing.T) {
	t.Parallel()
	type addr struct {
		A netip.Addr `json:"a"`
	}
	type id struct {
		ID uuid.UUID `json:"id"`
	}
	type ptrAddr struct {
		A *netip.Addr `json:"a,omitempty"`
	}
	type inSlice struct {
		IDs []uuid.UUID `json:"ids"`
	}
	for name, build := range map[string]func() error{
		"netip.Addr":      func() error { _, err := entityext.NewShape[addr](nil); return err },
		"uuid.UUID":       func() error { _, err := entityext.NewShape[id](nil); return err },
		"pointer to text": func() error { _, err := entityext.NewShape[ptrAddr](nil); return err },
		"slice of text":   func() error { _, err := entityext.NewShape[inSlice](nil); return err },
	} {
		if err := build(); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

type optionalMode struct {
	Mode *string `json:"mode,omitempty" enum:"a,b"`
	Name string  `json:"name"`
}

// A pointer accepts null, so the enum of its schema lists null and the validation accepts it.
func TestPointerEnumAcceptsNullInTheSchemaAndInTheValidation(t *testing.T) {
	t.Parallel()
	sh, err := entityext.NewShape[optionalMode](nil)
	if err != nil {
		t.Fatal(err)
	}
	enum, _ := props(t, schemaOf(t, sh))["mode"]["enum"].([]any)
	if len(enum) != 3 || enum[0] != "a" || enum[1] != "b" || enum[2] != nil {
		t.Fatalf("enum = %v", enum)
	}
	for in, ok := range map[string]bool{
		`{"name":"n","mode":null}`: true,
		`{"name":"n","mode":"a"}`:  true,
		`{"name":"n","mode":"c"}`:  false,
	} {
		if err := sh.Validate(json.RawMessage(in)); (err == nil) != ok {
			t.Errorf("%s: %v", in, err)
		}
	}
}

func sampleRegistry(t *testing.T) *entityext.Registry[struct{}] {
	t.Helper()
	sh, err := entityext.NewShape[schemaSample](nil)
	if err != nil {
		t.Fatal(err)
	}
	r := entityext.NewRegistry[struct{}]("item")
	if err := r.Register(entityext.Extension[struct{}]{Name: "ext", Settings: sh}); err != nil {
		t.Fatal(err)
	}
	return r
}

// jsonb rejects an unpaired surrogate and \u0000; both are invalid input with the path of
// the field before the write reaches the database.
func TestUnstorableEscapesAreInvalidInputWithThePath(t *testing.T) {
	t.Parallel()
	r := sampleRegistry(t)
	pathsOf := func(err error) []string {
		var fe entityext.FieldErrors
		if !errors.As(err, &fe) {
			return nil
		}
		var paths []string
		for _, f := range fe {
			paths = append(paths, f.Path+":"+f.Rule)
		}
		slices.Sort(paths)
		return paths
	}
	for name, esc := range map[string]string{
		"high surrogate alone":        `\ud800`,
		"high surrogate then a char":  `\ud800x`,
		"low surrogate alone":         `\udc00`,
		"low then high":               `\udc00\ud800`,
		"NUL":                         `\u0000`,
		"high surrogate at the end":   `ab\uDBFF`,
		"high surrogate then non-low": `\ud800\u0041`,
	} {
		in := `{"name":"` + esc + `"}`
		_, err := r.Validate(errcode.Create, "ext", json.RawMessage(in), nil)
		if got := pathsOf(err); !slices.Equal(got, []string{"settings.name:invalid"}) {
			t.Errorf("%s: Validate = %v (%v)", name, err, got)
		}
		if _, err := entityext.NewSettings([]byte(in)); err == nil {
			t.Errorf("%s: NewSettings accepts it", name)
		}
	}
	// Each of these inputs holds the escapes themselves: a surrogate pair, an escaped quote and
	// backslash, characters of the basic plane, and a backslash before the text `ud800`.
	for name, esc := range map[string]string{
		"a pair":         `\ud83d\ude00`,
		"escaped quote":  `\"\\`,
		"BMP escape":     `\u00e9\u0026`,
		"plain emoji":    "\U0001F600",
		"backslash then": `\\ud800`,
	} {
		in := `{"name":"` + esc + `"}`
		if _, err := r.Validate(errcode.Create, "ext", json.RawMessage(in), nil); err != nil {
			t.Errorf("%s: Validate = %v", name, err)
		}
		if _, err := entityext.NewSettings([]byte(in)); err != nil {
			t.Errorf("%s: NewSettings = %v", name, err)
		}
	}
	// The path of a nested value.
	_, err := r.Validate(errcode.Create, "ext", json.RawMessage(`{"name":"n","mirror":{"host":"\ud800"},"tags":["a","\udc00"]}`), nil)
	if got := pathsOf(err); !slices.Equal(got, []string{"settings.mirror.host:invalid", "settings.tags[1]:invalid"}) {
		t.Fatalf("paths = %v (%v)", got, err)
	}
	if strings.Contains(err.Error(), "ud800") {
		t.Errorf("the error echoes the input: %v", err)
	}
}
