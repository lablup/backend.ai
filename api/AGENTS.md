# API definitions

## Layout

| Path | Content |
|---|---|
| `api/graphql/common.graphqls` | The scalars `DateTime`, `UUID` and `JSON` (`JSON` is also in the legacy `common.graphqls`, identical, and maps to `graphql.Map`; a REST property of the type `object` pairs with it), `Node`, `OrderDirection`, `StringFilter`, `UUIDFilter`, `DateTimeFilter`, `PartialBulkFailure`, `PageInfo`, and `Query` with `node` and `nodes`. Their legacy definitions are removed from `api/legacy/graphql/v2/common.graphqls`, `PageInfo` included (the first cursor search needs it in the files gqlgen reads; the legacy types that refer to it use this one in the merge) |
| `api/openapi/components/<Schema>.yaml` | The shared schemas `Problem`, `ProblemData`, `FieldError`, `PageInput`, `PageInfo`, `OrderDirection` (identical to the legacy one: `asc`, `desc`), `StringFilter`, `UUIDFilter`, `DateTimeFilter`, `PartialBulkFailure` |
| `api/graphql/<entity>.graphqls`, `api/openapi/<tag>.yaml` | The schema sources. Each entity is written anew with the standard operation names and shapes. `domain.graphqls` and `domains.yaml` are the first entity |
| `api/schema.graphql`, `api/openapi.yaml` | The merged schema files, generated from the new sources only (no legacy). Do not edit them |
| `api/legacy/graphql/v2-schema.graphql`, `api/legacy/rest/openapi.json` | The snapshots. Do not edit them: they are the baseline of `apischema compat` |
| `api/legacy/graphql/v2/<entity>.graphqls`, `common.graphqls` | The GraphQL snapshot, split once into these files (Legacy split rules below). The entity's schema PR deletes its file |
| `api/legacy/rest/v2/<tag>.yaml`, `components/<Schema>.yaml`, `root.yaml` | The `/v2` part of the REST snapshot split once. The entity's schema PR deletes its tag file and the schemas only that tag reached |

`api/legacy/appproxy/` and `api/legacy/graphql/{schema,supergraph,v2-public-schema}.graphql` are not split.

## Commands

```
go run ./tools/apischema check   # validate the schemas merged from the sources and the legacy files; exit 1 on a problem
go run ./tools/apischema compat  # print the breaking changes against the snapshots; a report, exit 0
go run ./tools/apischema merge   # write api/schema.graphql and api/openapi.yaml from the new sources
go run ./tools/apischema relay-schema --out <file>   # write the schema the WebUI queries run against
go run ./tools/apischema bundle --tag <tag> --out <file> [--src <dir>]   # one tag with the shared schemas it reaches, for oapi-codegen
scripts/check-webui-relay.sh [--ref v2]   # compile the WebUI queries against that schema with the WebUI's relay-compiler
```

`check` runs in the CI `build` job. It parses and validates the GraphQL schema merged from `api/graphql` and `api/legacy/graphql/v2`, and checks that the OpenAPI merged from `api/openapi` and `api/legacy/rest/v2` has every `$ref` resolved. A name defined in two files is a problem, except:

- `Query`, `Mutation` and `Subscription` may be defined in both `api/graphql` and `api/legacy/graphql/v2/common.graphqls`, so that code generation on `api/graphql` alone has the base type. The fields are combined, and a field name on both sides is a problem. Do not declare `schema` in `api/graphql`: `common.graphqls` of the legacy files does.
- A scalar or directive defined on both sides must be identical.
- A component schema may be defined in both `api/openapi` and `api/legacy/rest/v2` when the two definitions are identical (compared as parsed values). A different definition is a problem. An operation (path and method) on both sides is a problem.

A root type left with no field in the merge is dropped from the merged schema. A federation stub (`extend type X` of a type no file defines) counts as the definition of `X`.

`check` also applies three rules to `api/graphql` and `api/openapi` (the legacy types are not checked, only a legacy argument that takes a new filter):

