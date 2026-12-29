// Package modelmigration migrates a model deployment that is not migrated: a deployment with no
// owner and no model deployment that has a revision with a model column (runtime variant, model
// folder or model definition) (BEP-1104). The API server and the worker both call it with the
// transaction of their operation. It checks no permission and records no audit entry.
//
// Migrate takes the id of the model deployment, which is the id of its deployment. It locks the
// deployment and writes, or does nothing when the deployment is not one to migrate:
//
//   - the model_deployments row, with the creation time of the deployment;
//   - the permission graph node of the model deployment, owned, shared and governed by the scopes
//     of the node of the deployment;
//   - a model revision for each revision, with its number, creation time and deployment revision,
//     its model columns, resources, extra mounts and preset values. The model definition is the
//     override of the revision, or the complete definition a revision of main stores, which
//     model_definition_resolved marks;
//   - managed_by of the deployment, `model_deployment`;
//   - every entity share of the deployment, whatever its status, addressed to the model
//     deployment instead. A share keeps its id and what it gives in the graph moves with it. The
//     shares are locked after the deployment and before the graph is read.
//
// It reads the database only, not the model definition files. It changes no other column of the
// deployment, its revisions, replicas, routes, rules or tokens, so the reconciler has nothing to
// deploy.
//
// The migration file `0111_migrate_model_values.sql` writes the same rows for every deployment
// that is left at the upgrade.
//
// The permissions of roles and role presets are copied by the migration file
// `0090_model_deployment_permissions.sql`, not here. It imports internal/domain/entity,
// internal/domain/errcode and internal/store/common/db; the permission graph is written through
// Graph, which *graph.Writer implements.
package modelmigration
