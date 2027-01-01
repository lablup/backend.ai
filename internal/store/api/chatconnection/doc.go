// Package chatconnectionstore is the store of the chat connection that the API server uses
// (BEP-1109). A connection is a field of its user: the row has no graph node, and every gate is
// decided on the user. Beyond the gate, every operation reaches the connections of the acting
// user only, a superadmin and a monitor included, and refuses a request that acts as another
// user.
//
//   - Create is a pipeline.Writer that asks the update of the user (pipeline.OwnActor). The API
//     key is encrypted with the id of its row, which the store makes before the insert.
//   - Update and Purge ask the update of the user (pipeline.OwnActor). Both lock the user and
//     then the row. The address rule of an update is decided on the locked row.
//   - Get, BulkGet and MySearch read after the read of the user. The API key column is not
//     selected by any of them. The row of another user is answered as a row that does not exist.
//   - RevealAPIKey is a pipeline.Writer, so each call is recorded. It returns the key to the owner
//     signed in with a login session (pipeline.OwnActor, LoginSessionOnly, OwnRowsOnly). The row
//     of another user and an id of no row are the same Forbidden.
package chatconnectionstore
