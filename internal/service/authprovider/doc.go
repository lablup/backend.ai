// Package authproviderservice runs the connection test of the login method instances and reads
// the form of a kind for the addresses of an instance. It is the service layer of the login
// method. It imports internal/domain only, and reaches the database and the plugins of the kinds
// through the interfaces it defines.
//
//   - Tester is the connection test, a call to a system outside. The store decides it (the audit
//     entry is written in that transaction), then the plugin of the kind connects after the
//     transaction ends. An unregistered kind and a stored configuration the plugin rejects are a
//     conflict, a failed check is bad gateway with no cause in the body, and the service sets the
//     timeout.
//   - Addresser is what the store takes as the domain interface authprovider.Addresser. It
//     configures the plugin to learn whether the method is a redirect and receives a back-channel
//     logout, and authprovider.AddressesOf makes the addresses.
package authproviderservice
