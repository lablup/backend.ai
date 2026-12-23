# domain/entityext: Guardrails

BEP-1096. An entity row selects an entity extension by name (container registry `docker`, notification channel `webhook`). This package, `domain/secret`, `store/api/entityext`, `store/common/secretcol` and `search.SettingsContains` are the entity-agnostic part. An entity adopts them in its own PR.

## Kind, Name, Registry, Extension

- Each entity package declares its `Kind`, stored in `entity_extensions.kind`.
- A name is 1 to 64 lower case letters, digits, `-` and `_`, a letter first (`ParseName`).
- A `Registry[S]` is one per kind, built in `app` and passed down; no package variable.
- `S` is the spec type of the kind: data the entity package reads, not methods.
- `Register` rejects a duplicate name, an invalid name, a missing settings shape and bad query keys.
- An `Extension` has `Name`, a `Settings` shape, an optional `Secret` shape, `QueryKeys`, `Spec` and `Disableable`.
- `CanDisable` is the zero value of `Disableable`. Mark only an extension that cannot be disabled, such as the local password login of a superadmin.

## Enabled state and list

- The code registers; the database keeps only the state (`entity_extensions`).
- `Apply` replaces the states of the kind and `Set` changes one; no state means enabled.
- A state of an unregistered name and a disabled state of a `CannotDisable` extension are ignored. `Enabled` is false for an unregistered name.
- The entity package that reads `Enabled` skips the behavior of an existing row whose extension is disabled.
- `List(false)` leaves out the disabled extensions (a user). `List(true)` shows every one with `Enabled` (a superadmin: `store/api/entityext` `ListsAll`).
- Each `Description` has the JSON Schemas of `settings` and `secret`.

## Write and switch

- Call `Registry.Validate(op, name, settings, secret)` before the store writes (op is `errcode.Create` or `Update`).
  - An unknown name, a bad shape and a secret for an extension without one are `errcode.InvalidInput`.
  - `FieldErrors` in the chain holds the paths (`settings.proxy.port`); `problem.Of` puts them in `data.errors`.
- `Registry.CheckChange(from, to, secretGiven)` (from is nil for a create) rejects a create with a disabled extension and a change to one. An update that keeps the name of the row goes through.
- A change to an extension that takes a secret needs a new secret. On a change to one that takes none, the store clears the stored secret.
- `CheckSwitch(name, enabled)`: an unknown name is `errcode.NotFound`, disabling a `CannotDisable` extension is `errcode.InvalidInput`.

## `NewShape[T]`

`NewShape[T]` builds the shape of a struct.

- A field is required unless its `json` tag has `omitempty` or `omitzero` or it is a pointer.
- `description:"..."`, `default:"..."` and `enum:"a,b"` (string, number or boolean field) go into the JSON Schema.
- The enum is checked on a write. A default is information for the client and is not applied.
- A pointer, a slice and a map accept `null`. A pointer field with `enum` lists `null` in the schema enum too.
- These fail the constructor: an embedded field, a map with a key that is not a string, and a type with its own JSON form (`json.Marshaler`, `json.Unmarshaler`, `encoding.TextMarshaler`, `encoding.TextUnmarshaler`: `netip.Addr`, `uuid.UUID`).
  - Keep such a value in a string field and parse it in the `rules` function.
- Rules the tags cannot say go in the `rules` function with the field path. An unknown field is rejected.
- An error holds the field path and the rule that failed, never the input value (a `secret` value must not reach a response or a log).

## `Settings`

- `Settings` is the `settings jsonb` of a row: a JSON object of at most `MaxSettingsSize` (8192) bytes.
  - The size is `octet_length(settings::text)`: separators, string escapes and an expanded exponent included.
- An extension reads it with `DecodeSettings[T]` (an unknown field is an error) and a write makes it with `EncodeSettings`.
- It holds no state, no observed or frequently changing value and no secret.
- A stored row that does not decode is `errcode.Internal`.
- A column of this type is `schema.Col[entityext.Settings]` through a `column:` override of `sqlc.yaml`.
- A size or type error, and a string that jsonb cannot store (`\u0000`, an unpaired surrogate), is `InvalidInput` at the path `settings` or the path of the string.
  - `db.TranslateError` maps SQLSTATE 22P02 the same way.

## Query keys

- An extension declares at most `MaxQueryKeys` (8) top-level `settings` fields of type string, integer or boolean in `Extension.QueryKeys`.
- `Register` rejects a key that is not a field of that type.
- `search.SettingsContains` makes `name = ANY(...) AND settings @> '{...}'` for declared keys only.
  - An undeclared key, another value type and a key given twice are `errcode.InvalidInput`.
  - With no name condition the rows are limited to the extensions that declare every key (`Registry.Declaring`).
- A range, a partial match, a sort and a group use a common column. Never put a `secret` in a condition.

## Operations

- `EnableOperation` and `DisableOperation` are superadmin operations of the entity type `entity_extension`.
- `ListAllOperation` is a global operation of that type (a monitor passes it too).
- `entity_extension` is not a permission type and has no node.
- An entity API embeds the bundle `capability.ExtensionSwitcher`: list, enable, disable.

## `secret`

- `domain/secret` (BEP-1065) is wire compatible with `main`. An unmarked value is legacy plaintext.
- The store encrypts the whole extension secret struct as JSON through `store/common/secretcol` and decrypts only in the function of the operation that uses it.
- The associated data is `<table>.<column>`.
- `String`, `GoString` and `LogValue` of a value, of the options and of the providers hide the content.

## Plugin shapes, tests and columns

- Plugin shapes (a JSON Schema from a plugin) are not here. BEP-1088 adds the path with the first kind that has plugins.
- A test of a database column with `settings` checks the object CHECK, the size CHECK and the GIN index (`store/api/search/settings_test.go`).
- A shape change of a built-in needs a DB test that decodes every row into the extension struct after the migration.
- The column pattern is in `migrations/AGENTS.md`. The store of the enabled states is in `store/api/entityext/AGENTS.md`.