- Filter rules: the filter rules of "Code generation" below (a field that is a list of an enum is a problem too), for every `<X>Filter`, `Admin<X>Filter`, `Scoped<X>Filter` and `<Y>RelationFilter`, in GraphQL and REST, and an argument of a field of a non-root type (a legacy field too) that takes an `Admin` or `Scoped` filter is a problem.
- GraphQL and REST types: a GraphQL input, object or enum and the REST schema of the same name must have the same fields and enum values. A field is compared by name (`createdAt` and `created_at`; `AND`, `OR`, `NOT` stay as they are), type (`String`, `Int`, `Boolean`, `UUID` and `DateTime` against the REST type and format, a list, a referenced type name), required (non-null with no default against `required`) and an enum by its values (upper case against lower case). A REST `allOf` is compared as the merged fields. The intended differences are fixed rules: the GraphQL `entityId` is the REST `id`, and the `id` of a `Node` and the `purgedId` of an unlink payload (a Relay ID each) have no REST field. A type that only one side defines is not compared.
- Admin names: the `admin` prefix (`admin` and an upper case letter) marks the form without a scope of an operation that takes a scope (BEP-1086 operations): a search over every row (`adminDomains`, REST `adminSearchDomains`), an aggregate over every row (`adminDomainAggregate`, REST `adminAggregateDomains`) and the create of an entity no scope owns (`adminCreateDomain`; the create of an entity under a scope takes the owning scope as input). An operation that names its target by `id`, `ids` or `items` (get, update, delete, restore, purge and their bulk forms) takes no prefix: it differs from the scoped one only by who may call it, so it is one operation and the gate checks the permission. `check` accepts a GraphQL `Query` field that answers `<X>Page`, `<X>Connection` or `<X>Aggregate`, a `Mutation` field that starts with `adminCreate`, and a REST operationId that starts with `adminSearch`, `adminAggregate` or `adminCreate`; every other `admin` name is a problem. It checks the name, not the input of the operation.

## Code generation

`go generate ./...` runs gqlgen and oapi-codegen (both pinned by the `tool` directive of `go.mod`). The inputs are `api/graphql` and `api/openapi`; `api/legacy/` is never an input. CI `generate-diff` fails when the committed output differs. Generated files are collapsed in a PR by `.gitattributes`.

| Side | Config and directive | Output |
|---|---|---|
| GraphQL | `internal/api/graphql/gqlgen.yml`, directive in `internal/api/graphql/doc.go`. Layout is follow-schema | `internal/api/graphql/gen/` (executor and models, generated). `internal/api/graphql/resolver/<file>.resolvers.go` (resolver bodies written by hand, signatures kept by gqlgen) |
| REST | one `internal/api/rest/<tag>/oapi-codegen.yaml` and two directives in the tag's `doc.go`: `apischema bundle`, then `oapi-codegen` (`net/http` strict server) | `internal/api/rest/<tag>/gen/openapi.yaml` (the tag with the shared schemas it reaches, generated) and `gen/<tag>.gen.go` |

