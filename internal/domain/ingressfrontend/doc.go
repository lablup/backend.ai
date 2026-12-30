// Package ingressfrontend holds the types of the ingress backends and ingress frontends of a
// session or a deployment, the format rules of the name and port of an address, and the reads and
// the writes of the frontends (BEP-1092).
//
// The package also holds the rules that judge an app request of an authenticated group.
// ParseAppHost reads the address of the request. ParseAuthorization and AccessCredential.Allows
// judge an access token. A request no token allows is judged by the app cookie: SplitAppCookies
// reads it and takes the cookies of the login off the request of the app, and
// AppAddress.AllowsSource refuses a request of another origin. OpenAppOperation is the permission
// the user of a personal token or of an app cookie needs: the UPDATE of the ingress.
//
// A page no credential allows goes to the login check. LoginCheck is its address, IsReturnPath
// keeps the path to return to on the app address, and AccessLogin is the row of the one-time code
// (AccessLoginOperation). The callback takes the code once (CodeExchange) and sends the browser to
// AppAddress.ReturnAddress.
package ingressfrontend
