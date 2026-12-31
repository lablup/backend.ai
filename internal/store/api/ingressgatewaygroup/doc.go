// Package ingressgatewaygroupstore is the store of the ingress gateway group entity that the API server uses.
// A method runs one operation as one transaction through internal/store/api/pipeline. There is
// no service layer.
//
//   - Create is a row.Create spec: the row and the permission graph node created in the global
//     scope. The gate is the global CREATE.
//   - Get and BulkGet are one line each that calls internal/store/api/standard with groupRows.
//     The gate is the READ of the group, which a domain or a project holds through its relation
//     to the group.
//   - At most one group of each purpose is the default. A create or an update of a default takes
//     the advisory lock of the purpose before any row lock, clears the mark of the previous
//     default and writes in one transaction, so of two concurrent writes the later one stays the
//     default. An update locks the previous and the new default in the order of their ids.
//   - Update and Purge are one line each that calls internal/store/api/standard. The gate is the
//     UPDATE and the HARD_DELETE of the group. Both lock the row of the group (FOR UPDATE), so a
//     frontend, an ingress gateway or a preset item added meanwhile is seen or waits. A purge of
//     a group a deployment revision preset lists is a conflict.
//   - GlobalSearch is one line that calls internal/store/api/standard. The gate is the global
//     READ. SearchUsable searches the groups allowed to both a project and its domain, gated by
//     the READ of the project. A get reaches a group allowed to either, a wider set.
//   - SearchAllowed reads the groups linked to one domain or project itself, with
//     pipeline.ReadUnder: a parent in which the acting user lacks the READ of ingress gateway groups has
//     an empty page.
//   - SearchDomains and SearchProjects read the domains or the projects linked to one group, with
//     pipeline.ReadUnder in the global scope: a user without the global READ of domains or
//     projects has an empty page. The order is the id of the domain or project.
//   - LinkDomain, UnlinkDomain, LinkProject and UnlinkProject write the relation that lets a domain
//     or a project use a group. The gate is the global CREATE or SOFT_DELETE of ingress gateway groups,
//     not a permission on the ends. They lock the group (FOR NO KEY UPDATE), which a frontend
//     create or move holds FOR SHARE, and write nothing for a pair that is linked already.
//   - An update writes the state of the frontends it changes the address of, in the same
//     transaction.
package ingressgatewaygroupstore
