// Package loginstore is the store of the login of core (BEP-1101): what the login reads and writes
// before the requester is known, so it makes no gate decision and no audit entry. The login
// history rows are its record.
//
//   - Instances, InstanceBySlug and InstanceByID read the login method instances
//     (`auth_providers`); UserByName and UserByID read the facts of a user the login needs.
//   - IssueChallenge, PeekChallenge, ConsumeChallenge and ReissueChallenge keep the state between
//     two requests of a login (`login_challenges`). A challenge is found by the hash of its text
//     and the hash of the login-start cookie together, and ConsumeChallenge deletes it, so it is
//     used once.
//   - Complete ends a login in one transaction on the primary, with the user row locked: the new
//     password and the revoke of the other sessions, the sessions the user ended, the limit of
//     concurrent sessions, the session and the history row.
//   - RevokeSession is the logout. RecordHistory writes the history row of a failed login. The
//     client address of a history row goes through the masking policy of the history.
//
// A write runs through pipeline.WriteAsWorker: the request proves itself in the body (a verified
// credential or a challenge), as the pipeline allows for a request with no acting user.
package loginstore
