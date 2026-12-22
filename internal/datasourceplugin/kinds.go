package datasourceplugin

import (
	"encoding/json"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Kinds checks a write of a data source against a Registry. It is the datasource.Kinds. Build
// it with NewKinds.
type Kinds struct {
	registry *Registry
}

// NewKinds returns the Kinds of the plugins of registry.
func NewKinds(registry *Registry) (*Kinds, error) {
	if registry == nil {
		return nil, errors.New("data source kinds: Registry is required")
	}
	return &Kinds{registry: registry}, nil
}

// Validate checks that the kind is registered and of the signal and that config and secret fit
// its shapes, then runs Registry.Validate. The errors name the fields `kind`, `config` and
// `secret` and hold no value of the input.
func (k *Kinds) Validate(op errcode.Operation, in datasource.PluginInput) (entityext.Settings, error) {
	var none entityext.Settings
	name := entityext.Name(in.Kind)
	ext, ok := k.registry.Get(name)
	switch {
	case !ok:
		return none, datasource.InvalidField(op, datasource.Field{Path: "kind", Rule: "unknown", Msg: "kind names no data source plugin"})
	case ext.Spec.Provider.Descriptor().Signal != in.Signal:
		return none, datasource.InvalidField(op, datasource.Field{Path: "kind", Rule: "invalid", Msg: "the plugin of the kind does not store the signal"})
	}
	if err := ext.Settings.Validate(in.Config); err != nil {
		return none, datasource.InvalidFields(op, prefixed("config", err))
	}
	secret := in.Secret
	switch {
	case ext.Secret == nil && secret != nil:
		return none, datasource.InvalidField(op, datasource.Field{Path: "secret", Rule: "unknown", Msg: "the kind takes no secret"})
	case ext.Secret != nil && secret == nil:
		// A field the kind requires cannot be left out.
		secret = json.RawMessage(`{}`)
	}
	if ext.Secret != nil {
		if err := ext.Secret.Validate(secret); err != nil {
			return none, datasource.InvalidFields(op, prefixed("secret", err))
		}
	}
	settings, err := k.registry.Validate(op, name, in.Config, secret)
	if err != nil {
		return none, datasource.InvalidField(op, datasource.Field{Path: "config", Rule: "invalid", Msg: "config is not valid or over the size limit"})
	}
	return settings, nil
}

// prefixed returns the fields of err, the error of a Shape, under value.
func prefixed(value string, err error) entityext.FieldErrors {
	fields, ok := err.(entityext.FieldErrors)
	if !ok {
		return entityext.FieldErrors{{Path: value, Rule: "invalid", Msg: "invalid " + value}}
	}
	out := make(entityext.FieldErrors, len(fields))
	for i, f := range fields {
		path := value
		if f.Path != "" {
			path += "." + f.Path
		}
		out[i] = entityext.FieldError{Path: path, Rule: f.Rule, Msg: value + ": " + f.Msg}
	}
	return out
}
