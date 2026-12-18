// Package authproviderservice runs the connection test of the login method instances and
// makes the addresses an instance registers at the IdP. It is the service layer of the login
// method: the calls to a system outside the database. It imports internal/domain only, and
// reaches the database and the plugins of the kinds through the interfaces it defines.
//
//   - TestAuthProvider is the test operation. The store decides it (the audit entry is written
//     in that transaction), then the plugin of the kind connects after the transaction ends.
//     An unregistered kind and a configuration the plugin refuses are invalid input, a failed
//     check is bad gateway with no cause in the body, and the service sets the timeout.
//   - Addresses gives the callback and the back-channel logout of an instance.
package authproviderservice