- gqlgen moves code that is not a resolver out of a `*.resolvers.go` file. Put helpers in another file of the package.
- gqlgen rejects a root type with no field. `common.graphqls` has `Query` only. The first entity file with a mutation (or subscription) defines `type Mutation` (or `type Subscription`), `domain.graphqls` for now, and later entity files `extend` it.
- `internal/api/graphql/gqlgen.yml` lists the schema files that have a resolver: `common.graphqls`, `domain.graphqls` and `history.graphqls`. An entity's file joins it in the PR that implements its resolver: gqlgen writes a resolver that panics with "not implemented" for each new field, and the root `Resolver` does not compile without those methods, so the schema and its resolvers come together.
- A scalar of `common.graphqls` maps to a type with the marshal functions of gqlgen (`UUID` to `github.com/99designs/gqlgen/graphql.UUID`, `DateTime` to `graphql.Time`); `uuid.UUID` has none.
- oapi-codegen resolves `$ref` inside one document, so `bundle` copies the shared schemas of `api/openapi/components` that a tag reaches into the tag's `gen/openapi.yaml`. Each tag package then holds its own copy of the generated type.
- The aggregate of an entity (BEP-1086 `aggregate.md`, `domains` is the first) is GraphQL `admin<X>Aggregate(filter, groupBy, orderBy, limit)` answering `<X>Aggregate { total, groups }` and REST `POST /v2/<tag>/aggregate` (`adminAggregate<X>`) with `filter`, `group_by`, `order_by` and `limit`. The shared types are `EnumGroup` (`includeEmpty` is reserved and `true` is rejected), `DateTimeGroup` (`interval`, `timezone`), `UUIDGroup` and `StringGroup` (`includeNull`, default `true`; `false` leaves the null group out of the groups and the total still counts it), `ToManyGroup` (a `@oneOf` of the group types of the child field: `uuid`, `string`, `enum`, `dateTime`; a row counts once in each of its groups and once in the total), `AggregateInterval`, `AggregateDateTime`, `AggregateBoolean` and `AggregateDecimal` (`count`, `sum`, `min`, `max`; the numbers are decimal strings, null in GraphQL and absent in REST when no row has a value). `groupBy` is an input with one field per group field, in the names of the filter; `orderBy` is a list of `@oneOf` inputs (a key field, `count`, or a metric of a value field). A group is `{ key, count, <value fields> }` and `total` has the same value fields. The filter is that of the search, so `total.count` equals the `totalCount` of the search. A GraphQL key field that is not in `groupBy` is null; a REST key leaves it out and writes a NULL value as null (`patch.Value`, `x-omitzero`). A REST `AggregateDateTime` leaves out `min` and `max` when no row has a value (GraphQL: null). The framework is `search.Spec.Aggregate`.
- The offset search of an entity answers `<X>Page { items: [<X>!]!, totalCount: Int! }` in GraphQL and a `<X>Page` schema with `items` and `total_count` in REST. The page arguments are `limit` and `offset` on the field, in this order, each defaulting to `null`, and a REST search body takes the `PageInput` schema. The cursor search follows the Relay Cursor Connections shape in `proposals/BEP-1086/operations.md`: GraphQL `admin<X>Connection` and `scoped<X>Connection` with `first` and `after`, REST `POST /v2/<tag>/search/cursor` and `/scoped/search/cursor` with `limit` and `after`, both answering `<X>Connection { edges { node, cursor }, pageInfo }` with `PageInfo` of `common.graphqls` (REST: the shared `PageInfo` schema, referenced by `$ref`). `history.graphqls` and `transition-history.yaml` (the transition history, searched by target type and id) are the first entity with it, and have the offset search too (`adminTransitionHistories`, `scopedTransitionHistories`, `POST /v2/transition-history/search` and `/scoped/search`) with a fixed order and no `orderBy`, and `internal/api/historyapi` holds the operations both sides call.
- The partial bulk writes follow `proposals/BEP-1086/bulk.md`: one `PartialBulk<X>Payload { successes, failed: [PartialBulkFailure!]! }` (REST `PartialBulk<X>Payload`) answers all of them. The input list has `min=1,max=100` and no repeated id: `unique` on a list of ids, `unique=ID` (GraphQL) or `unique=Id` (REST) on a list of items, written before `dive`. `apischema check` tries the rule on the generated Go field names.
- The descriptions of the new GraphQL schema say `Added in 27.01.0`. A type moved from the legacy files does not keep its old version.
- The creation time is `createdAt` and the modification time is `updatedAt` (REST `created_at`, `updated_at`), as the database columns. The legacy `modifiedAt` is renamed when the entity moves.
- Before writing the schema of an entity anew, check the requirement and the actual users of each existing field, decide to keep, move or delete it, and put the table in the body of the schema PR.
- A filter on an enum field takes `<Enum>EnumFilter` (`equals`, `in`, `notEquals`, `notIn`; `in` and `notIn` take at least one value, `omitnil,min=1`), never a list of the enum. `apischema check` rejects a field of a `<X>Filter` that is a list of an enum. The suffix `EnumFilter` keeps the name apart from the entity filters.
- A filter is named `<X>Filter`, `Admin<X>Filter` or `Scoped<X>Filter`. `<X>Filter` holds the fields of the entity, including those every access path shares (`state`, `desiredState`, REST `state`, `desired_state`). The `filter` argument of a list under another entity, and `some`, `every`, `none` of a relation filter, take `<X>Filter`, never an `Admin` or `Scoped` filter. `Admin<X>Filter` and `Scoped<X>Filter` hold every field of `<X>Filter` and add `AND`, `OR`, `NOT` (each a list of their own type, with `min=1,dive`, in upper case in GraphQL and REST) and fields whose type is `<Y>RelationFilter`. GraphQL spells the fields of `<X>Filter` out again (an input has no inheritance), with the same type, default and `@goTag`; REST writes `allOf: [$ref <X>Filter, {AND, OR, NOT, relation fields}]`. `<Y>RelationFilter` has `some`, `every`, `none` of `<Y>Filter` and `exists` (Boolean), one per target. `<X>Filter` has no `AND`, `OR`, `NOT` and no relation field. REST defines `<X>Filter` only when a request uses it.
- A GraphQL search reads only what the request selects (BEP-1086 `operations.md`). Its resolver sets `Skip` of the search input from `pageSkip(ctx)` (`totalCount` selected: count; `items` selected: rows) or `connectionSkip(ctx)` (`edges { node }` selected: rows; `pageInfo` or `edges` selected: cursors and `hasNextPage`) in `internal/api/graphql/resolver/selection.go`. A request that selects `pageInfo` alone reads the cursor columns of the page and the row past it, no record. A Page type that adds a field beyond `items` and `totalCount` must update `pageSkip` too (`selection.go` compares the field names). A new search calls the same function; REST keeps `Skip` zero and reads everything. `internal/store/api/search/AGENTS.md` has the rule of the search.
- DataLoaders (`github.com/vikstrous/dataloadgen`) are made per request by `resolver.NewHandler` (`internal/api/graphql/resolver/node.go`):
  - Every Node type (entity, relation or field) has one by-id loader (`nodeLoader`) in `requestLoaders.nodes`, keyed by the GraphQL type name in `Resolver.newLoaders`. Its batch function (`domainNodes`, `domainRegistryNodes`) calls the bulk get of its ops.
  - A to-one reference field reuses the by-id loader of its target.
  - A to-many field under a parent (`Domain.containerRegistries`) has a loader keyed by the parent id and the arguments (`requestLoaders.registries`, a `registryListLoader`). Its batch function (`Resolver.registryLists`) groups the keys by the arguments and calls one list of the ops per group, which pages each parent on its own.
  - A top-level search has no loader.
