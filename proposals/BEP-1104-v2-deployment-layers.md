---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-22
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Deployment Layers

## Goals

A model deployment and a deployment group sit on top of a deployment that references no model, so models and non-model services are deployed with the same deployment features.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Generic deployment | Does not exist yet. A revision requires a runtime variant and model fields (`migrations/0051_deployments.sql`) | `createDeployment` with image, command, ports and health check and no model fields | (no issue yet) |
| Model deployment | Does not exist yet. The deployment plays both roles (`api/graphql/deployment_revision.graphqls`) | `createModelDeployment` creates a deployment with the same id and its revision | (no issue yet) |
| Deployment group | Does not exist yet (`api/graphql/`) | The group's web component calls the llm component with the address and access token in its environ, and terminating the group terminates every component | (no issue yet) |

## Non-goals

- Publishing model names, split ratios and model API keys: BEP-1053. The published target is the model deployment.
- Group templates and a template catalog: a follow-up BEP that stores the group's input.
- Behavior of deployment strategies (rolling, blue-green): follows BEP-1006 and BEP-1049.
- Metric collection and queries: BEP-1097.

## Design

### Deployment

![Deployment layers](BEP-1104/layers.svg)

A deployment is a long-running workload that references no model. Its revision holds image, resources, command, environ, mounts, ports, health check and metric endpoint, and the model vfolder is one mount. A deployment owned by a model deployment has `managed_by` set to `model_deployment`, and its revisions and deployment settings change only through the model deployment API (except for revision activation, see the write rule under permission and migration).

| Revision field | Meaning |
|---|---|
| `ports` | Ports and protocols the container accepts. For each replica an ingress backend uses the ports of that replica's revision, the first entry when `port` is left empty |
| `healthCheck` | Port, path, interval, failure count, initial delay, maximum wait, expected status code. Without it, the process running is the check |
| `metricsEndpoint` | Metric port and path. A collection target when set (BEP-1097) |
| `mounts` | vfolder, target path, permission, subpath |

| Deployment field | Change on an owned deployment |
|---|---|
| Revision, deployment strategy and settings, `deployingTimeoutSeconds`, `revisionHistoryLimit`, name | Model deployment API. The deployment API returns 409 (except for revision activation, see the write rule under permission and migration) |
| Replica count, auto scaling rules, tags, designated agents | Deployment API as before. `openToPublic` and `url` are read only and deprecated (BEP-1092) |
| Ingress, ingress frontends, access tokens | The ingress API and the permission on the ingress (BEP-1092). Purging a group-issued token is 409 |
| Ports to open | The input of an address is a list of ingress gateway groups with an optional name and port, and per port one ingress with a frontend per group is created, or none (BEP-1092). A model deployment leaves `port` of the backend empty by default, so it follows the first port of a new model revision. A port the active revision lacks is 400. A deployment whose revision has empty `ports` gets no ingress, and requesting an address is 400. Activating a revision without the port of an ingress frontend is 409, as is activating a revision with empty `ports` on a deployment with an ingress. An existing revision whose ports the worker has not filled yet is exempt, and the backend keeps its port |

Rejected: keep the model fields nullable on deployment revisions after model field removal. Generic deployment revisions keep empty fields, and runtime variant and preset value checks stay in the deployment.

### Model deployment

![How a model deployment creates deployment revisions](BEP-1104/model-deployment.svg)

A model deployment owns one deployment with the same id and creates one deployment revision per model revision, activating only the model revisions whose activation is requested. The fields are filled by applying, in order, the runtime variant's `default_model_definition`, the deployment preset's model definition, the file and the override, and preset values go to environ and command arguments. The current model revision follows the deployment's `currentRevisionId`, so rollback follows the deployment too.

| Model definition | Deployment revision |
|---|---|
| `models[].service.port` | `ports` |
| `models[].service.health_check` | Fields of the same name in `healthCheck`, from the first model |
| `models[].service.start_command`, `shell` | Command |
| `models[].service.pre_start_actions` | `bootstrapScript` |
| `models[].model_path` | Mount target path of the model vfolder |
| Metric port and path of the runtime variant (new fields) | `metricsEndpoint` |

