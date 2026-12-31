// Package sessiontemplatestore is the store of the session template entity that the API
// server uses. A method runs one operation as one transaction through
// internal/store/api/pipeline: the gate decides, the body reads, calls the rule functions of
// internal/domain/sessiontemplate and writes, and the audit record commits with it (a read has
// none).
//
//   - Create is a row.Create spec: the template row, its designated agents, its ingress frontends,
//     its kernel groups with the environment, the resource slots and the mounts of each, and the permission graph
//     node owned and governed by the user and by the project when it has one. The gate asks the
//     CREATE in the scope of the user (the acting user when the input names none) and of the
//     project, and the READ of each image, virtual folder, resource group and agent it names
//     (References).
//   - Get, BulkGet, Update, SoftDelete, Restore, their partial bulk forms and GlobalSearch are
//     one line each that calls internal/store/api/standard with sessionTemplateRows. A search
//     with no state condition returns the ready templates.
//   - ScopedSearch and MySearch read the templates of the domains, projects and users of the
//     scopes (a ScopeRequirement of the READ in each scope) and fill their children; MySearch is
//     the scope of the acting user. They return the ready templates unless the filter has a
//     condition on the state.
//   - Purge and PartialBulkPurge call standard.PurgeNow: a deleted template is deleted with
//     its kernel groups at once, and a ready one is a conflict. The template has no desired state.
//   - An update that gives kernel groups, agents or ingress frontends replaces them; null
//     ingress frontends make the template not specify them.
//   - Create and Update ask no permission of an ingress gateway group and only check that it
//     exists, as the save of a recipe does, and not the app: the session create checks both.
//     A deleted group leaves its item with no group.
//   - A kernel group that asks a required and enabled slot as 0 is InvalidInput in Create and
//     Update (resourceopts.RequiredSlotRefusal). A stored one is read, renamed and deleted as
//     before, and the session create refuses to start from it.
//   - Create and Restore hold the rows of the user and of the project to the end of the
//     transaction. Their soft delete waits for them, or they read the state it wrote.
//   - The rows are locked in the order domain, user, project, template. Only Create locks the
//     domain, which the foreign key of its insert holds.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package sessiontemplatestore
