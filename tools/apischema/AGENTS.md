# apischema check rules

`apischema check` applies these rules to `api/graphql` and `api/openapi`. Legacy types are not checked, except a legacy argument that takes a new filter. The commands and file layout are in `api/AGENTS.md`.

## Filter check

- The filter rules of "Schema writing rules" in `api/AGENTS.md` apply to every `<X>Filter`, `Admin<X>Filter`, `Scoped<X>Filter` and `<Y>RelationFilter`, in GraphQL and REST.
- An argument of a field of a non-root type (a legacy field too) that takes an `Admin` or `Scoped` filter is a problem.

## GraphQL and REST pair check

A GraphQL input, object or enum and the REST schema of the same name must match. A type only one side defines is not compared.

- Fields match by name (`createdAt` and `created_at`; `AND`, `OR`, `NOT` stay as they are), type and format, and required (non-null with no default against `required`).
- The GraphQL default equals the REST `default` (`null` or no default against none, an enum value by its lower case).
- Enum values match, upper case against lower case. A REST `allOf` is compared as the merged fields.
- The GraphQL `fieldId` is the REST `id`.
- The GraphQL `entityId` is the REST `id` for a `Node` with no `fieldId`, no `entityType` and no `id` of its own, else `entity_id`. A filter takes the rule of its entity.
- `BigInt` is an `integer` of format `int64`. The `id` of a `Node` and the `purgedId` of an unlink payload have no REST field.
- A to-one reference to a `Node`, or to a catalog in `gqlShapes` (`MetricPreset`, `MetricPresetCategory`), is the object in GraphQL and `<x>_id` in REST. `<x>_type` goes beside it when the target is the abstract `Node`.
- A GraphQL id field beside the object (`<x>Id`, `<x>UserId`, or the name without `User`: `grantedBy` for `grantedByUser`) is then the only id.
- `<Entity>.<x>: <Entity>Revision!` with no id field beside it may be the revision object in REST: only where no REST API reads that revision by itself (`api/AGENTS.md`).
- A to-one reference is nullable in GraphQL; `check` rejects a non-null one, except a revision of the entity itself.
- A list of nodes is `<x>_ids` in REST, or the list of objects where the parent holds them (`RecipeRevision.configurations`). A GraphQL node list with the id list beside it has the id list only in REST.
- A list under a parent with no argument that the REST response of the parent does not hold, as its own path answers it, is listed with that path in `ownPathFields` (`ownpath.go`).

## Name check

- Scope input fields: a list of ids is `<kind>Ids` (REST `<kind>_ids`), a single id is `<kind>Id`.
- A cross-field validate rule (`required_without_all=A B`) names the Go field of each sibling; `check` rejects another name.
- The `admin` prefix marks the form without a scope of an operation that takes a scope (BEP-1086 operations): a search, an aggregate, and the create of an entity no scope owns. The create of an entity under a scope takes the owning scope as input.
- An operation that names its target by `id`, `ids` or `items` takes no prefix: the gate checks the permission.
- `check` accepts an `admin` `Query` field that answers `<X>Page`, `<X>Connection` or `<X>Aggregate`; a `Mutation` field starting `adminCreate`, `adminEnable` or `adminDisable`; a name ending `Preview`.
- It also accepts a field or operationId whose `scoped<X>` or plain `<x>` sibling exists, never a by-id verb (`adminPurgeX`), and an operationId starting `adminSearch`, `adminAggregate`, `adminCreate`, `adminPreview`, `adminEnable` or `adminDisable`.
- Every other `admin` name is a problem. `check` checks the name, not the input.
- The `readable` prefix (GraphQL `readable<X>`, REST `/<tag>/readable/search`, operationId `readableSearch<X>`) is a search with no parent scope that returns the rows the caller holds READ on.
- The READ of a `readable` search is checked on each row; a caller that may read none gets an empty page, not a 403.
