# API definitions

Read `api/graphql/AGENTS.md` before you write a GraphQL resolver or a DataLoader, or when `go generate` breaks on one.

## Layout

| Path | Content |
|---|---|
| `api/graphql/<entity>.graphqls`, `api/openapi/<tag>.yaml` | Schema sources. Every entity of the v2 API is declared here, implemented or not, with the standard operation names and shapes |
| `api/graphql/common.graphqls` | The scalars, filters and types every entity shares |
| `api/openapi/components/<Schema>.yaml` | Schemas more than one tag reaches. `bundle` fails on a `$ref` to another tag file, so a schema a second tag needs moves here |
| `api/storageproxy/<tag>.yaml` | OpenAPI source of the Storage Proxy api (BEP-1100), apart from the Manager: `merge` and `check` do not read it |
| `api/schema.graphql`, `api/openapi.yaml` | Merged files generated from the new sources. Do not edit them |
| `api/legacy/graphql/v2-schema.graphql`, `api/legacy/rest/openapi.json` | Snapshots, the baseline of `apischema compat`. Do not edit them |
| `api/legacy/graphql/v2/`, `api/legacy/rest/v2/` | What no new entity replaces: `common.graphqls`, `service_catalog.graphqls`, the node federation stubs (`*_node.graphqls`), `{root,export,secrets,service-catalogs}.yaml` |

- `api/legacy/appproxy/` and `api/legacy/graphql/{schema,supergraph,v2-public-schema}.graphql` are kept whole, outside the `v2/` files.
- The `/v2/export/*/csv` paths of `export.yaml` are replaced by `POST /v2/<tag>/export`, `/scoped/export` and `/my/export` of `sessions`, `users`, `projects` and `audit-logs`.

## Commands

```
go run ./tools/apischema check   # validate the schemas merged from the sources and the legacy files; exit 1 on a problem
go run ./tools/apischema compat  # print the breaking changes against the snapshots; a report, exit 0
go run ./tools/apischema merge   # write api/schema.graphql and api/openapi.yaml from the new sources
go run ./tools/apischema relay-schema --out <file>   # write the schema the WebUI queries run against
go run ./tools/apischema bundle --tag <tag> --out <file> [--src <dir>]   # one tag with the shared schemas it reaches, for oapi-codegen
scripts/check-webui-relay.sh [--ref v2]   # compile the WebUI queries against that schema with the WebUI's relay-compiler
```

`check` runs in the CI `build` job. A name defined in two files is a problem, except:

- `Query`, `Mutation` and `Subscription` may be in both `api/graphql` and `api/legacy/graphql/v2/common.graphqls`; the fields are combined and a field name on both sides is a problem.
- Do not declare `schema` in `api/graphql`: the legacy `common.graphqls` does.
- A scalar or directive on both sides must be identical.
- A component schema in both `api/openapi` and `api/legacy/rest/v2` must be identical. An operation (path and method) on both sides is a problem.

- `check` also checks filters, GraphQL and REST pairs and names: read `tools/apischema/AGENTS.md` when you write a filter, a shared type, a scope input or an `admin` or `readable` name, or when `check` fails.

## Code generation

`go generate ./...` runs gqlgen and oapi-codegen on `api/graphql` and `api/openapi`; `api/legacy/` is never an input. CI `generate-diff` fails when the committed output differs.

| Side | Config and directive | Output |
|---|---|---|
| GraphQL | `internal/api/graphql/gqlgen.yml`, `internal/api/graphql/doc.go` | `internal/api/graphql/gen/`; resolver bodies in `internal/api/graphql/resolver/<file>.resolvers.go` are written by hand |
| REST | `internal/api/rest/<tag>/oapi-codegen.yaml` and the tag's `doc.go`: `apischema bundle`, then `oapi-codegen` (`net/http` strict server) | `internal/api/rest/<tag>/gen/` |
| REST, Storage Proxy api | `internal/api/storageproxy/oapi-codegen.yaml` and its `doc.go`: `apischema bundle --src api/storageproxy` | `internal/api/storageproxy/gen/`; the `client-files` tag goes to `internal/api/storageproxy/clientfiles/gen` |

