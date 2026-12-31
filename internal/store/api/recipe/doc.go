// Package recipestore is the store of the recipe entity that the API server uses. A method
// runs one operation as one transaction through internal/store/api/pipeline.
//
//   - Create is a row.Create spec: the recipe, its first revision as the current one, the run
//     configurations, the device supports, the references and the permission graph node, owned
//     and governed by the public scope, the project or the user. A public recipe needs the
//     global CREATE, another the CREATE in its scope. The project or the user has to be ready.
//     Create and AddRevision refuse a configuration that, laid over the common settings, asks a
//     required and enabled slot as 0 (recipe.RequiredSlotRefusal). A stored one is read and
//     deleted as before; a start and the suggestions refuse it.
//
//   - The stored settings and inputs hold no entity id: recipe_references holds those. The
//     images and virtual folders need the READ of the acting user, decided together, so a
//     missing one and an unreadable one are refused alike. Runtime variants, their presets,
//     device models and ingress gateway groups only have to exist.
//
//   - BulkGetRevisions reads revisions, current or not, each with its recipe, with the READ of
//     the recipe. It is what a workload that started from a recipe shows.
//     BulkGetRevisionsByConfiguration and BulkGetRevisionsByDeviceSupport read the revision of
//     a row under it the same way.
//
//   - AddRevision writes the revision after the highest number under the lock of the recipe and
//     makes it current, with the UPDATE of the recipe and the references of a create. A
//     configuration keeps the verified supports of the revision before as recipe.Inherited says.
//     It locks the verifiers and device models of those supports, the users before the recipe
//     (lockPrevious), before it reads them.
//
//   - ActivateRevision makes a saved revision current with the UPDATE of the recipe and checks
//     no setting. Both refuse a deleted recipe as a conflict.
//
//   - SearchRevisions reads the revisions of one recipe with its READ; a page takes the same
//     number of statements whatever its size. The default order is the highest number first.
//
//   - Update changes the name and the description of a recipe that is not deleted. SoftDelete
//     and Restore move its state; a restore needs a ready project or user and a free name,
//     and holds the row of the project or the user before that of the recipe.
//
//   - Purge deletes a deleted recipe with its revisions at once. The foreign keys of the
//     sessions and the revisions that started from it empty their references.
//
//   - VerifyDevice and UnverifyDevice need the UPDATE of the recipe and hold its row. They
//     change the support of a device of a configuration of the current revision and return it; a
//     generic configuration has one for a device once it was marked or unmarked.
//
//   - Get and BulkGet are one line each that calls internal/store/api/standard with
//     recipeRows. They read any number of recipes with the same number of statements.
//
//   - Suggest computes what a revision can start with, without reserving anything. It needs the
//     READ of the recipe and the CREATE of its kind in the project, or the UPDATE of the
//     deployment. Only resource groups the caller may read are told. A configuration is in
//     neither list for a group that does not allow its session type, where it has no image, or
//     where its slots or shared memory are ones no create takes, or where its GPU request does not
//     fit its device condition, or where the values of a deployment do not go
//     together as its create asks, or where a runtime variant preset cannot start
//     (createRefusal), or where a value the create needs is written by no setting and given by no
//     input (recipe.Merged.Unfillable); a deployment on a group that does not allow inference
//     sessions is InvalidInput. It reads with a number of statements that does not grow with the
//     resource groups or the configurations, one for each ingress gateway group they list.
//     The ingressFrontends of a session recipe are judged as the create judges them: the groups
//     (session.FrontendNotAllowed), and the apps of the main kernel group with the image of the
//     resource group (session.PlanFrontends).
//     The ingressFrontends of a deployment recipe are judged as the create judges them
//     (deployment.ListedFrontends), save the ports of a model deployment that are not known.
//     With no list of the recipe or the request, a configuration whose first port is HTTP or preopen, or comes from the model folder, also
//     needs the default authenticated group, allowed to the domain and the project.
//     The model definition of a model deployment is judged as its create serves it
//     (deployment.ServeModel): the default of the runtime variant with the one of the recipe.
//     Not judged, so a start of a suggestion may be refused: the model definition of a runtime
//     variant that reads the configuration files of the model folder, an environ key no kernel
//     takes where no model definition is judged, and the tier, sudo, uid and pending limits of a
//     resource policy.
//
//   - Start settles what a workload of any kind starts with from a recipe (recipe.Settle), from
//     the suggestions of the revision with the request written over its configurations. It reads
//     the primary, writes nothing and reads for the owner of the workload. The create of the
//     workload keeps the revision it settled, and holds the recipe and checks it again. A
//     configuration the request cannot be merged with is left out with the reason, and only a
//     named one is merged. A read that fails, of the recipe too, is recorded by a write that
//     writes nothing: `denied` for a refusal, else the failure. The caller of the add
//     of a revision gives what it is recorded as (StartInput.Record). A deployment recipe on a
//     deployment a model deployment owns is a conflict, as the add of a revision with no model is.
//
//   - GlobalSearch, ScopedSearch, MySearch and PublicSearch select the ids of a page under the
//     condition of their scope and read the recipes of the page as BulkGet does, so the count,
//     the page and the items hold readable recipes only. A scoped search needs the READ in every
//     project and user; a public one in the public scope. Deleted recipes are left out unless
//     the filter names the state.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package recipestore
