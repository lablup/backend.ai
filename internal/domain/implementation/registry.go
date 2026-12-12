package implementation

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const maxNameLength = 64

// Name is the name of an implementation, the value of the implementation name column of a
// row. A built-in and a plugin share one name space.
type Name string

// Kind is an entity kind that has implementations (`container_registry`).
type Kind string

// ParseName checks a name: 1 to 64 characters, a lower case letter first, then lower case
// letters, digits, `-` and `_`.
func ParseName(s string) (Name, error) {
	if !validWord(s) {
		return "", invalid(errcode.Create, fmt.Sprintf("%q is not an implementation name: use 1 to %d lower case letters, digits, '-' and '_', a letter first", s, maxNameLength))
	}
	return Name(s), nil
}

// ParseKind checks an entity kind with the rule of a name.
func ParseKind(s string) (Kind, error) {
	if !validWord(s) {
		return "", invalid(errcode.Read, fmt.Sprintf("%q is not an entity kind", s))
	}
	return Kind(s), nil
}

func validWord(s string) bool {
	if s == "" || len(s) > maxNameLength || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// Definition is one implementation of an entity kind. B is the behavior type of the kind.
type Definition[B any] struct {
	Name Name
	// BuiltIn marks an implementation of the server binary; a plugin sets it false.
	BuiltIn bool
	// Settings is the shape of `settings`. Required.
	Settings Shape
	// Secret is the shape of `secret`. Nil for an implementation that takes no secret.
	Secret Shape
	// QueryKeys are the `settings` keys that accept an equality condition.
	QueryKeys []QueryKey
	// Behavior is what the entity kind defines.
	Behavior B
}

// Description is what the implementation list API shows of an implementation.
type Description struct {
	Name           Name            `json:"name"`
	BuiltIn        bool            `json:"built_in"`
	SettingsSchema json.RawMessage `json:"settings_schema"`
	SecretSchema   json.RawMessage `json:"secret_schema,omitempty"`
	SecretFields   []string        `json:"secret_fields"`
	QueryKeys      []QueryKey      `json:"query_keys"`
}

// Registry holds the implementations of one entity kind. Build it in `app` or an assembly
// package, register the built-ins through their constructors and pass it down. A plugin
// implementation enters the same registry when it is loaded.
type Registry[B any] struct {
	kind Kind
	mu   sync.RWMutex
	defs map[Name]Definition[B]
}

// NewRegistry returns an empty registry of an entity kind.
func NewRegistry[B any](kind Kind) *Registry[B] {
	return &Registry[B]{kind: kind, defs: map[Name]Definition[B]{}}
}

// Kind returns the entity kind.
func (r *Registry[B]) Kind() Kind { return r.kind }

// Register adds an implementation. It fails on a duplicate name (a built-in and a plugin
// included), an invalid name, a missing settings shape, and query keys that are more than
// MaxQueryKeys, of another type than string, integer or boolean, or not a top-level field of
// that type in the settings shape.
func (r *Registry[B]) Register(d Definition[B]) error {
	if _, err := ParseName(string(d.Name)); err != nil {
		return err
	}
	if d.Settings == nil {
		return fmt.Errorf("%s/%s: no settings shape", r.kind, d.Name)
	}
	if err := checkQueryKeys(d.QueryKeys, d.Settings); err != nil {
		return fmt.Errorf("%s/%s: %w", r.kind, d.Name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.defs[d.Name]; dup {
		return fmt.Errorf("%s/%s: the name is already registered", r.kind, d.Name)
	}
	d.QueryKeys = slices.Clone(d.QueryKeys)
	r.defs[d.Name] = d
	return nil
}

// Get returns the implementation of a name.
func (r *Registry[B]) Get(name Name) (Definition[B], bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.defs[name]
	return d, ok
}

// Names lists the registered names in order.
func (r *Registry[B]) Names() []Name {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Name, 0, len(r.defs))
	for n := range r.defs {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Describe lists the implementations for the list API in name order.
func (r *Registry[B]) Describe() []Description {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Description, 0, len(r.defs))
	for _, d := range r.defs {
		desc := Description{
			Name:           d.Name,
			BuiltIn:        d.BuiltIn,
			SettingsSchema: d.Settings.Schema(),
			SecretFields:   []string{},
			QueryKeys:      slices.Clone(d.QueryKeys),
		}
		if d.QueryKeys == nil {
			desc.QueryKeys = []QueryKey{}
		}
		if d.Secret != nil {
			desc.SecretSchema = d.Secret.Schema()
			for _, p := range d.Secret.Properties() {
				desc.SecretFields = append(desc.SecretFields, p.Name)
			}
		}
		out = append(out, desc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Validate checks the `settings` and the `secret` of a write against the implementation of
// name and returns the settings. A nil secret is not checked; a secret for an implementation
// without a secret shape is an error. The error carries the field path (FieldErrors).
func (r *Registry[B]) Validate(name Name, settings, secret json.RawMessage) (Settings, error) {
	d, ok := r.Get(name)
	if !ok {
		return Settings{}, invalid(errcode.Create, fmt.Sprintf("unknown %s implementation %q", r.kind, name))
	}
	s, err := NewSettings(settings)
	if err != nil {
		return Settings{}, err
	}
	if err := d.Settings.Validate(s.JSON()); err != nil {
		return Settings{}, fieldError("settings", err)
	}
	if secret == nil {
		return s, nil
	}
	if d.Secret == nil {
		return Settings{}, invalid(errcode.Create, fmt.Sprintf("the %s implementation %q takes no secret", r.kind, name))
	}
	if err := d.Secret.Validate(secret); err != nil {
		return Settings{}, fieldError("secret", err)
	}
	return s, nil
}

// fieldError wraps FieldErrors of one value (`settings` or `secret`) in an invalid input
// error whose paths start with the value name.
func fieldError(value string, err error) error {
	errs, ok := err.(FieldErrors)
	if !ok {
		return invalid(errcode.Create, value+": "+err.Error())
	}
	prefixed := make(FieldErrors, len(errs))
	for i, f := range errs {
		p := value
		switch {
		case f.Path == "":
		case f.Path[0] == '[':
			p += f.Path
		default:
			p += "." + f.Path
		}
		prefixed[i] = FieldError{Path: p, Msg: f.Msg}
	}
	return invalid(errcode.Create, "invalid "+value).Wrap(prefixed)
}

// CheckQuery accepts equality conditions on declared query keys only. With a name the keys
// are those of that implementation; without one a key must be declared, with that type, by at
// least one implementation. A key given twice, an undeclared key and a value of another type
// are invalid input.
func (r *Registry[B]) CheckQuery(name *Name, conds []KeyValue) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if name != nil {
		if _, ok := r.defs[*name]; !ok {
			return badQuery(fmt.Sprintf("unknown %s implementation %q", r.kind, *name))
		}
	}
	seen := map[string]bool{}
	for _, c := range conds {
		if seen[c.Key] {
			return badQuery(fmt.Sprintf("the settings key %q is given twice", c.Key))
		}
		seen[c.Key] = true
		if !r.declares(name, c) {
			if name != nil {
				return badQuery(fmt.Sprintf("%q is not a query key of %s implementation %q with a %s value", c.Key, r.kind, *name, c.Value.Type()))
			}
			return badQuery(fmt.Sprintf("%q is not a query key of any %s implementation with a %s value", c.Key, r.kind, c.Value.Type()))
		}
	}
	return nil
}

func (r *Registry[B]) declares(name *Name, c KeyValue) bool {
	has := func(d Definition[B]) bool {
		return slices.ContainsFunc(d.QueryKeys, func(k QueryKey) bool {
			return k.Name == c.Key && k.Type == c.Value.Type()
		})
	}
	if name != nil {
		return has(r.defs[*name])
	}
	for _, d := range r.defs {
		if has(d) {
			return true
		}
	}
	return false
}
