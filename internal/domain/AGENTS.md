# domain: Guardrails

## Where an entity ID type lives

| Type | Location |
|---|---|
| `ID`, `FieldID`, `RuntimeID`, `Type` and the other types every entity shares | `internal/domain/entity` |
| The kind and the ID of an entity added from now on | `internal/domain/entity/<entity>` (package name `<entity>`, the kind `Kind`, the ID `<Entity>ID = entity.ID[Kind]`) |
| The kinds and IDs already in `internal/domain/entity` | Stay. Do not move them |

- A file added to `internal/domain/entity` reruns the tests of every package that imports it. A subpackage reruns only the packages that import it.
- `internal/domain/entity` imports no `entity/<entity>` subpackage. Do not add a list of all entities (a registry, a table of kinds) there.
- An `entity/<entity>` subpackage imports `internal/domain/entity` and the standard library. It does not import another `entity/<entity>`.
- A name type with `KeyName` in a subpackage follows the `Parse<Name>` rule of the `nameconversion` analyzer (`internal/AGENTS.md`, Typed ids and names).
- `sqlc.yaml` types a column with the `import` of the subpackage, and `typedRoots` in `tools/dbschema/typed_test.go` takes the same `Import` (`store/common/sql/AGENTS.md`). `common/schema` imports it under the last element of the path.
