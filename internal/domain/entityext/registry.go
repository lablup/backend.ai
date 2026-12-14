package entityext

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Switchable is the part of a Registry the store of the enabled states uses, whatever the
// spec type of the kind is.
type Switchable interface {
	Kind() Kind
	// CheckSwitch returns NotFound for an unknown name and InvalidInput for disabling an
	// entity extension that cannot be disabled.
	CheckSwitch(name Name, enabled bool) error
	// Apply replaces the enabled states of the kind with states.
	Apply(states []State)
	// Set sets the enabled state of one entity extension.
	Set(name Name, enabled bool)
}

// Registry holds the entity extensions of one entity kind. Build it in `app`, register the
// built-in entity extensions through their constructors and pass it down. The enabled states
// an operator set are applied in memory (Apply, Set).
type Registry[S any] struct {
	kind     Kind
	mu       sync.RWMutex
	exts     map[Name]Extension[S]
	disabled map[Name]struct{}
}

// NewRegistry returns an empty registry of an entity kind.
func NewRegistry[S any](kind Kind) *Registry[S] {
	return &Registry[S]{kind: kind, exts: map[Name]Extension[S]{}, disabled: map[Name]struct{}{}}
}

// Kind returns the entity kind.
func (r *Registry[S]) Kind() Kind { return r.kind }

// Register adds an entity extension as a built-in one. It fails on a duplicate name, an
// invalid name, a missing settings shape, and query keys that are more than MaxQueryKeys, of
// another type than string, integer or boolean, or not a top-level field of that type in the
// settings shape.
func (r *Registry[S]) Register(e Extension[S]) error {
	if _, err := ParseName(string(e.Name)); err != nil {
		return err
	}
	if e.Settings == nil {
		return fmt.Errorf("%s/%s: no settings shape", r.kind, e.Name)
	}
	if err := checkQueryKeys(e.QueryKeys, e.Settings); err != nil {
		return fmt.Errorf("%s/%s: %w", r.kind, e.Name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.exts[e.Name]; dup {
		return fmt.Errorf("%s/%s: the name is already registered", r.kind, e.Name)
	}
	e.Source = SourceBuiltin
	e.QueryKeys = slices.Clone(e.QueryKeys)
	r.exts[e.Name] = e
	return nil
}

// Get returns the entity extension of a name, enabled or not.
func (r *Registry[S]) Get(name Name) (Extension[S], bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.exts[name]
	return e, ok
}

// Enabled reports whether the name is registered and not disabled. The behavior of an
// existing row whose entity extension is disabled is skipped.
func (r *Registry[S]) Enabled(name Name) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabledLocked(name)
}

func (r *Registry[S]) enabledLocked(name Name) bool {
	if _, ok := r.exts[name]; !ok {
		return false
	}
	_, off := r.disabled[name]
	return !off
}

// Names lists the registered names in order.
func (r *Registry[S]) Names() []Name {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.exts))
}

// Apply replaces the enabled states of the kind. No state of a name means enabled. A state
// of a name that is not registered is ignored, and so is a disabled state of an entity
// extension that cannot be disabled.
func (r *Registry[S]) Apply(states []State) {
	off := map[Name]struct{}{}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range states {
		if e, ok := r.exts[s.Name]; ok && !s.Enabled && e.Disableable == CanDisable {
			off[s.Name] = struct{}{}
		}
	}
	r.disabled = off
}

// Set sets the enabled state of one entity extension, with the same exceptions as Apply.
func (r *Registry[S]) Set(name Name, enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.exts[name]
	switch {
	case !ok:
	case enabled:
		delete(r.disabled, name)
	case e.Disableable == CanDisable:
		r.disabled[name] = struct{}{}
	}
}

// CheckSwitch decides whether the entity extension may be set to the state: an unknown name
// is NotFound, and disabling one that cannot be disabled is InvalidInput.
func (r *Registry[S]) CheckSwitch(name Name, enabled bool) error {
	e, ok := r.Get(name)
	if !ok {
		return errcode.NewSystem(ErrorDomain, errcode.Update, errcode.NotFound).
			WithMsg(fmt.Sprintf("unknown %s entity extension %q", r.kind, name))
	}
	if !enabled && e.Disableable == CannotDisable {
		return invalid(errcode.Update, fmt.Sprintf("the %s entity extension %q cannot be disabled", r.kind, name))
	}
	return nil
}

// List describes the entity extensions in name order. all false leaves out the disabled ones
// (the list of a user); all true lists every one with its enabled state (the list of a
// superadmin).
func (r *Registry[S]) List(all bool) []Description {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Description, 0, len(r.exts))
	for _, name := range slices.Sorted(maps.Keys(r.exts)) {
		enabled := r.enabledLocked(name)
		if !enabled && !all {
			continue
		}
		e := r.exts[name]
		desc := Description{
			Name:           e.Name,
			Source:         e.Source,
			Enabled:        enabled,
			Disableable:    e.Disableable == CanDisable,
			SettingsSchema: e.Settings.Schema(),
			SecretFields:   []string{},
			QueryKeys:      slices.Clone(e.QueryKeys),
		}
		if e.QueryKeys == nil {
			desc.QueryKeys = []QueryKey{}
		}
		if e.Secret != nil {
			desc.SecretSchema = e.Secret.Schema()
			for _, p := range e.Secret.Properties() {
				desc.SecretFields = append(desc.SecretFields, p.Name)
			}
		}
		out = append(out, desc)
	}
	return out
}

