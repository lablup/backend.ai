package container

import ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"

// AppProtocol is the protocol an app is reached with.
type AppProtocol string

// The protocols of an app.
const (
	AppHTTP AppProtocol = "http"
	AppTCP  AppProtocol = "tcp"
)

// App is an app of a container and the port it listens on.
type App struct {
	Name     string
	Protocol AppProtocol
	Port     int32
	// GroupID is the ingress gateway group the create named for the app without an address;
	// nil when it named none, or after that group is purged.
	GroupID *ingressgatewaygroupentity.IngressGatewayGroupID
}