- REST has one package `internal/api/rest/<tag without hyphens>/` per tag. A tag no Story has implemented has generated code only, so its paths answer 404.
- The check rules of `api/openapi` do not apply to `api/storageproxy`. Its request and state files and their HMAC are `internal/domain/storageproxy`.
- A schema two or more tags reach is a file of `api/openapi/components/`; `go generate ./...` bundles every tag, so `generate-diff` fails on a `$ref` to another tag's schema.
- `internal/api/frametest` holds the test tag and test type, so the real schema keeps no fake entity. Only test files import it.

## GraphQL selection

A search reads only what the request selects (BEP-1086 `operations.md`).

- The resolver sets `Skip` of the search input from `pageSkip(ctx)` or `connectionSkip(ctx)` (`resolver/selection.go`). A new search calls the same function; REST keeps `Skip` zero.
- A Page type that adds a field beyond `items` and `totalCount` must update `pageSkip` too.
- The rule of the search itself is in `internal/store/api/search/AGENTS.md`.

## Serving

`internal/manager/app/routes.go` registers everything under `/api`.

| What | Where | Addition for a moved entity |
|---|---|---|
| REST tag | `mount` of the slot in `internal/manager/app/<entity>.go` | `<tag>rest.Mount(mux, baseURL, service, v)` |
| GraphQL | `build` and `connect` of the same slot | the Ops field in `<entity>Resolvers` of `internal/api/graphql/resolver/<entity>.go`, set by a method of `Resolver` that `connect` calls; its node loaders in `addNodeLoaders` of that file |

- GraphQL is `POST /api/admin/gql` and REST is `/api/v2/<entity>/...`. The WebUI changes the prefix only.
- A request authenticates unless its path is in `openPaths()` of a slot: `"<METHOD> /api/..."` matching a mounted route. The GraphQL endpoint is never open.
- The ext_authz path (`gatewayauth.AuthPath`) is outside `/api`, its middleware and the OpenAPI schema: Envoy calls it with its component token (`middleware.ExtAuthz`, `manager/app/extauthz.go`).
- The login check of the apps (`GET /api/v2/auth/app-login`, `middleware.AppLogin`) is a page a browser opens, not in the OpenAPI schema: it is an open path and authenticates the session cookie itself.
- REST errors are `application/problem+json` (`type`, `title`, `error_code`, `msg`, `data`); GraphQL sets `errors[].extensions.code`. Both come from the `errcode.Error`.
- A 4xx shows the message and a 5xx the title only. An error that is not an `errcode.Error` is `server_handle_internal`.
- A GraphQL variable that does not coerce is `request_parse_bad-request`.

## Input validation

The length, range and format of a plain input are in the schema. The server checks them before a handler or a resolver runs; an entity writes no validation code.

| Side | Declare | Generated |
|---|---|---|
| OpenAPI | `x-oapi-codegen-extra-tags: {validate: <rules>}` on a property of a component schema | the `validate` tag of the Go field |
| GraphQL | `@goTag(key: "validate", value: "<rules>")` on an input field; server only, `relay-schema` leaves it out. A gqlgen config that uses it has `directives: {goTag: {skip_runtime: true}}` | the `validate` tag of the model field |

The rules are those of go-playground/validator.