// Validate checks the `settings` and the `secret` of a write (op is Create or Update)
// against the entity extension of name and returns the settings. A nil secret is not checked;
// a secret for an entity extension without a secret shape is an error. The error carries the
// field paths (FieldErrors) and no value of the input. It does not look at the enabled state:
// CheckChange does.
func (r *Registry[S]) Validate(op errcode.Operation, name Name, settings, secret json.RawMessage) (Settings, error) {
	e, ok := r.Get(name)
	if !ok {
		return Settings{}, invalid(op, fmt.Sprintf("unknown %s entity extension %q", r.kind, name))
	}
	// The shape runs first, so an unstorable character reports the path of its field.
	if json.Valid(settings) {
		if err := e.Settings.Validate(settings); err != nil {
			return Settings{}, fieldError(op, "settings", err)
		}
	}
	s, err := newSettings(op, settings)
	if err != nil {
		return Settings{}, err
	}
	if secret == nil {
		return s, nil
	}
	if e.Secret == nil {
		return Settings{}, invalid(op, fmt.Sprintf("the %s entity extension %q takes no secret", r.kind, name))
	}
	if err := e.Secret.Validate(secret); err != nil {
		return Settings{}, fieldError(op, "secret", err)
	}
	return s, nil
}

// CheckChange checks the entity extension name of a write: from is the name the row has, nil
// for a create, and to is the name the write sets. An unknown name is InvalidInput, and so is
// a create with a disabled entity extension and a change to one; an update that keeps the name
// is allowed, since the row stays. The stored secret belongs to the entity extension it was
// written for, so a change to one that takes a secret needs a new secret (secretGiven); a
// change to one that takes none leaves the stored secret to be cleared by the store.
func (r *Registry[S]) CheckChange(from *Name, to Name, secretGiven bool) error {
	op := errcode.Update
	if from == nil {
		op = errcode.Create
	}
	e, ok := r.Get(to)
	if !ok {
		return invalid(op, fmt.Sprintf("unknown %s entity extension %q", r.kind, to))
	}
	if (from == nil || *from != to) && !r.Enabled(to) {
		return invalid(op, fmt.Sprintf("the %s entity extension %q is disabled", r.kind, to))
	}
	if from != nil && *from != to && e.Secret != nil && !secretGiven {
		return invalid(op, fmt.Sprintf("changing the %s entity extension to %q needs its secret", r.kind, to))
	}
	return nil
}

// fieldError wraps FieldErrors of one value (`settings` or `secret`) in an invalid input
// error whose paths start with the value name.
func fieldError(op errcode.Operation, value string, err error) error {
	errs, ok := err.(FieldErrors)
	if !ok {
		return invalid(op, "invalid "+value)
	}
	prefixed := make(FieldErrors, len(errs))
	for i, f := range errs {
		p := value
		switch {
		case f.Path == "":
		case strings.HasPrefix(f.Path, "["):
			p += f.Path
		default:
			p += "." + f.Path
		}
		prefixed[i] = FieldError{Path: p, Rule: f.Rule, Msg: f.Msg}
	}
	return invalid(op, "invalid "+value).Wrap(prefixed)
}

// CheckQuery accepts equality conditions on declared query keys only. With a name the keys
// are those of that entity extension; without one a key must be declared, with that type, by
// at least one entity extension. A key given twice, an undeclared key and a value of another
// type are invalid input.
func (r *Registry[S]) CheckQuery(name *Name, conds []KeyValue) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if name != nil {
		if _, ok := r.exts[*name]; !ok {
			return badQuery(fmt.Sprintf("unknown %s entity extension %q", r.kind, *name))
		}
	}
	if name == nil && len(conds) > 0 && len(r.declaringLocked(conds)) == 0 {
		return badQuery(fmt.Sprintf("no %s entity extension declares the settings keys together with these value types", r.kind))
	}
	seen := map[string]bool{}
	for _, c := range conds {
		if seen[c.Key] {
			return badQuery(fmt.Sprintf("the settings key %q is given twice", c.Key))
		}
		seen[c.Key] = true
		if !r.declares(name, c) {
			if name != nil {
				return badQuery(fmt.Sprintf("%q is not a query key of %s entity extension %q with a %s value", c.Key, r.kind, *name, c.Value.Type()))
			}
			return badQuery(fmt.Sprintf("%q is not a query key of any %s entity extension with a %s value", c.Key, r.kind, c.Value.Type()))
		}
	}
	return nil
}

// Declaring lists the entity extensions that declare every condition as a query key with the
// type of its value, in name order. Without a name condition a search is limited to them.
func (r *Registry[S]) Declaring(conds []KeyValue) []Name {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.declaringLocked(conds)
}

func (r *Registry[S]) declaringLocked(conds []KeyValue) []Name {
	var out []Name
	for n, e := range r.exts {
		if slices.ContainsFunc(conds, func(c KeyValue) bool { return !hasKey(e, c) }) {
			continue
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func hasKey[S any](e Extension[S], c KeyValue) bool {
	return slices.ContainsFunc(e.QueryKeys, func(k QueryKey) bool {
		return k.Name == c.Key && k.Type == c.Value.Type()
	})
}

func (r *Registry[S]) declares(name *Name, c KeyValue) bool {
	if name != nil {
		return hasKey(r.exts[*name], c)
	}
	for _, e := range r.exts {
		if hasKey(e, c) {
			return true
		}
	}
	return false
}
