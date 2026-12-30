package gatewayauth

import "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"

// Deletion is the request that deletes the settings of one Gateway.
type Deletion struct {
	// Gateway is the name of the Gateway in the kernel namespace.
	Gateway string
	// PublicFrontends are the frontends whose routes may stay, as those of the public group whose
	// ingress gateway uses the Gateway now and whose previous address is not of authenticated use.
	// Any other route of the Gateway stops the deletion.
	PublicFrontends []ingressfrontend.FrontendID
}

// Route is a route that sends requests through a Gateway.
type Route struct {
	// Name is the name of the HTTPRoute in the kernel namespace.
	Name string
	// Frontend is the ingress frontend of a route Backend.AI made, nil for any other route.
	Frontend *ingressfrontend.FrontendID
}

// Removal is the result of a deletion.
type Removal struct {
	// Kept are the routes that stopped the deletion, in the order of their names.
	Kept []Route
	// Foreign are the kinds of the policies of the name of the settings that Backend.AI did not
	// make, which are left.
	Foreign []string
}

// Deleted reports whether the Gateway has no settings of Backend.AI left.
func (r Removal) Deleted() bool { return len(r.Kept) == 0 }
