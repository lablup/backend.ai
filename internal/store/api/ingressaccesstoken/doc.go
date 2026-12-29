// Package ingressaccesstokenstore is the store of the access tokens of the ingress frontends
// that the API server uses (BEP-1092). A token is a field of its frontend: the row has no graph
// node, and every gate is decided on the session or the deployment of the frontend's backend.
//
//   - IssueToken needs the UPDATE of the target. The answer is the only place the token text is;
//     the database holds the SHA-256 of its secret part. A releasing frontend is a conflict: the
//     frontend row is locked against a concurrent release.
//   - GetToken and SearchTokens need the READ of the target. Expired tokens are answered too.
//     The token hash column is read by no query.
//   - PurgeToken needs the HARD_DELETE of the target. A token of a deployment group is a
//     conflict.
package ingressaccesstokenstore