- A required string is `min=1,max=64` (characters), an optional one (a pointer) `omitnil,max=200`, an optional number `omitnil,min=1,max=100`, a format `email`.
- A nested object needs no tag. A list of input objects takes `dive` (`omitnil,max=3,dive`); the rules after a failed one do not run.
- OpenAPI also has the documented bound (`minLength`, `maxItems`, ...): write the same value in the tag. GraphQL has no documented bound, so the tag is the only source.
- `apischema check` fails on: a tag validator cannot use, a documented bound and a tag bound not both written or different, a list of objects without `dive`. This covers the request body schemas (`PageInput` exempt) and GraphQL input fields.
- A required UUID or object property of a REST request carries `validate: required`, and so does a required GraphQL input field `UUID!`; `check` fails without it. A nil UUID counts as left out.
- Do not put `omitnil` or `omitempty` before `required` or a `required_*` rule: they skip it, and `check` rejects that.
- A bare `UUID!` GraphQL argument has no tag, so a nil UUID there is the not found of its operation. A non-null input object or scalar field needs no tag.
- gqlparser 2.5.64 does not check `@oneOf` for a value sent in a variable.
- An exactly-one input (GraphQL `@oneOf`, or `minProperties: 1` with `maxProperties: 1`) has `required_without_all=<other fields>,excluded_with=<other fields>` on each field, a single field `required`. `check` fails on a missing tag or field.
- Write the other fields by their Go names (`createdAt` and `created_at` are `CreatedAt`).
- A list argument (`orderBy`, `scope`, `sides`, `ids`) carries the tag: `omitnil,min=1` if optional, `min=1,max=100` if required. An empty list answers `request_validate_bad-request`.
- `check` fails on a list argument without `min`, and on a REST list property of the same element type with other `minItems` or `maxItems`.
- A scope input whose fields are all optional rejects an empty value: with several fields each has `required_without_all=<the others>` before `omitnil` (single ids also `excluded_with`); one field is required (`[UUID!]!`, `required`). `check` fails otherwise.
- A REST `Decimal` field is a string in Go and its `pattern` is not checked: tag it `omitnil,decimal` (`dive,decimal` for a list). `check` fails without it.
- A name type (`entity.DomainName`) arrives as a `string`; do not use `@goField(type:)`. The conversion code calls `entity.Parse<Name>`.
- Its length limit in the tag equals the Go constant; add a test that reads the generated tag and compares it (`frametest/limits_test.go`).
- An update input is a pointer field in the API type; the conversion code builds `patch.Value` (omitted and null are both nil).
- A field a client clears with `null` (BEP-1086) is not a pointer. REST writes `x-go-type: patch.Value[<T>]` with `x-go-type-import` of `internal/domain/patch`, `x-go-type-skip-optional-pointer: true` and `x-omitzero: true`.
- GraphQL writes `@goField(omittable: true)` for it. Its tag is `omitnil,<rules>`, and the `T` of `x-go-type` is the Go type of the schema (`BigInt` is `int64`); `check` rejects another one.
- `internal/api/validate` does the check: REST `Mount` passes `v.Middleware()` to the strict server, GraphQL `resolver.NewHandler(es, v)` registers `v.FieldMiddleware()`.
- A GraphQL operation takes one input object named `input`. A path or query parameter and a scalar argument have no check.
- `check` fails on a REST request body that is a top-level list: put the list in a property of an object.
- A NUL character is not checked here: the store turns the database error into `InvalidInput` in `TranslateError`.
- A failure is `request_validate_bad-request`: REST `data.errors`, GraphQL `extensions.errors`, a list of `{field, rule, param}` in no promised order. `field` is the JSON path. The input value is in neither the response nor the log.

## Merged schema files

- A change to a source updates `api/schema.graphql` and `api/openapi.yaml` in the same PR: `go generate ./...` runs `apischema merge`, and `generate-diff` fails when they differ.
- The merged files have no code generation directive or extension key, so write a rule a client must follow (length, count, exactly one) in the description too.
- The WebUI `v2` branch compiles its relay queries and generates its types from these files.

## Compatibility check

A schema change runs `apischema compat` and `scripts/check-webui-relay.sh`. Neither is a CI job.