- A field of a `Node` Object type that refers to one other `Node` Object type (`Image.registry`, not a list) has no REST property: REST carries the id (`registry_id`), and `apischema check` leaves the field out of the pair check.
- A field with arguments on an Object type has no REST property, so `apischema check` leaves it out of the GraphQL and REST pair check. Map it to a resolver in `gqlgen.yml` (`models: <Type>: fields: <field>: resolver: true`).
- A list under a parent has no `orderBy` when its row has no column to order by other than ids; it is read in the order of its key.
- `internal/api/frametest` holds one test tag and one test GraphQL type with their own sources and generated code, so the real schema keeps no fake entity. Only test files import it.

## Serving

`internal/manager/app/routes.go` registers everything under `/api`. A path no registration covers answers 404 with the problem body.

| What | Where | Addition for a moved entity |
|---|---|---|
| REST tag | `restMounts()` | `<tag>rest.Mount(mux, baseURL, service, v),` (the oapi-codegen strict server with the `validate` middleware, `problem.RequestError` and `problem.ResponseError`, registered below `/api`) |
| GraphQL | `executableSchema()` | the entity's Service field in `resolver.Resolver` |

GraphQL is `POST /api/admin/gql` (the WebUI posts to `/admin/gql` today, so the WebUI change is the prefix only, as for REST); REST is `/api/v2/<entity>/...`. Request id, log, panic recovery and `middleware.Authenticate` run on every path. `app.Options.Authenticator` is the caller identification; when it is nil every `/api` request answers 401 (`auth_authenticate_unauthorized`). The real authenticators belong to the API common layer.