| Item | Rule |
|---|---|
| Model revision | Image, resources, cluster, environ, extra mounts, model vfolder and its mount, runtime variant, preset values, model definition path and override, deployment preset. The preset's replica count, ingress gateway group, `revisionHistoryLimit` and strategy apply to the deployment at creation |
| Model definition file | Manager reads it through the storage proxy when it creates a deployment revision. 400 if the file named by `definitionPath` is missing, the file is malformed or the definition merged without a file has no port, 503 on storage proxy failure |
| Revision cleanup | When `revisionHistoryLimit` deletes a deployment revision, the model revision's reference becomes null |
| Termination | Terminating a model deployment terminates the deployment it owns |
| Purge | 409 unless the owned deployment is `terminated`. Deletes the rows of both tables and the permission graph node of the `deployment` |
| Model card deploy | `deployModelCardV2` of main is replaced by `createModelDeployment` with a model card as input |

Rejected: a model deployment owns several deployments per resource group with split ratios. Splitting and grouping several deployments overlap the model publishing of BEP-1053.

Rejected: accept direct changes to an owned deployment and override them at the next activation. Those adjustments disappear then, and views cannot tell which value is right.

### Deployment group

![Components and addresses of a group](BEP-1104/group.svg)

A deployment group holds the relations and order of the components (model deployments, deployments) that make up one service, and permission is decided per component. A component receives the ingress frontend address and access token of another component in its environ and calls it, so it works the same on bare-metal and Kubernetes. Creating a group creates the components in dependency order, and terminating it terminates them in reverse order.

| Item | Rule |
|---|---|
| Group | Name (unique in the project), desired state, state (`creating`, `ready`, `failed`, `terminating`, `terminated`), dependency wait time |
| Component | Name (lowercase letters, digits, `-`, unique in the group), kind, its create input, names of the components it depends on |
| Address passing | `BACKENDAI_COMPONENT_<name>_URL` and `_TOKEN` per dependency. The name is upper-cased and `-` becomes `_`. The values are an access token and the address of its ingress, the authenticated group first. The token is made on the ingress of the first port when it is issued (BEP-1092). The dependency must have an ingress frontend |
| Access token | Issued by the group on the ingress of the dependency, per dependency, with no expiry. The dependency row refers to the token it issued, and purging a token referred to is 409. Kept in an encrypted column of the group and added to environ when a session is created. Removing a component purges the tokens the group issued to it and the tokens issued with it as the target. To replace a token, remove the depending component from the group and add it again, which issues a new one. Tokens a user created are purged with UPDATE on the ingress |
| Order | Created after the dependency's replicas pass the health check and its address exists. Past the wait time during group creation (`creating`) the group is `failed`. The components already created stay, a `failed` group can only be terminated (component add and removal are 409), and terminating it terminates them in reverse order. A component added to a `ready` group that passes the wait time leaves the group `ready`, is alone marked failed and can be removed. A group becomes `ready` even when a component that passed once stops passing. A dependency cycle is 400 |
| External exposure | The input of a component takes only the ingress gateway groups of its addresses. For an HTTP app, only a component with an address on a group of purpose `public` is called without a token; an address on an authenticated group needs an access token or a login. The address of a TCP app is not checked for a token on any group (BEP-1092) |
| Component changes | Through each component's API. The group only adds and removes components. A component removed from the group is terminated. Terminating or purging a group's component through the component's API is 409, and only removal from the group or group termination terminates it. Purge through the component's API is allowed once the group is `terminated`. Removing a component that another depends on is 409. A component belongs to one group, and a deployment created outside the group is not added |

Rejected: the group also holds templates and variables. Template syntax, variable checks and versioning come into scope, and the template shape would be fixed before the group contract.

Rejected: call by a name that resolves only inside the group (`<component>.<group>`). On bare-metal each replica session has its own network, and no DNS resolves that name.

### Permission and migration

![Permission and migration](BEP-1104/permission.svg)

Permission is decided on the entity types `deployment` and `deployment_group`, and a group's components are judged by their own permission. A model deployment is a form of deployment, so the bits of the `deployment` of the same id decide it, and its roles, shares, labels and audit records are kept on `deployment` too. Every existing deployment becomes a model deployment with the same id.

| Target | Decision |
|---|---|
| Read and change of a model deployment | READ, UPDATE on that `deployment`. The deployment API and the model deployment API decide the same way |
| Create, terminate, purge of a model deployment | CREATE (project scope), SOFT_DELETE, HARD_DELETE on `deployment`. A create also needs CREATE on ingress in the project scope (also with no `ingressFrontends`; only an empty list is exempt). A termination or purge requested through the deployment API follows the write rule below |
| Search (`scopedDeployments`, `scopedModelDeployments`) | READ on `deployment`. The deployment search tells them apart with the `managedBy` filter |
| Group create | No component exists yet, so CREATE on `deployment_group`, CREATE on `deployment` and CREATE on ingress (also with no `ingressFrontends`; only a request with an empty list in every component is exempt) in the project scope |
| Group terminate | SOFT_DELETE on the group and SOFT_DELETE on each component |
| Component add to a group | UPDATE on the group, and CREATE on `deployment` and CREATE on ingress (also with no `ingressFrontends`; only an empty list is exempt) in the project scope |
| Component removal from a group | The component is terminated, so UPDATE on the group and SOFT_DELETE on the component |

