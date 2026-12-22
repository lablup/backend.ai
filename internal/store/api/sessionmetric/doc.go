// Package sessionmetricstore is the store of a PromQL query of session metrics (BEP-1097) that the
// API server uses. It reads only: it decides the permission of a query and finds the data source
// the query runs on. A read records no audit entry.
//
//   - Authorize decides the READ of sessions the scope of the request needs
//     (internal/domain/sessionmetric) and resolves the data source in the transaction of the
//     decision. A session, deployment or agent scope takes the data source its nodes are linked
//     to, the default one for a node with none, and refuses two or more. The nodes of a session
//     and a deployment are those of every kernel they had, terminated ones included.
//   - Source reads the data source Authorize chose with its secret decrypted. It asks no gate:
//     Authorize decided the query.
//
// It imports internal/domain, internal/store/common and internal/store/api.
package sessionmetricstore
