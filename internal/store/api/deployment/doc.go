// Package deploymentstore is the store of the deployment entity that the API server uses. A
// method runs one operation as one transaction through internal/store/api/pipeline: the gate
// decides, the body reads, calls the rule functions of internal/domain/deployment and writes,
// and the audit record of the operation commits with it (a read has none).
//
//   - Get, BulkGet, Update, PartialBulkUpdate and GlobalSearch are one line each that calls
//     internal/store/api/standard with deploymentRows, the row interfaces of the table.
//   - deploymentRows implements standard.BulkRows, so BulkGet reads its rows and their current
//     revisions in one statement. modelRows implements it for BulkGetModel.
//   - deploymentRows implements standard.Filler, which sets the current revision of each
//     deployment of a search page.
//   - currentRevisionId is the current_revision_id of the primary replica group.
//   - Get and BulkGet read the primary.
//   - Terminate and PartialBulkTerminate are pipeline.Writer and pipeline.BulkWriter types that
//     write desired_state terminated (and force_requested_at for a forced request), record the
//     desired_state change and wake the reconciler after the commit. In the same transaction
//     the ingress frontends of the deployment become releasing and its ingresses are wanted
//     purged (ingressclaim.Writer.ReleaseTarget). A repeated request writes nothing but that,
//     for an address still held. The request and the removal of each ingress are in the history.
//   - Update is a row.Update spec with a guard that names a deployment whose termination is
//     requested a conflict. Sending replicaCount alone sets desired_replica_count to NULL, and a change
//     of the strategy or its settings is checked against the row in the same transaction.
//   - A request wakes the reconciler only when it changed a value the worker reads: Update and
//     PartialBulkUpdate compare the fields before and after, a link, a revision target, a
//     replica group weight and the desired replica count cleared by a rule purge count rows
//     written.
//   - A replica health state is the observed_state of the runtime_objects row whose
//     external_kind is health_check and target_type replica.
//   - ListSessions is a pipeline.ReadNestedSessions: one page of the sessions of the replicas,
//     after the READ of the deployment, with the READ of each session as a condition of the
//     statement.
//   - A revision names no model when the request gives no preset, runtime variant, model folder,
//     model definition or preset value; it has no model revision and it is answered with no model
//     mount. A request that names a model needs a runtime variant (or a preset) and a
//     model folder. The health check and the metrics endpoint name a port of the revision.
//   - A revision, of a deployment, a model deployment or a component of a deployment group,
//     converts its GPU input as the session create does: cuda.shares by the share memory of the
//     resource group into cuda.mem, and cuda.device into cuda_devices with cuda.mem 0. A request
//     that names a GPU takes no GPU slot of the preset. A model revision keeps its own
//     cuda_devices: the history limit removes the deployment revision made from it.
//   - A request needs the READ of the image of its revision: the one it names, else the one of
//     its preset. The store reads the preset images before the transaction, and a preset image
//     that differs in the write is a conflict. The file reads (ModelFileRequest and the others)
//     need the same READ.
//   - A revision that asks a required and enabled slot as 0 after the preset filled the slots is
//     InvalidInput (resourceopts.RequiredSlotRefusal), and so is an activation of a stored one
//     other than the served (current) one. A GPU of 0 that a converted request writes counts as
//     cuda.mem 0 (deployment.RequestedGPU).
//     The replica sessions of a revision that is deployed are not checked for it.
//   - A revision may name a device model, stored on both revision tables. It needs a GPU slot
//     above 0 or a device after the preset filled the slots, and the model exists, else InvalidInput. The
//     revision that becomes the target (the first one, an activation, an add with activate, a
//     component of a deployment group) is InvalidInput unless an agent of the resource group has
//     a device of the model, gone or not. An add with no activation asks no such record. No READ
//     of the model is asked. The replica sessions ask for the model of their revision.
//     The write locks the device model FOR KEY SHARE, a new group those of its components in
//     the order of their ids, so that a merge or a purge waits for it.
//   - A deployment, a model deployment and a revision settled from a recipe (the Started of the
//     input) keep its revision, run configuration and changed fields, a model revision and the
//     deployment revision made from it alike. The request needs the READ of the recipe and holds
//     its row, so that a deleted one is a conflict and a purged one not found.
//   - RoutePort is the port the route opens, one of the active revisions (the current and the
//     target one). A create or update that names another one, or opens a deployment whose
//     active revision has no port, is refused (deployment.CheckRouteRequest); an activation is
//     checked by deployment.Activation against the served revision.
//   - A deployment whose active revision has an HTTP or preopen route port, or names a runtime
//     variant and has no port yet, has one ingress frontend (BEP-1092) in the default ingress gateway
//     group of OpenToPublic: create, activation and add with activate make it, and an update
//     of OpenToPublic moves the same frontend to the other default group. The domain and the
//     project must both allow the group. A route port that is not HTTP makes none and cannot be
//     open to the public, and an update to it on a deployment with a frontend is InvalidInput.
//     An update that changes OpenToPublic or RoutePort on a deployment that does not have
//     exactly one frontend, the releasing ones left out, is a conflict.
//     An activation of a revision with no HTTP port for the frontend is a conflict while the
//     served revision has one, and removes the frontend when it has none (its tokens stay), so
//     that a rollout canceled back to it removes the frontend the rollout made. With no served
//     revision yet, it is a conflict while the deployment is open to the public or a replica
//     with traffic has an HTTP port. A deployment that has no frontend, a public one that main
//     left on a port that is not HTTP included, takes such a revision. While the deployment has
//     a releasing frontend, which holds its place until the worker removes it, an activation that
//     needs a frontend is a conflict, and the releasing one does not open the deployment to the
//     checks of an activation.
//   - A create with a list of ingress frontends (deployment.CreateInput.Frontends) makes those
//     in the transaction of the create, none for an empty list, and reads neither OpenToPublic,
//     the list of the preset nor RoutePort. Each target port is
//     an HTTP or preopen port of the first revision. The frontends are claimed in the order of
//     their group ids, in a group the strict ports before the preferred ones
//     (ingressclaim.Writer.Create), after the lock of the project, and a refusal
//     names the place of its item in the list (`ingress_frontends[1].subdomain`).
//   - A create with no list and a list of its recipe (deployment.CreateInput.RecipeFrontends)
//     makes that one, as the list of a preset below; a refusal names `recipe`.
//   - A create with no list and no OpenToPublic makes the frontends the revision preset lists,
//     none for an empty list. A preset that specifies none leaves it to the default above. An
//     item with no target port is on RoutePort, else on the first port of each revision, and is
//     left out when that port is not HTTP. A group the domain and the project do not both allow,
//     a listed port that is not an HTTP port of the revision and two items on one port and
//     group refuse the create, naming `initial_revision.revision_preset_id`. The list applies at
//     the create: a later activation of a deployment with no frontend makes one in the default
//     authenticated group.
//   - A write that takes values from a revision preset holds its row FOR SHARE, so that the
//     row and its lists are of one write of the preset. It takes it before any group lock.
//   - UpdateGroupWeight makes the ingress frontends of the deployment pending when it changes a
//     weight (ingressclaim.Writer.Pend), in the same transaction and after the writes of the groups.
//   - The OpenToPublic, RoutePort and URL a deployment is read with come from its ingress gateway
//     frontends (ingressfrontend.PublicAddressOf), with one statement for all the deployments of
//     an answer. The reader needs no permission on a frontend. The openToPublic and url filters
//     hold on the frontends too (openToPublicCond, urlCond); url matches any address, not the one
//     a deployment shows. OpenToPublic counts an open previous public address too. An activation
//     and an update check and write the frontend from its current group alone
//     (ingressfrontend.InPublicGroup) and the same port, so that a deployment with no frontend is
//     private with no chosen port to them. A
//     create takes its input, and an update wakes the worker by the route the frontends say.
//   - A revision's model definition override is the one of its preset with the one of the
//     request over it (deployment.MergeModelDefinitions).
//   - CreateModel makes a deployment a model deployment owns (managed_by `model_deployment`),
//     the model deployment of the same id with no graph node of its own, the first model revision and
//     the deployment revision made from it, in one transaction. It makes the deployment with
//     the checks and the writes of Create. The model revision keeps the values after the
//     revision preset filled them (the runtime variant, the preset values, the definition of the
//     preset and the request); the deployment
//     revision takes the ports, the health check, the command, the bootstrap script, the
//     environment, the metrics endpoint and the model folder mount of the merged model
//     definition (deployment.ServeModel) and keeps no model value. The caller reads the model
//     definition file of the model folder with no transaction open: ModelFileRequest decides the
//     permission of CreateModel and returns what to read, and CreateModel takes what was read.
//     AddModelRevision does the same after ModelRevisionFileRequest.
//     The file goes between the definition of the preset and the one of the request, in the
//     deployment revision only. Its error answers the request when the runtime variant read in
//     the write reads the file, and a variant that does with no file read is a conflict.
//   - Create and AddRevision refuse a request that names a model (InvalidInput): the deployment
//     API has no model field.
//   - A revision read of the deployment API answers no model value and its filter has none: the
//     model deployment API answers those of a model revision.
//   - A model revision request takes no ports, health check or metrics endpoint, and no startup
//     command over the start command of its model definition (deployment.ServeModel).
//   - AddModelRevision writes a model revision and the deployment revision made from it as
//     AddRevision writes one, both numbered under the lock of the deployment.
//     ActivateModelRevision is ActivateRevision of the deployment revision of the model revision;
//     one whose deployment revision was removed is a conflict.
//   - UpdateModel, PartialBulkUpdateModel, TerminateModel and PartialBulkTerminateModel change
//     the deployment the model deployment owns, with the permissions of that deployment.
//   - Purge deletes a terminated deployment of the deployment API as PurgeModel does, with the
//     HARD_DELETE of the deployment. A deployment of a group that is not terminated and one with
//     an ingress are a conflict: the worker removes an ingress once it has closed its address,
//     and one no release was asked for takes another termination request.
//   - PurgeModel deletes a terminated deployment with its model deployment, its session groups
//     and their graph nodes. A deployment that is not terminated is a conflict. A terminated
//     alert not sent yet at the purge goes out without the values of the deleted rows, such as
//     the deployment name.
//   - Through the deployment methods, a deployment a model deployment owns refuses an update of
//     its name, strategy, strategy settings, revision history limit and deploying timeout
//     (deployment.CheckOwnedUpdate) and every new revision: AddModelRevision adds one. Its
//     activation and termination are the same as those of the model deployment.
//   - GetModel, BulkGetModel, SearchModelRevisions and BulkGetModelRevision are the READ of
//     the deployment of the same id. The current model revision of a model deployment is the one the
//     current deployment revision of the primary replica group was made from.
//   - A search and an aggregate of model deployments are decided by the READ of deployments.
//     A model deployment is in the domain, project or user scope of the deployment
//     of the same id (a user scope is the deployments the user owns). Its filter, order and
//     group fields are its own id and creation time, the columns of that deployment, and the
//     current model revision. A deployment with no model_deployments row is not listed.
//   - managed_by is written by CreateModel only and is read only. A scoped search
//     and aggregate show every deployment of a scope with the READ of deployments, owned or not.
//   - A deployment group holds components, each with the id its deployment will have and the
//     settled values of its rows (deployment.DeploymentGroupSpec). CreateDeploymentGroup and
//     AddDeploymentGroupComponent run the checks of Create or CreateModel for each component and
//     write no deployment: the worker does. A component of the kind deployment names no model.
//   - A component takes ingressFrontends, not openToPublic or routePort, and an item holds a
//     target port and an ingress gateway group, no name and no port of the address. Its spec
//     keeps the list: null when not specified, which is one frontend in the default
//     authenticated group on the first port, and empty for no frontend. A component with no
//     list is stored with the list of its revision preset, when the preset specifies one.
//     Each listed port is an HTTP or preopen port of the revision and each group, the default
//     one of an unspecified list included, one the domain and the project allow. A refusal of
//     the creation of a group names the component in the field path
//     (`components[1].ingress_frontends[0].target_port`).
//     DeploymentGroupFileRequests and
//     DeploymentGroupComponentFileRequest are ModelFileRequest for them. No read returns a spec
//     or a token.
//   - TerminateDeploymentGroup writes the desired_state of the group only; the worker ends the
//     components in order. It and RemoveDeploymentGroupComponent need a permission on the
//     components, so they read them before the write and are a conflict when they changed under
//     the lock of the group. PartialBulkTerminateDeploymentGroup runs one transaction per group,
//     as a bulk write takes no references.
//   - The dependencies of a group stay inside the group: the database does not check it. The
//     foreign key of a dependency is checked at the commit, so a removal reads the dependents.
//   - The lock order is the group row, then the project row.
//   - While a group is not terminated, a termination of the deployment of a component and a
//     purge of it or of its model deployment are a conflict. A purge of a group and a removal of a
//     component with no deployment delete the ingress access tokens of the dependencies first.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package deploymentstore