| Migration target | Rule |
|---|---|
| Model fields | `model_vfolder_id`, `model_mount_*`, `model_definition_path`, `model_definition`, `model_definition_override`, `runtime_variant_id`, `revision_preset_id` and `deployment_revision_runtime_variant_preset_values` values are moved to the model revision by the SQL migration `0111_migrate_model_values.sql` of the upgrade. `0112_model_folder_mounts.sql` adds the model vfolder to the mounts of the deployment revision. `0120_drop_revision_model_columns.sql` drops the old table columns and the preset value table |
| Reads | The revision reads and filters of the deployment API have no model field. The model values are read through the model deployment API. |
| Writes | A create and a revision add of the deployment API take no model field, and a revision add is 409 for a deployment a model deployment owns. Revision activation on an owned deployment is also accepted by the deployment API and handled as a model deployment activation. Termination and purge of an owned deployment requested through the deployment API are handled as termination and purge of the model deployment (with SOFT_DELETE, HARD_DELETE on `deployment`). `0111` moves every existing model deployment (a deployment with a revision that has a model field) to a model deployment, so the deployment API migrates none. Other changes follow the "Change on an owned deployment" table above |
| Ports, health check, command | Filled from the override and the runtime variant defaults. For revisions with only a file, a worker task that fills the ports reads it through the storage proxy. The same task fills the start command of the model definition, the bootstrap script, the environ (preset values included) and the metrics address with the computation of a new model revision, so the revision runs as it ran on main. The stored startup command is cleared, because main did not run it for a model deployment, and a definition with no command runs the command of the image. `BACKEND_MODEL_PATH` is the `model_path` of the last model of the definition and `max_retries` 0 is 1. The stored mount destination of the model vfolder stays. A model definition this computation rejects gets the ports and the health check only, with no start command. Until then the existing ingress frontends and replicas stay and no new replica of that revision is made (and while it is the target, the replicas of the current revision are not stopped down to less than the replica count), and activating that revision (rollback) is allowed |
| Permission | `0114_model_deployments_as_deployments.sql` moves the roles, role presets, shares, labels and audit records of `model_deployment`, made by the earlier migrations, to the `deployment` of the same id and deletes that type. Roles and role presets merge the bits of the two types. The upgrade stops when one recipient has a share of one deployment as both types |
| API names | v2 types named like main's `ModelDeployment` and `ModelRevision` have the new shape and appear in the `apischema compat` report |

Rejected: keep `model_deployment` as a separate permission type. One deployment then has two permission nodes, roles and shares have to be kept the same on both, and the decision can differ by the API of the request.

Rejected: keep a group only as a relation of deployment. A group could not be shared or given roles on its own.

## Impact

- API: the model fields of a revision move to the model revision. v2 is unreleased, so this is not breaking.
- Runtime variant: metric port and path fields are added.
- Permission: the entity type `deployment_group` is added (BEP-1102).
- Permission: a role cannot be given on model deployments alone, and a role whose bits are merged may become wider.
- Glossary: the deployment definition is revised, and model deployment and deployment group are added.
- WebUI: v2 deployment views use the model deployment API.
- Operators: deployment tokens stay as access tokens and auto scaling rules stay; app addresses change.

## Implementation Order

1. Generic deployment: ports, health check, metric endpoint and `managed_by` resolve the generic deployment goal
2. Model deployment: the entity, model revisions and migration resolve the model deployment goal
3. WebUI and CLI: v2 deployment views and commands switch to the model deployment API
4. Model field removal: deprecated fields are deleted from the deployment API and tables
5. Deployment group: components, address passing, order and termination resolve the deployment group goal

## References

- [BEP-1006](BEP-1006-service-deployment-strategy.md): deployment strategies
- [BEP-1049](BEP-1049-deployment-strategy-handler.md): deployment strategy handler
- [BEP-1053](BEP-1053-router-frontend-mode.md): model publishing and model API keys
- [BEP-1092](BEP-1092-v2-app-access.md): ingress, addresses, access tokens
- [BEP-1097](BEP-1097-v2-metrics.md): metric endpoint and collection
- [BEP-1102](BEP-1102-v2-permission-model.md): entity types and fields with an owner
