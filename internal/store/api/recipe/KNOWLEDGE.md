---
name: store-recipe
type: design-rationale
description: "Locks of a recipe create, recipe scopes and references on purge, workload recipe columns"
scope: internal/store/api/recipe
keywords: [recipe, recipe_references, scope_type, workload_recipe]
sources:
  - internal/store/api/recipe/specs.go
  - internal/store/api/recipe/queries.sql
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# recipe store

The store of recipes and what a purge leaves of them. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A recipe create locks what it refers to

- A create of a project or a user recipe holds its creator `FOR KEY SHARE`, then reads the state of the project or the user `FOR SHARE` in a `row.Precondition`, so a soft delete of the scope and the create take turns. A recipe create locks the rows the revision names `FOR KEY SHARE`, table by table in the order of their ids (runtime variants, runtime variant presets, images, vfolders, device models), before it writes the rows that refer to them, and rejects a row that does not exist with the item that names it.

## A purge keeps the recipe columns that remain

- A recipe has the scope `public`, `project` or `user` (`scope_type`). The purge of a user deletes the recipes of the user scope; a public or project recipe the user made stays with no `creator_id` (`migrations/0101_recipes.sql`).
- A reference of a recipe does not reject a purge. The foreign keys of `recipe_references` are `ON DELETE SET NULL`, so deleting an image, runtime variant, preset or vfolder keeps the row and its kind and empties the reference, and `updated_at` and the device supports of the recipe stay. An empty reference is a deleted reference; for a vfolder it is an input with no default.
- A workload (`sessions`, `deployment_revisions`, `model_revisions`) stores the revision and the configuration of the recipe it started from and the names of the fields the user changed (`migrations/0104_workload_recipe.sql`).
- The two references are both set or both empty (`MATCH FULL`). A purge of the recipe empties the two references and keeps the names. The migration of a deployment to a model deployment copies the three; the session of a replica takes none.
