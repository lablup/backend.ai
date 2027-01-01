package session

import (
	"slices"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/container"
)

// AppProtocol is the protocol an app of a session is reached with.
type AppProtocol = container.AppProtocol

// The protocols of an app.
const (
	AppHTTP = container.AppHTTP
	AppTCP  = container.AppTCP
)

// App is an app of the main kernel of a session and the port it listens on.
type App = container.App

// The built-in terminal every kernel runs.
const (
	terminalAppName = "ttyd"
	terminalAppPort = 7681
)

// ImageApp is the app of a service port an image declares: http and preopen are HTTP apps,
// and tcp, vnc and rdp are TCP apps.
func ImageApp(name, serviceProtocol string, port int32) App {
	protocol := AppTCP
	if serviceProtocol == "http" || serviceProtocol == "preopen" {
		protocol = AppHTTP
	}
	return App{Name: name, Protocol: protocol, Port: port}
}

// Apps returns the apps a new session keeps: the built-in terminal, an HTTP app named by its
// number for each preopen port of the main kernel group, and the apps of its image. Of one
// name the first of this order is kept.
func Apps(preopenPorts []int32, imageApps []App) []App {
	out := []App{{Name: terminalAppName, Protocol: AppHTTP, Port: terminalAppPort}}
	for _, p := range preopenPorts {
		out = append(out, App{Name: strconv.Itoa(int(p)), Protocol: AppHTTP, Port: p})
	}
	out = append(out, imageApps...)
	names := make(map[string]struct{}, len(out))
	return slices.DeleteFunc(out, func(a App) bool {
		_, dup := names[a.Name]
		names[a.Name] = struct{}{}
		return dup
	})
}

// MainGroup returns the kernel group of the plan with the role main.
func (p Plan) MainGroup() PlannedGroup {
	for _, g := range p.Groups {
		if g.Role == MainRole {
			return g
		}
	}
	return PlannedGroup{}
}
