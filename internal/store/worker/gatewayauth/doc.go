// Package workergatewayauth is the store of the ext_authz settings of the Gateways (BEP-1092):
// where the worker wrote them, their state and the component tokens of the ingress gateways.
//
//   - Targets returns every authenticated ingress gateway that is a Gateway with what is saved of that
//     Gateway.
//   - IssueToken saves the hash of a new token and records it as the one of the Gateway, before
//     the cluster is written. It and SetState write only while the ingress gateway is an authenticated
//     one of that Gateway.
//   - SetState saves a state over the record that was read and reports whether the record has that
//     state afterwards. A record of another ingress gateway is taken over with no token.
//   - MarkUnused, Unused, SetUnusedReason and Forget handle the records of the Gateways no
//     authenticated ingress gateway uses.
//   - PublicFrontends and Deletable are read right before the settings of an unused Gateway are
//     deleted.
//   - DeleteOldTokens deletes the tokens no Gateway sends any more. A Gateway that is not applied
//     may still send the token of the ingress gateway that left it, so while one of the execution
//     environment keeps failing, the deletion of the old tokens of that environment waits.
package workergatewayauth
