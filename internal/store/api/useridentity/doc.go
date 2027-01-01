// Package useridentitystore is the store of the external identities of the users
// (`user_identities`, BEP-1101) that the login path uses before the requester is known. It
// implements useridentity.Resolver. A call runs as one transaction through pipeline.WriteAsLogin:
// the proof of the identity is the plugin's verification, so it makes no gate decision, and the
// pipeline records the audit entry of the creation of a user.
//
//   - Resolve finds the identity by (instance, issuer, subject) and never by the email. A
//     linked user must be ready and active (ErrDenied, ErrInactive). Without a link the policy
//     of the instance applies: deny rejects, reauth_link returns KindLinkRequired and writes
//     nothing, trusted_email_link links the user that has the verified email of the domain
//     list, create makes the user.
//   - A link excludes a superadmin and a user that has an identity of the instance already.
//   - A trusted_email_link locks the user row, then reads the email and the ownership of the email
//     again and decides (useridentity.EmailAccount.LinkByEmail). Ownership not verified with an
//     identity of any instance is ErrOwnershipUnverified and writes nothing. With no identity the
//     link removes the password and the TOTP key, deletes the SSH keys, revokes the login sessions and the CLI and personal tokens,
//     deletes the app access tokens and the login challenges of the user and sets the ownership
//     verified, in the same transaction.
//   - Create makes the user with userstore's CreateLoginUser (UserCreator), the same row, node,
//     roles and steps as the creation of an administrator, then the link and the audit entry
//     (the new user is both the requester and the user it acted as), in the same transaction. A
//     username or an email that belongs to a user is ErrConflict and creates nothing. The
//     advisory locks of the identity, the username and the email serialize concurrent first logins,
//     so the losing request reads the committed link and logs in as the same user. The role is
//     always a user. With RequireApproval the user is created inactive and the call returns ErrApprovalPending.
//   - A login of a user that waits for approval is ErrApprovalPending and a login of an inactive
//     user is ErrInactive, both a UserError with the user. The wait is inferred (GetAccount,
//     awaits_approval): the user was created by the first login of the instance and no write
//     changed it since. An administrator who edits another field of the user before approving it
//     makes the login ErrInactive.
//   - The link, the creation and each membership the sync added or removed have an audit entry
//     (the user is the requester and the user it acted as); a login that changed nothing has none.
//   - Link links an identity to the user that logged in again after reauth_link.
//   - The sync follows the group claim of the instance: it adds the memberships of the
//     projects the groups map to (`auth_provider_project_relations`; the general, ready
//     projects of the domain of the user) and marks them with the instance, and removes only the
//     memberships marked with the instance. A membership the user has by another means is not
//     marked and not removed. An instance with no group claim syncs nothing.
//   - A login replaces the refresh token of the identity, encrypted for its row, and clears the
//     count of the unavailable rechecks.
//
// It imports internal/domain and internal/store/common and internal/store/api/pipeline.
package useridentitystore
