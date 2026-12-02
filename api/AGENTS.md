# API definitions

## Layout

| Path | Content |
|---|---|
| `api/graphql/<entity>.graphqls`, `api/openapi/<tag>.yaml` | The schema sources. Each entity is written anew with the standard operation names and shapes. Empty until the first entity moves |
| `api/legacy/graphql/v2-schema.graphql`, `api/legacy/rest/openapi.json` | The snapshots. Do not edit them: they are the baseline of the WebUI compatibility check |
| `api/legacy/graphql/v2/<entity>.graphqls`, `common.graphqls` | The GraphQL snapshot split once by `apischema split`. The entity's schema PR deletes its file |
| `api/legacy/rest/v2/<tag>.yaml`, `components/<Schema>.yaml`, `root.yaml` | The `/v2` part of the REST snapshot split once. The entity's schema PR deletes its tag file and the schemas only that tag reached |

`api/legacy/appproxy/` and `api/legacy/graphql/{schema,supergraph,v2-public-schema}.graphql` are not split.

## Commands

```
go run ./tools/apischema split   # one-shot: snapshots -> api/legacy/graphql/v2, api/legacy/rest/v2
go run ./tools/apischema check   # validate the schemas merged from the sources and the legacy files; exit 1 on a problem
```

`check` runs in the CI `build` job. It parses and validates the GraphQL schema merged from `api/graphql` and `api/legacy/graphql/v2`, and checks that the OpenAPI merged from `api/openapi` and `api/legacy/rest/v2` has every `$ref` resolved. A name defined in two files is a problem, except:

- `Query`, `Mutation` and `Subscription` may be defined in both `api/graphql` and `api/legacy/graphql/v2/common.graphqls`, so that code generation on `api/graphql` alone has the base type. The fields are combined, and a field name on both sides is a problem. Do not declare `schema` in `api/graphql`: `common.graphqls` of the legacy files does.
- A scalar or directive defined on both sides must be identical.
- A component schema may be defined in both `api/openapi` and `api/legacy/rest/v2` when the two definitions are identical (compared as parsed values). A different definition is a problem. An operation (path and method) on both sides is a problem.

A root type left with no field in the merge is dropped from the merged schema. A federation stub (`extend type X` of a type no file defines) counts as the definition of `X`.

## Schema PR of an entity

1. Add the new schema under `api/graphql/` and `api/openapi/`, with the standard operation names and shapes. GraphQL type names have no `V2` suffix.
2. Delete the legacy files of the entity.
3. Point the legacy references that remain to the new types.
4. Add an allowlist entry for each old status value and deprecated field the new schema leaves out, with its WebUI issue.
5. Run `go run ./tools/apischema check`.

## Split rules

`split` assigns the GraphQL types as follows; `check` does not depend on them.

- An entity is an object type that implements `Node`.
- A type goes to the entity whose name its words spell, starting at any word: `CreateUsersV2Input` goes to `UserV2`. The longest name wins. A plural is the singular, case is ignored, and `V2` may be left out.
- A type that matches no entity goes to the entity that alone references it, once every referrer has an owner.
- A root field goes to the entity of its return type, else of the one entity among its argument types, else of the entity in its name.
- Scalars, directives, `schema`, federation names and what is left over go to `common.graphqls`. The root types are defined there; each entity adds its fields with `extend type Query`, `extend type Mutation`, `extend type Subscription`.

REST: an operation goes to the file of its first tag, and `v2/deployments/revision-presets` is `deployments-revision-presets.yaml`. A schema one tag reaches is in that tag's file, and one that two or more reach is in `components/`. `$ref` values stay `#/components/schemas/<Name>`. Keys are written sorted.

`split` re-merges what it wrote and fails when the result differs from the snapshot.
