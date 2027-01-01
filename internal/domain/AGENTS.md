# domain: Guardrails

> Layer figures: [shared](../../docs/architecture/code/shared.svg).

## Layer rules

| Package | Does | Does not | Defines |
|---|---|---|---|
| `domain/...` (with `query`, `patch`, `errcode`) | the types every layer uses and the pure rules | open a transaction, run SQL, call outside | none |
| `domain/storageproxy` | the files of the Storage Proxy operations (BEP-1100) as pure functions | read or write a file, open a connection, read the clock or import a store or an api package | the types the Manager worker and the Storage Proxy share |
| `domain/kernelentrypoint/servicedef` | app command and variables from a service definition (`doc.go`) | read a file, run a process or a prepare action; import more than the standard library and `domain/kernelentrypoint` | `Runner` for a prepare action |

- A rule reads in the store, computes in a domain function and writes in the store.
- What a shared package of `domain` holds is in its package comment.
- `domain/worker` holds the values the reconcile layer and the worker stores exchange (`Lease`, `Notification`, `Failure`) and the values an entity declares (`Row`, `Transition`).
- `domain/worker` imports only `domain/entity` and the standard library, and `domain/lifecycle` declares the purge transitions with it.

## Where an entity ID type lives

| Type | Location |
|---|---|
| `ID`, `FieldID`, `RuntimeID`, `Type` and the other types every entity shares | `internal/domain/entity` |
| The kind and the ID of an entity added from now on | `internal/domain/entity/<entity>` (package name `<entity>`, the kind `Kind`, the ID `<Entity>ID = entity.ID[Kind]`) |
| The kinds and IDs already in `internal/domain/entity` | Stay. Do not move them |

- A file added to `internal/domain/entity` reruns the tests of every package that imports it. A subpackage reruns only the packages that import it.
- `internal/domain/entity` imports no `entity/<entity>` subpackage. Do not add a list of all entities (a registry, a table of kinds) there.
- An `entity/<entity>` subpackage imports `internal/domain/entity` and the standard library. It does not import another `entity/<entity>`; no lint rule checks it, so check it in the review.
- A `FieldID[...]` goes in the package of the entity that has the field (`domain/<entity>`, as `domain/session/kerneldevice.go`), also when the entity already exists. Do not add a file to `internal/domain/entity` for it.
- A `FieldID` that another entity or a shared `domain` package uses, or that `sqlc.yaml` uses as a column type, goes in `internal/domain/entity/<entity>`.
  - `domain/<entity>` packages cannot import each other (`siblingimport`).
  - `entity/<entity>` with `domain/<entity>` in one generated file fails on the same package name (`tools/dbschema`).
- A name type with `KeyName` in a subpackage follows the `Parse<Name>` rule of the `nameconversion` analyzer (`internal/AGENTS.md`, Typed ids and names).
- `sqlc.yaml` types a column with the `import` of the subpackage, and `typedRoots` in `tools/dbschema/typed_test.go` takes the same `Import` (`store/common/sql/AGENTS.md`). `common/schema` imports it under the last element of the path.
