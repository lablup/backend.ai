---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-27
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Recipes

## Goals

Let every workload start from a recipe, and suggest, with a reason, which of the settings that a recipe holds per device model can be used now.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Recipe | Does not exist yet. Deployment presets, model cards and session templates are separate (`api/graphql/`) | A project and a user save and read recipes of sessions, deployments and model deployments | BAI-2020 |
| Run configuration per device | Does not exist yet. A preset has no device information (`api/graphql/deployment_revision_preset.graphqls`) | One recipe has different settings for H100 and A100 | BAI-2024 |
| Suggestion | Does not exist yet. `availablePresets` only filters by minimum resources (`api/graphql/model_card.graphqls`) | The configurations that can start in a project are returned in order, with a reason | BAI-2019, BAI-2024 |
| Start from a recipe | Partly. A template fills empty values of a session, and a preset those of a model deployment (`api/graphql/session.graphqls`) | A session and a model deployment start with only a project, a recipe and a name | (no issue yet) |

## Non-goals

- Moving and removing the deployment presets, model cards and session templates: covered by a later BEP.
- Export and import of recipes and artifacts as files: covered by the BEP on importing artifacts.
- A recipe of several deployments: covered by the later BEP on deployment group templates.
- Secret inputs: covered by a later BEP that stores the secrets of a workload encrypted.
- Automatic verification, and forbidding unverified configurations: added when needed.
- Estimating the GPU memory a model needs: covered by the model deployment estimate API.
- Setting the default resource group of a project: covered by a later BEP.

## Design

### Structure of a recipe

A value that is the same on every device goes in the common settings, one that differs per user in an input, and one that differs per device in a run configuration.

![Structure of a recipe](BEP-1106/structure.svg)

A recipe is an entity of the catalog group, and its revisions, run configurations and device supports are fields of the recipe. A run configuration overrides the common settings once, and a recipe does not inherit from another recipe.

| Data | Values | Rule |
|---|---|---|
| Recipe (`recipes`) | Name, kind, scope, description, status, current revision | The kind is session, deployment or model deployment. The scope is public, project or user. Neither can be changed |
| Revision (`recipe_revisions`) | Number, common settings, inputs, model information | Saved settings cannot be changed. An earlier revision can be made current again |
| Run configuration (`recipe_configurations`) | Name, order, overriding settings, device condition | 1 to 20 per revision. The name and the order are unique in the revision |
| Device support (`recipe_device_supports`) | Revision, run configuration, device model, status, reason, the user who marked it and when | One per configuration and device model |

| Value | Rule |
|---|---|
| Settings | The fields of the create input of the kind (`createSession`, `createDeployment`, `createModelDeployment`). A save checks only the values it has. A missing required value is checked at the start |
| Values not allowed | Values that differ per run (name, project, owner, resource group, designated agents, device model, dependencies, network, session group, the name, port and `portEnforcement` of an address), values that open the workload to the outside (`callbackUrl`), and references to other templates. Writing one returns 400 |
| Addresses | A list of ingress gateway groups per port of a deployment or per app of a session. When absent the default of the create input applies, and an empty list gives no address (BEP-1092) |
| Runtime variant | Only in the common settings. The image can differ per configuration |
| Input | Name, type (text, number, boolean, choice, vfolder), whether it is required, default, target |
| Target | One of an environment variable, the vfolder of a mount, and an option of the runtime variant. There is no substitution syntax inside a setting |
| vfolder | Referred to only as the default of an input. A public recipe cannot have this default |

Rejected: only adding a device field to the deployment preset. Sessions could not use it, and the presets of one model would stay separate per device.

### Run configurations per device

H100 and A100 both have 80 GiB of memory, but vLLM runs an FP8 model in FP8 on H100, while on A100 it keeps only the weights in FP8 and computes in 16 bits, so the settings that fit differ.

![Example recipe](BEP-1106/example.svg)

Run configurations are split only when the settings differ, and the verification status is recorded per device.

| Device condition and status | Rule |
|---|---|
| Named | Lists one or more device models (BEP-1105) |
| Generic | Sets the minimum memory of one device. Not used for a device that another configuration names |
| CPU | A configuration that requests no GPU. Its status is kept in one support without a device model. Returns 400 when the settings and the device condition disagree on whether GPUs are requested |
| Verified, unverified | A user who can edit the recipe marks it verified. Until then it is unverified, and can still be used. Marking does not make a new revision |
| Unsupported | Recorded once in the revision, without a run configuration. A reason is required. The device is excluded from every configuration of the revision. Returns 400 when a configuration names the same device |
| Several kernel groups | All kernel groups that request GPUs get the same device model |
| New revision | Compared with the configuration of the same name in the revision with the previous number. A name that was not there is unverified. A change of the common settings or the inputs makes every configuration unverified |

![Revisions and the verification status](BEP-1106/revision.svg)

As in the figure, a later edit of the example recipe adds a revision, only the configurations whose settings changed become unverified, and workloads that already started keep the settings they copied.

Rejected: a separate recipe per device. One model would have as many recipes as devices, and a user would have to know the device before choosing.

Rejected: writing the device name as text. A renamed or merged device model would break saved recipes.

Rejected: only a memory condition. It does not tell H100 from A100, and would suggest settings that do not fit A100.

### Suggestion and start

The server matches the devices a project can use with the run configurations of the recipe, and suggests the combinations that can start, in order and with a reason. Below are the suggestions for starting 2 replicas from revision 3 of the example recipe.

![Example of the suggestions](BEP-1106/suggest.svg)

