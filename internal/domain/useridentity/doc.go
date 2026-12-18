// Package useridentity holds the types and the pure rules that tell which user an external
// account is (BEP-1101): the identity a login method plugin verified, the policy of the
// instance, the four provisioning policies, the role cap, the link exclusion and the plan of the
// membership sync. The contract of the operations is Resolver. It does not open a transaction or
// run SQL.
//
// The login flow calls Resolver with the verified identity and the instance. A rejection is one
// of four errors: ErrDenied and ErrConflict answer a 401 (the same answer as an unknown user),
// ErrApprovalPending and ErrInactive a 403. ErrConflict is recorded as `failed_rejected_by_conflict`,
// ErrDenied as `failed_rejected_by_policy` and ErrInactive as `failed_user_inactive` in the login history.
package useridentity
