package kernelentrypoint

// The socket of the requests about apps. Its directory is of the user alone, and the root stage
// makes it under a directory only root writes.
const (
	SocketDir  = "/run/backend.ai-entrypoint"
	SocketPath = SocketDir + "/apps.sock"
)

// The requests on the socket, HTTP with JSON. A start takes a StartAppRequest, and every answer
// is a Result. {name} is the name of the app.
const (
	RouteListApps = "GET /v1/apps"
	RouteStartApp = "POST /v1/apps/{name}/start"
	RouteStopApp  = "POST /v1/apps/{name}/stop"
)

// MaxAppRequestBytes is the largest body of a start: the 64 KiB of names and values a session
// request holds, with room for the escapes of JSON.
const MaxAppRequestBytes = 1 << 20

// AppArgument is one option of the command of an app: the name alone, or followed by values.
type AppArgument struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// StartAppRequest is what a start of an app takes besides its name. The values may be secrets:
// the command reads this from its standard input, and nothing prints or logs them.
type StartAppRequest struct {
	Arguments []AppArgument     `json:"arguments,omitempty"`
	Environ   map[string]string `json:"environ,omitempty"`
}

// RunningApp is an app whose process the entrypoint started and that is running.
type RunningApp struct {
	Name  string `json:"name"`
	Ports []int  `json:"ports"`
}
