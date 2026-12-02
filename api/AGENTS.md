# API definitions

## Layout

| Path | Content |
|---|---|
| `api/graphql/<entity>.graphqls`, `api/openapi/<tag>.yaml` | The schema sources. Each entity is written anew with the standard operation names and shapes. Empty until the first entity moves |
| `api/legacy/graphql/v2-schema.graphql`, `api/legacy/rest/openapi.json` | The snapshots. Do not edit them: they are the baseline of the WebUI compatibility check |
| `api/legacy/graphql/v2/<entity>.graphqls`, `common.graphqls` | The GraphQL snapshot split once by `apischema split`. The entity's schema PR deletes its file |
| `api/legacy/rest/v2/<tag>.yaml`, `components/<Schema>.yaml`, `root.yaml` | The `/v2` part of the REST snapshot split once. The entity's schema PR deletes its tag file and the schemas only that tag reached |
| `api/compat/allowlist.yaml` | The breaking changes the compatibility check allows, each with its WebUI issue |
| `api/compat/webui-commit.txt` | The WebUI commit (`lablup/backend.ai-webui`) the `relay-compiler` check compiles. One line, the full SHA |

`api/legacy/appproxy/` and `api/legacy/graphql/{schema,supergraph,v2-public-schema}.graphql` are not split.

## Commands

```
go run ./tools/apischema split   # one-shot: snapshots -> api/legacy/graphql/v2, api/legacy/rest/v2
go run ./tools/apischema check   # validate the schemas merged from the sources and the legacy files; exit 1 on a problem
go run ./tools/apischema compat  # list the breaking changes against the snapshots; exit 1 on one the allowlist does not name
go run ./tools/apischema relay-schema --out <file>   # write the schema the WebUI queries run against
```

`check` runs in the CI `build` job. It parses and validates the GraphQL schema merged from `api/graphql` and `api/legacy/graphql/v2`, and checks that the OpenAPI merged from `api/openapi` and `api/legacy/rest/v2` has every `$ref` resolved. A name defined in two files is a problem, except:

- `Query`, `Mutation` and `Subscription` may be defined in both `api/graphql` and `api/legacy/graphql/v2/common.graphqls`, so that code generation on `api/graphql` alone has the base type. The fields are combined, and a field name on both sides is a problem. Do not declare `schema` in `api/graphql`: `common.graphqls` of the legacy files does.
- A scalar or directive defined on both sides must be identical.
- A component schema may be defined in both `api/openapi` and `api/legacy/rest/v2` when the two definitions are identical (compared as parsed values). A different definition is a problem. An operation (path and method) on both sides is a problem.

A root type left with no field in the merge is dropped from the merged schema. A federation stub (`extend type X` of a type no file defines) counts as the definition of `X`.

## Compatibility check

The CI job `webui-compat` (in `ci-gate`) runs two checks. Both pass right after the split, when no new schema exists.

`compat` compares the merged schemas (`api/graphql` + `api/legacy/graphql/v2`, and `api/openapi` + `api/legacy/rest/v2`) with the snapshots: the GraphQL snapshot, and the `/v2` paths and the schemas they reach in the REST snapshot. It prints one line per breaking change; the line is the key of an allowlist entry.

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

A failure is one of two lines:

- `breaking change not in api/compat/allowlist.yaml: <key>`: the schema change breaks the WebUI. Add an entry, with the WebUI issue that adapts it, or keep the old shape.
- `allowlist entry matches no breaking change (remove it)`: the entry is stale. Remove it.

`api/compat/allowlist.yaml`:

```yaml
entries:
  - change: "graphql field removed: UserV2.isActive"
    webui: BAI-1234
```

`change` is the printed key, character for character. `webui` is the WebUI issue and is required. A key listed twice or an unknown field is an error.

`relay-schema` writes the schema the WebUI runs against, without federation directives and types. Precedence: `api/graphql` > `api/legacy/graphql/v2` > the graphene part of the legacy schema (`api/legacy/graphql/schema.graphql`). A type a higher source defines replaces the lower definition whole, and a root field a higher source defines wins; distinct root fields are combined. The graphene (v1) fields are in it only so `relay-compiler` can compile the WebUI today; the Go server does not serve them. `.github/scripts/check-relay-compile.sh` copies it to `data/schema.graphql` of the WebUI checkout at the commit in `api/compat/webui-commit.txt` and runs the `relay-compiler` version of the WebUI's `pnpm-lock.yaml`. The check fails when a query, mutation or fragment of the WebUI does not compile against the schema. It does not use `--validate`: the WebUI's generated files differ whenever the backend adds a field, which breaks no query. To move the WebUI forward, change the commit in `webui-commit.txt`.

## Schema PR of an entity

1. Add the new schema under `api/graphql/` and `api/openapi/`, with the standard operation names and shapes. GraphQL type names have no `V2` suffix.
2. Delete the legacy files of the entity.
3. Point the legacy references that remain to the new types.
4. Add an allowlist entry for each old status value and deprecated field the new schema leaves out, with its WebUI issue.
5. Run `go run ./tools/apischema check` and `go run ./tools/apischema compat`.

## Split rules

`split` assigns the GraphQL types as follows; `check` does not depend on them.

- An entity is an object type that implements `Node`.
- A type goes to the entity whose name its words spell, starting at any word: `CreateUsersV2Input` goes to `UserV2`. The longest name wins. A plural is the singular, case is ignored, and `V2` may be left out.
- A type that matches no entity goes to the entity that alone references it, once every referrer has an owner.
- A root field goes to the entity of its return type, else of the one entity among its argument types, else of the entity in its name.
- Scalars, directives, `schema`, federation names and what is left over go to `common.graphqls`. The root types are defined there; each entity adds its fields with `extend type Query`, `extend type Mutation`, `extend type Subscription`.

REST: an operation goes to the file of its first tag, and `v2/deployments/revision-presets` is `deployments-revision-presets.yaml`. A schema one tag reaches is in that tag's file, and one that two or more reach is in `components/`. `$ref` values stay `#/components/schemas/<Name>`. Keys are written sorted.

`split` re-merges what it wrote and fails when the result differs from the snapshot.