Error shapes: REST answers `application/problem+json` (`type`, `title`, `error_code`, `msg`, `data`), GraphQL sets `errors[].extensions.code`, both from the `errcode.Error` in the error; a 4xx shows the message and a 5xx shows the title only. An error that is not an `errcode.Error` is `server_handle_internal`. A GraphQL variable that does not coerce (a required input field that is missing or null) is `request_parse_bad-request`.

## Input validation

The length, range and format of a plain input are in the schema. The server checks them before a handler or a resolver runs; an entity writes no validation code.

| Side | Declare | Generated |
|---|---|---|
| OpenAPI | `x-oapi-codegen-extra-tags: {validate: <rules>}` on a property of a component schema | the `validate` tag of the Go field |
| GraphQL | `@goTag(key: "validate", value: "<rules>")` on an input field. The directive is declared in `common.graphqls` and is server only: `relay-schema` leaves it out. A gqlgen config that uses it has `directives: {goTag: {skip_runtime: true}}` | the `validate` tag of the model field |

- The rules are those of go-playground/validator. A required string is `min=1,max=64` (the length counts characters), an optional one (a pointer) `omitnil,max=200`, an optional number `omitnil,min=1,max=100`, a format `email`. A nested object needs no tag. A list of input objects takes `dive` (`omitnil,max=3,dive`); the rules after a failed one do not run.
- OpenAPI also has the documented bound (`minLength`, `maxLength`, `minimum`, `maximum`, `minItems`, `maxItems`). Write the same value in the tag. GraphQL has no documented bound, so its tag is the only source.
- `apischema check` fails on: a tag value validator cannot use (an unknown rule name, a parameter it cannot read), a documented bound and a tag bound that are not both written or differ, and a list of objects without `dive`, for the schemas a request body reaches in `api/openapi` (`PageInput` is exempt: `pageinput` checks it), and for the input fields of `api/graphql`.
- A required UUID or object property of a REST request schema carries `validate: required`: the generated type holds the zero value for a property the body leaves out, so the tag is what answers 400. `omitnil` or `omitempty` with `required` is rejected because the validator stops at them for a zero value and skips the rules after them. A nil UUID counts as left out. A GraphQL input field `UUID!` that is required carries `@goTag(key: "validate", value: "required")` for the same answer (`request_validate_bad-request`); a GraphQL argument that is a bare `UUID!` (`domain(id:)`) has no tag, so a nil UUID there is the not found of its operation. `apischema check` fails on a required REST property and on a GraphQL input field `UUID!` (no default) without it; a non-null input object or scalar field needs no tag, as the GraphQL layer rejects a missing one. A required string, a list and a number take their own length or range rule.
- An exactly-one input (GraphQL `@oneOf`, or an OpenAPI request schema with `minProperties: 1` and `maxProperties: 1`) takes exactly one field. gqlparser 2.5.64 does not check `@oneOf` for a value sent in a variable, so each field carries `required_without_all=<the other fields>,excluded_with=<the other fields>`, and a single field carries `required`. Write the other fields by their Go names (`createdAt` and `created_at` are `CreatedAt`). `apischema check` fails on a field without the tag or whose tag misses one of the other fields, so a field added later cannot skip it.
- A name type (`entity.DomainName`) arrives as a `string`; do not use `@goField(type:)` (gqlgen then asks a resolver per field). The conversion code calls `entity.Parse<Name>`. Write the length limit in the tag equal to the Go constant and add a test that reads the generated tag and compares it (`frametest/limits_test.go`).
- An update input is a pointer field in the API type (omitted and null are both nil). The conversion code builds `patch.Value`; the validator does not read it. A field that a client clears with `null` (BEP-1086) is not a pointer: REST writes `x-go-type: patch.Value[string]` with `x-go-type-import` of `internal/domain/patch`, `x-go-type-skip-optional-pointer: true` and `x-omitzero: true`, and GraphQL writes `@goField(omittable: true)` (declared in `common.graphqls`, server only), which generates `graphql.Omittable[*string]`. The validator reads the value they hold (`validate.New` registers both types), so the `validate` tag stays the same.
- `internal/api/validate` does the check. REST: `Mount` takes the `*validate.Validator` and passes `v.Middleware()` to the strict server, which checks the request object (its `Body`). GraphQL: `resolver.NewHandler(es, v)` registers `v.FieldMiddleware()`, which checks every input object argument and list of input objects before the resolver; an operation takes one input object, named `input`. A path or query parameter and a scalar argument have no check. `apischema check` fails on a REST request body that is a top-level list (an inline `type: array`, or a `$ref` to one): put the list in a property of an object.
- A NUL character in a string is not checked here: the store turns the database error (SQLSTATE `22021` text, `22P05` jsonb) into `InvalidInput` in `TranslateError`.
- A failure is `request_validate_bad-request` in both: REST `data.errors`, GraphQL `extensions.errors`, a list of `{field, rule, param}` in no promised order. `field` is the JSON path (`parts[1].label`). The input value is in neither the response nor the log.

