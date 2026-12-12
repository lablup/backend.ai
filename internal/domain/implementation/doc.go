// Package implementation is the foundation of BEP-1096: the pluggable implementation an
// entity row selects by name, whether it is built in or a plugin.
//
//   - Settings is the typed jsonb of an implementation (`settings jsonb NOT NULL DEFAULT '{}'`):
//     an object of at most MaxSettingsSize bytes that each implementation decodes into its own
//     struct (DecodeSettings). It holds no state, no observed value and no secret.
//   - Shape is the interface of the shape of the `settings` or `secret` value of one implementation: a Go struct
//     (implshape.NewStruct) for a built-in, a JSON Schema (implshape.NewSchema) for a plugin. A value
//     that does not match is an error with the field path (FieldErrors), and an unknown field
//     is rejected.
//   - Registry[B] holds the implementations of one entity kind. A built-in registers through its
//     constructor and a plugin enters the same registry; a row references one by Name. B is the
//     behavior type the entity kind defines. Register rejects a duplicate name, a bad shape
//     and bad query keys.
//   - QueryKey declares a `settings` key that accepts an equality condition (string, integer or
//     boolean, at most MaxQueryKeys). Registry.CheckQuery accepts a condition on declared keys
//     only; search.SettingsContains turns it into `settings @> '{...}'`, which one
//     `jsonb_path_ops` GIN index serves.
//   - Registry.Describe lists the implementations with their JSON Schemas for the
//     implementation list API (internal/api/implementationapi).
//
// A secret is not part of `settings`: an implementation that takes secrets has a Shape for it,
// and the store encrypts the whole value through internal/domain/secret.
//
// The database does not check the implementation name or the shape of `settings`. The CHECK
// of the column is in migrations/AGENTS.md.
package implementation
