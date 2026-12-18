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
//   - Create makes the user with userstore's CreateLoginUser (UserCreator), the same row, node,
//     roles and steps as the creation of an administrator, then the link and the audit entry
//     (the new user is both the requester and the user it acted as), in the same transaction. A
//     username or an email that belongs to a user is ErrConflict and creates nothing. The
//     advisory locks of the identity, the username and the email serialize concurrent first logins,
//     so the losing request reads the committed link and logs in as the same user. The role is
//     the template role under the role cap and is never a monitor or a superadmin. With
//     RequireApproval the user is created inactive and the call returns ErrApprovalPending.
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