- A change that breaks a client gets one work item in the WebUI epic. The WebUI is fixed on its `v2` branch, with pull requests whose base is `v2`.
- `relay-schema` includes the graphene (v1) fields so `relay-compiler` can compile the WebUI; the Go server does not serve them.
- A legacy type that stops matching an interface because a type it names was replaced loses that `implements` in `relay-schema`. No schema file or response changes.

## Schema writing rules

### Fields

- Before you write the schema of an entity anew, check the requirement and the users of each existing field, decide to keep, move or delete it, and put the table in the spec of the entity.
- Keep the fields flat. Group in an object only values that are null together or have a meaning only together (BEP-1086).
- Do not add a field without a basis in `main` or a BEP.
- The descriptions of the new GraphQL schema say `Added in 27.01.0`. A type moved from the legacy files does not keep its old version.
- The creation time is `createdAt` and the modification time `updatedAt` (REST `created_at`, `updated_at`). Rename the legacy `modifiedAt` when the entity moves.
- A to-one reference of a REST schema is the id (`<x>_id`), never the nested object. A cursor over it needs no REST schema.
- A purge answers the entity it removed (no `Purged<X>` or `Removed<X>` type; REST 202 when a worker finishes it, 200 when immediate). A byte size is `BigInt`.
- A partial bulk write answers `PartialBulk<X>Payload { successes, failed: [PartialBulkFailure!]! }` (`proposals/BEP-1086/bulk.md`).
- Its input list has `min=1,max=100` and no repeated id: `unique` on a list of ids, `unique=ID` (GraphQL) or `unique=Id` (REST) on a list of items, written before `dive`.
- In new code, the default of a create input field is set once, in the domain input (a nil pointer filled by a method such as `user.CreateInput.WithDefaults`). The conversions pass a left-out field as nil.
- The REST property carries `default` with that value and `check` compares it with the GraphQL default. gqlgen fills the SDL default before the resolver runs, so it must equal the domain default; a resolver test checks it.

### Lists and pages

- A field that answers a `<Y>Page` or `<Y>Connection` of another entity under a parent is non-null.
- When the user may read the parent but lacks the READ of the child type in it, the field answers an empty page, not Forbidden. The resolver uses `ListUnder` of the child (`pipeline.ReadUnder`), not the scoped search.
- A child that is in the global scope only, not in the parent scope, is decided by the READ in the global scope: deciding in the parent shows ids and counts to a user who cannot get one.
- A list under a parent has no `orderBy` when its row has no column to order by other than ids; it is read in the order of its key.
- The offset search answers `<X>Page { items: [<X>!]!, totalCount: Int! }` (REST `items`, `total_count`). The arguments are `limit`, `offset` in this order, defaulting to `null`; a REST body takes `PageInput`.
- The cursor search follows `proposals/BEP-1086/operations.md`: `admin<X>Connection` and `scoped<X>Connection` with `first`, `after`; REST `POST /v2/<tag>/search/cursor` and `/scoped/search/cursor` with `limit`, `after`. REST references the shared `PageInfo` schema by `$ref`.
- The aggregate of an entity is GraphQL `admin<X>Aggregate(filter, groupBy, orderBy, limit)` and REST `POST /v2/<tag>/aggregate`, shaped by `proposals/BEP-1086/aggregate.md` with the shared types of `common.graphqls`.
- `groupBy` is an input with one field per group field, in the names of the filter. `orderBy` is a list of `@oneOf` inputs (a key field, `count`, or a metric of a value field).
- A boolean key takes `BooleanGroup` (`includeNull`) and its filter is `Boolean`.
- A group is `{ key, count }` and `total` is `{ count }`; add a value field (`AggregateDecimal`, ...) only when the spec of the entity names it. The filter is that of the search.
- `includeNull` defaults to `true`; `false` leaves the null group out and the total still counts it. `includeEmpty` `true` is rejected.
- A REST key leaves out a key not grouped by and writes a NULL value as null (`patch.Value`, `x-omitzero`). When no row has a value, `AggregateDecimal` numbers are null in GraphQL and absent in REST, and REST `AggregateDateTime` leaves out `min` and `max`.