| Order of the suggestions | Compared value |
|---|---|
| 1. Verification | Verified before unverified. This is why A100, which waits, comes before L40S, which starts now |
| 2. Start time | Combinations that can place every replica now come first. The same calculation as the placement (`computeSchedule`) |
| 3. Order in the recipe | The order of the run configurations |
| 4. Resource group | The default resource group of the project first, then by the name of the resource group and of the device model |

A value is taken from the first place that has it, in the order request, user input, run configuration, default of the input, common settings and session defaults (BEP-1098), and the example below picks the first suggestion and enters a model folder and a maximum length.

![Order in which a value is decided](BEP-1106/values.svg)

```graphql
recipeSuggestions(recipeId, revisionId, projectId | deploymentId, replicas)
  # per combination: resource group, configuration, device model, status, starts now, reason, inputs to choose

createModelDeployment(input: {
  projectId, name, resourceGroupId
  recipe: { recipeId, revisionId, configurationId, deviceModelId, inputs }
})
```

| Rule at the start | Content |
|---|---|
| Chosen combination | The server does not change it to another one. An empty revision means the current revision, and other empty values take the first suggestion that matches the given ones. Returns 400 with the reason when none matches |
| Excluded | Unsupported devices, no device, devices without a model (BEP-1105), requests larger than a whole node or than the limit itself, images that cannot be used. A lack of free GPUs or of the remaining limit is shown as waiting, not excluded. A model deployment configuration whose model definition the create rejects is neither suggested nor excluded. The model definition of a runtime variant that reads the configuration files of the model folder is not judged |
| Inputs to choose | A combination with a required input without a value, an optional input without a value that alone fills a value the create needs, or a default vfolder without READ is not excluded and shows what to choose |
| Unit of merging | Environment variables merge per name and mounts per target path. Any other list, addresses included, is replaced as a whole |
| Values kept in the workload | The final values, the revision, the run configuration, and the names of the fields the user changed |
| Adding a revision | Adding a revision to a deployment or a model deployment takes `recipe` too. The combinations are limited to its resource group, and values of the deployment itself, such as replicas, strategy, tags and addresses, are not applied |
| Values that cannot be sent together | A session template, a deployment preset, or a recipe of another kind. Returns 400 |

Rejected: choosing the best combination again on the server at the start. The device and the settings would differ from what the user confirmed.

### Permissions and references

`recipe` is a new permission type with all five bits, and the fields of a recipe are decided by the bits of the recipe. A recipe gives no permission on its images and vfolders, and both a save and a start are decided by the permissions of the user who sends the request.

| Read or change | Decided by |
|---|---|
| Reading a public recipe | Any authenticated user. `recipe` READ of the public scope |
| Creating, editing and verifying a public recipe | superadmin |
| Project and user recipes | The `recipe` bits of the scope. Verifying needs UPDATE. READ also shows environment variables and startup scripts |
| Save | READ on the images and vfolders it refers to |
| Suggestion | READ on the recipe, and in the project CREATE of `session` for a session recipe, or of `deployment` for a deployment or a model deployment recipe. For adding a revision, UPDATE on the deployment |
| Start | READ on the recipe, the existing permission of the create or add-revision request, and the permissions on the applied images and vfolders |

An entity that a recipe refers to can be purged, and a "deleted reference" stays so that the configuration does not start with another image.

| Deleted or merged | Change in the recipe |
|---|---|
| Image, runtime variant, option, ingress gateway group | Marked as a deleted reference. The configuration is left out of the suggestions and starting it returns 400. It can start when the request gives the value |
| vfolder | The default of the input is emptied |
| Purge of a device model | The supports of the device are deleted |
| Merge of device models | Changed to the remaining model. On a conflict the status of the remaining model is kept, and named wins over unsupported |
| Delete of a recipe | Suggestion, start and edit return 409. A name is unique in its scope among the recipes that are not deleted, and a restore with a name in use returns 409 |
| Purge of a recipe | The settings of the workloads stay, and only the reference is emptied |

Rejected: refusing the purge of a referenced entity with 409. One earlier revision, which cannot be edited, would block it forever.

## Impact

- API: the three create requests and the add-revision requests get `recipe`.
- API: `recipe` makes the resource group, the first revision and the model mount of an added revision optional.
- BEP-1098: a recipe comes right after the request in the order of the session defaults.
- BEP-1102: the permission type `recipe` is added.
- BEP-1104: deployment and model revisions get the device model and a reference to the recipe.
- BEP-1105: merging device models also moves the references of recipes.
- Architecture guide: recipes join the catalog figure, and the vfolder of an input joins the exceptions.

## Implementation Order

1. Recipes: the entity, revisions, run configurations, inputs and permissions reach the recipe goal
2. Device support: after step 2 of BEP-1105, reaches the goal of run configurations per device
3. Suggestion: after step 4 of BEP-1105, reaches the suggestion goal
4. Start from a recipe: `recipe` in the create and add-revision requests reaches the start goal
5. WebUI and CLI: the start screen and commands can choose a recipe, and direct settings stay

## References

- [Architecture guide](../docs/architecture/KNOWLEDGE.md): the catalog group and the direction of dependencies
- [BEP-1092](BEP-1092-v2-app-access.md): addresses and ingress gateway groups
- [BEP-1098](BEP-1098-v2-resource-policies.md): resource limits
- [BEP-1102](BEP-1102-v2-permission-model.md): permission types and fields
- [BEP-1104](BEP-1104-v2-deployment-layers.md): deployments and model deployments
- [BEP-1105](BEP-1105-v2-device-information.md): device models and placement
