# GraphQL resolvers

Rules for the GraphQL code that `api/graphql/*.graphqls` generates. Shared API rules are in `api/AGENTS.md`.

## Code generation

- gqlgen moves code that is not a resolver out of a `*.resolvers.go` file. Put helpers in another file of the package.
- gqlgen rejects a root type with no field. `common.graphqls` has `Query` only. The first entity file with a mutation or subscription defines `type Mutation` or `type Subscription` (`domain.graphqls` for now), later files `extend` it.
- The `JSON` scalar is any JSON value and maps to `graphql.Any`, not `graphql.Map`, which takes an object only.
- A scalar of `common.graphqls` maps to a type with gqlgen marshal functions (`UUID` to `graphql.UUID`, `DateTime` to `graphql.Time`); `uuid.UUID` has none.
- A field with arguments on an Object type has no REST property, so the pair check leaves it out.
- Register every object field that has arguments, or answers an entity, `Node`, Page or Connection, in `gqlgen.yml` with `resolver: true`, else gqlgen leaves it nil and the parent answers a non-null error. `apischema check` finds them.

## Unimplemented fields

- A declared field no Story has implemented has a body from `internal/api/graphql/resolver.gotpl` that returns `notImplemented` (501). The input is validated before it. The Story replaces the body.
- The error code is `graphql_<operation>_not-implemented`, chosen by `operationOf` (`resolver/notimplemented.go`).
- The observed-state category of the transition history is not implemented in either API: both answer `transition-history_search_not-implemented`.
- A gqlgen run keeps an existing resolver body, so a stub with a changed return type breaks the build.
- To fix that, delete the `*.resolvers.go` file whose resolvers are all stubs (not `common`, `domain`, `history`) and run `go generate ./internal/api/graphql/...`.

## DataLoaders

DataLoaders are made per request by `resolver.NewHandler` (`resolver/node.go`).

- Every Node type (entity, relation or field) has one by-id loader in `requestLoaders.nodes`, keyed by the GraphQL type name in `Resolver.newLoaders`. Its batch function calls the bulk get of its ops.
- A to-one reference field reuses the by-id loader of its target. A reference read on another criterion than the READ of the target has its own loader (`requestLoaders.volumesUsable` for `VFolder.storageVolume`).
- A to-many field under a parent has a loader keyed by the parent id and the arguments (`Domain.containerRegistries`).
- A new to-many field adds a type that instantiates `listLoader` and a `listRead`. The loader calls the `listRead` once per argument group, which reads one page per parent with one `ReadNested` or `ReadScopeEach` list of the ops.
- A top-level search has no loader.
