// Package loginhistorystore is the store of the login history that the API server uses. The
// rows are fields of their user and are only read here: the login and the revoke write them.
//
//   - ScopedSearch and MySearch read the history of users after the READ of each user, or the
//     global read of the history.
//   - GlobalSearch, GlobalCursorSearch and GlobalAggregate read every row after the global READ.
//   - The client address of a row is read through the masking policy of the history, else the
//     default policy, in the transaction of the read.
package loginhistorystore
