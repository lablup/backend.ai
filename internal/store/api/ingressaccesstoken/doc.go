// Package ingressaccesstokenstore is the store of the access tokens of the ingresses that
// the API server uses (BEP-1092). A token is a field of its ingress and is valid on each address
// of it: the row has no graph node, and every gate but that of CheckOpenApp is decided on the
// session or the deployment of the ingress's backend.
//
//   - IssueToken needs the UPDATE of the target. The answer is the only place the token text is;
//     the database holds the SHA-256 of its secret part. A releasing frontend is a conflict: the
//     frontend row is locked against a concurrent release.
//   - GetToken and SearchTokens need the READ of the target. Expired tokens are answered too.
//     They do not read the token hash.
//   - PurgeToken needs the HARD_DELETE of the target. A token of a deployment group is a
//     conflict.
//   - LookupAppFrontend, LookupAppCredential and LookupAppLogin read, with no gate
//     (pipeline.ReadPublic), what judges an app request by the keys of the request, and
//     CheckOpenApp decides the UPDATE of the user of a personal token or of an app cookie on the
//     ingress. All read the primary, so a purge and a revoke apply to the next request.
package ingressaccesstokenstore
