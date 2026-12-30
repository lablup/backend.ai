# store/api/entitylabel: Guardrails

A label (`entity_labels`) is a dangling field of the entity it is attached to, not an entity. The reads take the entity type as an argument; there is no store per entity and no read of the labels of every entity.

| Part | Rule |
|---|---|
| `List` | The owners (`[]entity.RuntimeID`) are of one entity type; a list that mixes types or names no type is `InvalidInput` |
| `List` permission | `pipeline.ReadNested` with `entitylabel.ListOperation(type)`: the READ of each owner. An owner that is not allowed is in `Failed` with `Forbidden`; a label of a readable owner needs no decision of its own |
| `List` page | One statement (`search.Partitioned`) reads the page and the total of every owner; `Filter`, `Order`, `Page` and `Skip` apply to each owner on its own. An owner with no label has an empty page |
| Search of an entity by label | `search.Labels(type, filter)` in the condition of the entity store (`search/AGENTS.md`), not a call to this store |
| Index | Every read names the entity type and the owners, so `uq_entity_labels_key` (`entity_type, entity_id, key`) serves it. The orders by `created_at` and `value` have the indexes `(created_at, id)` and `(value, id)`; `key` is served by `(key, value)` |
| Index tests | `TestEveryOrderHasAnIndex` checks every order with `searchtest.CheckOrderIndexes`; `TestListLabelsUsesTheIndexes` checks the plan of the statements `List` runs for each order and for an offset |
| Call | `List(ctx, entitylabel.ListInput{Owners: ids, Filter: ..., Order: ..., Page: ...})` returns `query.Partial[entitylabel.Owner, entitylabel.List]` |