## Merged schema files

`apischema merge` reads `api/graphql/*.graphqls` and `api/openapi/<tag>.yaml` with `api/openapi/components/` (never `api/legacy/`) and writes `api/schema.graphql` and `api/openapi.yaml` (one OpenAPI 3 document with every tag and the shared schemas). Both start with a `# Code generated ... DO NOT EDIT.` line and are sorted, so the output does not depend on the file order. A name defined in two sources fails the merge.

- The merged files have no code generation directive or extension key: `apischema merge` drops the gqlgen directives (`@goTag`, `@goField`, `@goModel`, `@goExtraField`, `@goEnum`, `@goEmbedInterface`) with their definitions from `api/schema.graphql`, and the oapi-codegen keys (`x-go-*`, `x-oapi-codegen-*`, `x-omitempty`, `x-omitzero`, `x-enum-varnames`, `x-enumNames`) from `api/openapi.yaml`. gqlgen reads `api/graphql`, and `apischema bundle` reads `api/openapi/<tag>.yaml`, so generation and the checks are unchanged. A rule a client must follow (length, count, exactly one) is also written in the description.
- `apischema merge` adds the definition of a directive the schema uses that gqlparser's prelude defines (`@oneOf`), because a client has no prelude. `@skip`, `@include`, `@deprecated` and `@specifiedBy` are not defined. A used directive with no definition fails the merge.
- `go generate ./...` runs it (directive in `api/doc.go`) and the files are committed; `generate-diff` fails when they differ from the sources. A change to a source updates both files in the same PR.
- `release.yml` uploads both as the `schemas` artifact of a release.
- The server does not serve the REST spec; GraphQL uses introspection.
- Users: the WebUI `v2` branch compiles its relay queries and generates its types from these files.

## Compatibility check

A schema PR runs two tools. Neither is a CI job. Both report nothing right after the split, when no new schema exists.

`compat` compares the merged schemas (`api/graphql` + `api/legacy/graphql/v2`, and `api/openapi` + `api/legacy/rest/v2`) with the snapshots: the GraphQL snapshot, and the `/v2` paths and the schemas they reach in the REST snapshot. It prints one line per breaking change and exits 0.

| Breaking change | Line |
|---|---|
| Removed or renamed type, field, argument, enum value, union member, interface | `graphql type removed: <Type>`, `graphql field removed: <Type>.<field>`, `graphql argument removed: <Type>.<field>(<arg>)`, `graphql enum value removed: <Enum>.<VALUE>`, `graphql union member removed: <Union> = <Member>`, `graphql interface removed: <Type> implements <Interface>` |
| Changed kind or type | `graphql type kind changed: <Type> (<old> -> <new>)`, `graphql field type changed: <Type>.<field> (<old> -> <new>)`, `graphql argument type changed: ...`, `graphql input field type changed: ...` |
| Required input added | `graphql input field required added: <Type>.<field>`, `graphql argument required added: <Type>.<field>(<arg>)` |
| REST path, operation, parameter, body, response | `openapi path removed: <path>`, `openapi operation removed: <METHOD> <path>`, `openapi parameter removed: <METHOD> <path> (<in> <name>)`, `openapi parameter required added: ...`, `openapi request body removed: ...`, `openapi response removed: <METHOD> <path> <status>`, `openapi content type removed: ...` |
| REST schema | `openapi property removed`, `openapi type changed`, `openapi enum value removed`, `openapi property required added` (request), `openapi property required removed` (response), `openapi composition changed`, each followed by `schema <Name> (request or response).<property path>` |

