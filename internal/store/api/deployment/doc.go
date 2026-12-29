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
//     desired_state change and wake the reconciler after the commit. A repeated request
//     writes nothing.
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
//     model definition or preset value; its runtime_variant_id is NULL and it is answered with no
//     model mount. A request that names a model needs a runtime variant (or a preset) and a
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
//   - route_port is the port the route opens, one of the active revisions (the current and the
//     target one). A create or update that names another one, or opens a deployment whose
//     active revision has no port, is refused (deployment.CheckRouteRequest); an activation is
//     checked by deployment.Activation. A change of it or of
//     open_to_public sets route_changed_at.
//   - A revision's model definition override is the one of its preset with the one of the
//     request over it (deployment.MergeModelDefinitions).
//   - CreateModel makes a deployment a model deployment owns (managed_by `model_deployment`),
//     the model deployment of the same id with its own graph node, the first model revision and
//     the deployment revision made from it, in one transaction. It makes the deployment with
//     the checks and the writes of Create. The model revision keeps the values after the
//     revision preset filled them (the runtime variant, the preset values, the definition of the
//     preset and the request); the deployment
//     revision takes the ports, the health check, the command, the bootstrap script, the
//     environment, the metrics endpoint and the model folder mount of the merged model
//     definition (deployment.ServeModel) and keeps no model column. The caller reads the model
//     definition file of the model folder with no transaction open: ModelFileRequest decides the
//     permission of CreateModel and returns what to read, and CreateModel takes what was read.
//     AddModelRevision does the same after ModelRevisionFileRequest, and AddRevision after
//     RevisionFileRequest for a revision of an owned deployment.
//     The file goes between the definition of the preset and the one of the request, in the
//     deployment revision only. Its error answers the request when the runtime variant read in
//     the write reads the file, and a variant that does with no file read is a conflict.
//   - Create of a request that names a model is CreateModel that returns the deployment: the same
//     writes, the same gate and the same errors. No path writes a model column of
//     deployment_revisions.
//   - A read of a revision made from a model revision answers its runtime variant, model mount,
//     model definition override, revision preset and preset values, and a filter on them matches
//     those. A revision with no model revision answers its own columns.
//   - A model revision request takes no ports, health check or metrics endpoint, and no startup
//     command over the start command of its model definition (deployment.ServeModel).
//   - AddModelRevision writes a model revision and the deployment revision made from it as
//     AddRevision writes one, both numbered under the lock of the deployment.
//     ActivateModelRevision is ActivateRevision of the deployment revision of the model revision;
//     one whose deployment revision was removed is a conflict.
//   - UpdateModel, PartialBulkUpdateModel, TerminateModel and PartialBulkTerminateModel change
//     the deployment the model deployment owns, with the permissions of the model deployment.
//   - Purge deletes a terminated deployment of the deployment API as PurgeModel does, with the
//     HARD_DELETE of the deployment, which the gate decides by the model deployment for an owned
//     one. A model deployment that is not migrated is migrated first. A deployment of a group
//     that is not terminated is a conflict.
//   - PurgeModel deletes a terminated deployment with its model deployment, its session groups
//     and both graph nodes. A deployment that is not terminated is a conflict. A terminated
//     alert not sent yet at the purge goes out without the values of the deleted rows, such as
//     the deployment name.
//   - Through the deployment methods, a deployment a model deployment owns refuses an update of
//     its name, strategy, strategy settings, revision history limit and deploying timeout
//     (deployment.CheckOwnedUpdate) and a revision that names no model; a revision that names
//     one adds a model revision. Its activation and termination are the same as those of the
//     model deployment. A general deployment refuses a revision that names a model.
//   - A model deployment that is not migrated is a deployment with no owner that has a revision
//     with a model column (runtime variant, model folder or model definition). AddRevision of a
//     revision that names a model, ActivateRevision, Terminate, PartialBulkTerminate and Purge
//     migrate it first in their transaction (internal/store/common/modelmigration) and then run as for a
//     deployment a model deployment owns, so a failure leaves it as it was. The gate decides
//     before the migration, with the permissions of the deployment; the migration gives the
//     model deployment the same ones, and a role has the same bits of both (migration 0090). A
//     request the gate refuses migrates nothing. RevisionFileRequest asks for the model
//     definition file of such a deployment as for an owned one. Every other write and every read
//     leave it as it is until the worker job migrates it (internal/worker/modelmigration).
//   - GetModel, BulkGetModel, SearchModelRevisions and BulkGetModelRevision are the READ of
//     model deployments. The current model revision of a model deployment is the one the
//     current deployment revision of the primary replica group was made from.
//   - A search and an aggregate of model deployments are decided by the READ of model
//     deployments. A model deployment is in the domain, project or user scope of the deployment
//     of the same id (a user scope is the deployments the user owns). Its filter, order and
//     group fields are its own id and creation time, the columns of that deployment, and the
//     current model revision. A deployment with no model_deployments row is not listed.
//   - managed_by is written by CreateModel only and is read only. A scoped search
//     and aggregate show a deployment with no model_deployments row for the READ of deployments
//     and one with a row for the READ of model deployments in the scope. A global search and
//     aggregate check the global READ of deployments only and return both.
//   - An access token is "<row id>.<secret>"; the SHA-256 of the secret is the only value stored.
//   - A deployment group holds components, each with the id its deployment will have and the
//     settled values of its rows (deployment.DeploymentGroupSpec). CreateDeploymentGroup and
//     AddDeploymentGroupComponent run the checks of Create or CreateModel for each component and
//     write no deployment: the worker does. A component of the kind deployment names no model.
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
//     purge of it or of its model deployment are a conflict. A purge of an access token a group issued is
//     a conflict.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package deploymentstore