### Filters

- A filter is named `<X>Filter`, `Admin<X>Filter` or `Scoped<X>Filter`. `<X>Filter` holds the fields of the entity, including those every access path shares (`state`, `desiredState`).
- `<X>Filter` has no `AND`, `OR`, `NOT` and no relation field. REST defines it only when a request uses it.
- A list under another entity, and `some`, `every`, `none` of a relation filter, take `<X>Filter`, never an `Admin` or `Scoped` filter.
- `Admin<X>Filter` and `Scoped<X>Filter` hold every field of `<X>Filter` and add `AND`, `OR`, `NOT` (lists of their own type, `min=1,dive`, upper case in GraphQL and REST) and `<Y>RelationFilter` fields.
- GraphQL spells the fields of `<X>Filter` out again with the same type, default and `@goTag`. REST writes `allOf: [$ref <X>Filter, {AND, OR, NOT, relation fields}]`.
- `<Y>RelationFilter` has `some`, `every`, `none` of `<Y>Filter` and `exists` (Boolean), one per target.
- A filter on an enum field takes `<Enum>EnumFilter` (`equals`, `in`, `notEquals`, `notIn`; `in` and `notIn` `omitnil,min=1`), never a list of the enum. `check` rejects a list.

### Order

- Each entity has `input <X>OrderBy @oneOf { <field>: OrderDirection, <relation>: <Y>OrderBy }`, requested as `orderBy: [<X>OrderBy!]`. REST takes the same JSON.
- `OrderDirection` (`ASC`, `DESC`) is the only order type in the common files. Do not add an order type per value type.
- An element has one key; the list order is the priority.
- Order fields only on indexed columns. Give no order field to an id, a reference id, a JSON field or a list field.
- An enum value has no request-side priority. An entity that needs one exposes an indexed rank field.
- Nest `<relation>: <Y>OrderBy` only for a to-one relation where reading the parent implies reading the related row. Do not nest a to-many relation.
- The default is `createdAt DESC`; the search frame appends the id as the last key.
- An entity whose order a person sets with `rank` (metric charts, deployment revision presets, runtime variant presets), and the metric presets under a category, default to `rank ASC`.

### Enum

- Use an API enum only for a closed set of states the server defines: status, desired state, role, `OrderDirection`.
- Write a value that grows by configuration or plugins, and a name a human chooses, as a string.
- Adding a value to an output enum goes into the WebUI epic.

## Implementing an entity

The schema of every entity is declared and the code is generated. The Story of an entity implements the resolvers and handlers; it does not rewrite the schema, except to fix a mistake in it.

1. Read the spec of the entity and its schema file. A change of the schema updates both sides and the merged files in the same PR.
2. For each GraphQL field, replace the `notImplemented` body of its resolver. Add the Ops field to `<entity>Resolvers` in `internal/api/graphql/resolver/<entity>.go`; `New` does not change.
3. For the REST tag, write the strict server handler and fill `mount` of its slot. A store that needs another entity's store gets it with `slotOf`; a request that skips authentication goes in `openPaths`.
4. Add the tests of the operations (the gate, the input errors and the result), and the node loader of a `Node` type.
5. Run `go run ./tools/apischema check`, `go generate ./...` and `go test` for the changed packages.

- `internal/manager/app/schemainput_test.go` sends every field of every `*Filter` and `*OrderBy` input (root `Query` fields and REST bodies) through the manager's handlers, one at a time.
- It fails for a rejected field not in `schemaInputExclusions` (`schemainput_exclusions_test.go`) and for a listed field that is accepted. A story that makes a field accepted removes its entries.
- That test stops at the conversion: it does not reach the SQL of the store, and does not send a field of a nested filter argument (`Domain.projects(filter)`).
