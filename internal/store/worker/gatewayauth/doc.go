// Package workergatewayauth is the store of the ext_authz settings of the Gateways (BEP-1092):
// where the worker wrote them, their state and the component tokens of the ingresses.
//
//   - Targets returns every authenticated ingress that is a Gateway with what is saved of that
//     Gateway.
//   - IssueToken saves the hash of a new token and records it as the one of the Gateway, before
//     the cluster is written. It and SetState write only while the ingress is an authenticated
//     one of that Gateway.
//   - SetState saves a state over the record that was read. A record of another ingress is taken
//     over with no token.
//   - MarkUnused, Unused, SetUnusedReason and Forget handle the records of the Gateways no
//     authenticated ingress uses.
//   - DeleteOldTokens deletes the tokens no Gateway sends any more.
package workergatewayauth