- On an output, a field that becomes non-null is not breaking; becoming nullable is. On an input, an argument or field that becomes nullable is not breaking; becoming non-null is, unless it has a default value.
- A new type, field, optional argument, enum value, path or property is not breaking.
- A change inside a named REST schema is printed once for the schema, however many operations use it.

`relay-schema` writes the schema the WebUI runs against, without federation directives and types. Precedence: `api/graphql` > `api/legacy/graphql/v2` > the graphene part of the legacy schema (`api/legacy/graphql/schema.graphql`). A type a higher source defines replaces the lower definition whole, and a root field a higher source defines wins; distinct root fields are combined. The graphene (v1) fields are in it only so `relay-compiler` can compile the WebUI today; the Go server does not serve them.

`scripts/check-webui-relay.sh` clones the WebUI at `--ref` (default `v2`, the WebUI branch that adapts to the Go API), writes that schema to its `data/schema.graphql` and runs the `relay-compiler` version of its `pnpm-lock.yaml`. It fails when a query, mutation or fragment of the WebUI does not compile, and when the ref does not exist. It does not use `--validate`: the generated files of the WebUI differ whenever the backend adds a field, which breaks no query.

## Schema writing rules

Order:

- Each entity has `input <X>OrderBy @oneOf { <field>: OrderDirection, <relation>: <Y>OrderBy }`, requested as `orderBy: [<X>OrderBy!]`. REST takes the same JSON.
- `OrderDirection` (`ASC`, `DESC`) is the only order type in `common.graphqls` and in the OpenAPI common components. Do not add an order type per value type.
- An element has one key. The list order is the priority.
- Order fields only on indexed columns. Give no order field to an id, a reference id, a JSON field or a list field.
- An enum value has no request-side priority. An entity that needs one exposes an indexed rank field.
- Nest `<relation>: <Y>OrderBy` only for a to-one relation where reading the parent implies reading the related row. Do not nest a to-many relation.
- The default is `createdAt DESC`. The search frame appends the id as the last key.

Enum:

- Use an API enum (GraphQL `enum`, OpenAPI `enum`) only for a closed set of states the server defines: status, desired state, role, `OrderDirection`.
- Write a value that grows by configuration or plugins, and a name a human chooses, as a string.
- Adding a value to an output enum goes into the diff list of the schema PR and into the WebUI epic.

## Schema PR of an entity

1. Add the new schema under `api/graphql/` and `api/openapi/`, with the standard operation names and shapes. GraphQL type names have no `V2` suffix.
2. Delete the legacy files of the entity.
3. Point the legacy references that remain to the new types.
4. Run `go run ./tools/apischema check`, `go run ./tools/apischema compat` and `scripts/check-webui-relay.sh` (WebUI `v2`). Paste the output of the last two into the PR body.
5. Add one work item to the WebUI epic for each breaking change `compat` prints, including each old status value and deprecated field the new schema leaves out. The WebUI is fixed on its `v2` branch, with pull requests whose base is `v2`.

## Legacy split rules

The legacy files were split once from the snapshots as follows. No tool splits them again.

- An entity is an object type that implements `Node`.
- A type goes to the entity whose name its words spell, starting at any word: `CreateUsersV2Input` goes to `UserV2`. The longest name wins. A plural is the singular, case is ignored, and `V2` may be left out.
- A type that matches no entity goes to the entity that alone references it, once every referrer has an owner.
- A root field goes to the entity of its return type, else of the one entity among its argument types, else of the entity in its name.
- Scalars, directives, `schema`, federation names and what is left over go to `common.graphqls`. The root types are defined there; each entity adds its fields with `extend type Query`, `extend type Mutation`, `extend type Subscription`.

REST: an operation goes to the file of its first tag, and `v2/deployments/revision-presets` is `deployments-revision-presets.yaml`. A schema one tag reaches is in that tag's file, and one that two or more reach is in `components/`. `$ref` values stay `#/components/schemas/<Name>`. Keys are written sorted.
