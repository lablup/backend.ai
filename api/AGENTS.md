# API definitions

## Layout

| Path | Content |
|---|---|
| `api/legacy/graphql/v2-schema.graphql` | Snapshot of the GraphQL schema the Go v2 server serves: the Python `v2` subgraph |
| `api/legacy/rest/openapi.json` | Snapshot of the REST contract. Only the `/v2` paths and the schemas they reach are split |
| `api/graphql/<entity>.graphqls` | The types of one entity, and its fields of `extend type Query`, `extend type Mutation`, `extend type Subscription` |
| `api/graphql/common.graphqls` | `schema`, directives, scalars, `Node`, federation types, the types no one entity owns, and the root fields no entity owns |
| `api/openapi/<tag>.yaml` | The `/v2` operations of one tag, and the schemas only that tag reaches. `v2/deployments/revision-presets` is `deployments-revision-presets.yaml` |
| `api/openapi/components/<Schema>.yaml` | A schema that two or more tags reach |
| `api/openapi/root.yaml` | `openapi`, `info`, `components.securitySchemes` |

`api/legacy/appproxy/` and `api/legacy/graphql/{schema,supergraph,v2-public-schema}.graphql` are not split.

## Commands

```
go run ./tools/apischema split   # snapshot -> api/graphql, api/openapi (rewrites both directories)
go run ./tools/apischema check   # merge the split files and compare with the snapshots; exit 1 on a difference
```

`check` runs in CI. It compares what the schema means, not the file text: the order of definitions, and of the fields of `Query`, `Mutation` and `Subscription`, does not show.

## GraphQL split rules

- An entity is an object type that implements `Node`.
- A type goes to the entity whose name its words spell, starting at any word: `CreateUsersV2Input` goes to `UserV2`. The longest name wins. A plural is the singular, case is ignored, and `V2` may be left out.
- A type that matches no entity goes to the entity that alone references it, once every referrer has an owner.
- A root field goes to the entity of its return type, else of the one entity among its argument types, else of the entity in its name.
- Scalars, directives, `schema`, federation names (`_Entity`, `join__Graph`) and what is left over go to `common.graphqls`.

## REST split rules

- An operation goes to the file of its first tag. A path that has operations of several tags is in each of their files.
- A schema reached by one tag is in that tag's file, and by two or more in `components/`. The `$ref` values stay `#/components/schemas/<Name>`.
- Keys are written sorted. The order of properties is not kept.
