# domain/implementation: Guardrails

BEP-1096. An entity row selects an implementation by name (container registry `docker`, notification channel `webhook`), built in or a plugin. This package, `domain/secret`, `api/implshape`, `api/implementationapi` and `search.SettingsContains` are the foundation. An entity adopts them in its own PR.

| Part | Rule |
|---|---|
| `Settings` | The `settings jsonb` of a row: a JSON object of at most `MaxSettingsSize` (8192, the jsonb text form) bytes. An implementation reads it with `DecodeSettings[T]` (an unknown field is an error) and a write makes it with `EncodeSettings`. It holds no state, no observed or frequently changing value and no secret. A column of this type is `schema.Col[implementation.Settings]` through a `column:` override of `sqlc.yaml` |
| `Registry[B]` | One per entity kind, built in `app` or an assembly package and passed down; no package variable. `B` is the behavior type of the kind. A built-in registers through its constructor with `BuiltIn: true`, a plugin through the same `Register` when it is loaded. A name is unique in the registry (a built-in and a plugin share it) |
| `Shape` | `settings` and `secret` shapes. A built-in uses `implshape.NewStruct[T]` (a field is required unless its `json` tag has `omitempty` or `omitzero` or it is a pointer; `desc:"..."` is the description), a plugin `implshape.NewSchema`. Rules the schema cannot say go in the `rules` function with the field path. An unknown field is rejected |
| Write | `Registry.Validate(name, settings, secret)` before the store writes: unknown name, bad shape and a secret for an implementation without one are `errcode.InvalidInput`, and `FieldErrors` in the chain holds the paths |
| Query keys | At most `MaxQueryKeys` (8) top-level `settings` fields of type string, integer or boolean, declared in `Definition.QueryKeys`; `Register` rejects a key that is not a field of that type. `search.SettingsContains(col, registry, name, conds...)` makes `settings @> '{...}'` for declared keys only; an undeclared key, another value type and a key given twice are `errcode.InvalidInput`. With no name condition the key must be declared by at least one implementation. A range, a partial match, a sort and a group use a common column. Never put a `secret` in a condition |
| List | `implementationapi.Service.List(kind)` returns `Description` (name, built in, settings schema, secret schema, secret fields, query keys). The transports and their schema sources come with the first entity |
| `secret` | `domain/secret` (BEP-1065, wire compatible with `main`): the store encrypts the whole implementation secret struct as JSON with `Pool.Encrypt(plaintext, context)` and decrypts only in the function of the operation that uses it. The context is `<table>.<column>`. An unmarked value is legacy plaintext |

- A test of a database column with `settings` checks the object CHECK, the size CHECK and the GIN index (`search/settings_test.go`).
- A shape change of a built-in needs a DB test that decodes every row into the implementation struct after the migration.
- The column pattern is in `migrations/AGENTS.md`.
