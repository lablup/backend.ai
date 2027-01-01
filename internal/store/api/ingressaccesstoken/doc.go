// Package ingressaccesstokenstore is the store of the access tokens and the access logins of the
// apps of the ingresses that the API server uses (BEP-1092). A token is a field of its ingress and is valid on each address
// of it: the row has no graph node, and every gate is decided on the ingress.
//
//   - IssueToken needs the UPDATE of the ingress. The answer is the only place the token text is;
//     the database holds the SHA-256 of its secret part. An ingress whose deletion is wanted and
//     one whose target is terminated or has a termination request are a conflict: the target and
//     the ingress rows are locked against a concurrent request. An ingress with no address takes
//     a token. The longest lifetime is the global value max_access_token_lifetime_days (BEP-1108)
//     read in the transaction of the issue; an issue without an expiry gets the shorter of it and
//     Options.DefaultTokenLifetime. The tokens of deployment groups are made by the worker and do
//     not expire.
//   - IssueMyToken is IssueToken for a token that records the acting user. A request that runs as
//     another user than its requester is refused.
//   - GetToken and SearchTokens need the READ of the ingress. Expired tokens are answered too.
//     They do not read the token hash.
//   - SearchTokensOfProject needs the READ of the project and answers the tokens of the ingresses
//     the project owns that the acting user may read. The READ of each ingress is a condition of
//     the statement, so it reads no ingress id first.
//   - PurgeToken needs the UPDATE of the ingress. A token a dependency of a deployment group
//     refers to is a conflict.
//   - LookupAppFrontend, LookupAppCredential and LookupAppLogin read, with no gate
//     (pipeline.ReadPublic), what judges an app request by the keys of the request, and
//     CheckOpenApp decides the UPDATE of the user of a personal token or of an app cookie on the
//     ingress. All read the primary, so a purge and a revoke apply to the next request.
//   - LookupAuthenticatedFrontend reads, with no gate, the frontend of the address of a login
//     check. CreateAccessLogin saves the hashes of the code and the state of that check with the
//     UPDATE of the ingress.
//   - LookupAppCode reads, with no gate, the login session of a code. ExchangeAppCode takes the
//     code once, with the UPDATE of the ingress: one statement checks it and replaces it with the
//     hash of the app cookie.
package ingressaccesstokenstore
