package app

import (
	"os"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
)

// ttydName is the built-in terminal app.
const ttydName = "ttyd"

// ttydPing is the ping interval of the websocket of the terminal in seconds. ttyd hangs up 7
// seconds after it.
const ttydPing = "20"

// builtinApps are the apps whose binaries come with the entrypoint.
type builtinApps struct {
	dir  string // the directory of the binaries
	root string // the root directory of the shells, empty for /
	home string
}

// command takes no argument and no variable of the request, as main does for ttyd.
func (b builtinApps) command(spec appSpec, _ servicedef.Runner) (command, error) {
	if spec.name != ttydName {
		return command{}, ErrUnsupported
	}
	shell := "/bin/sh"
	for _, candidate := range []string{"/bin/zsh", "/bin/bash", "/bin/ash"} {
		if _, err := os.Stat(b.root + candidate); err == nil {
			shell = candidate
			break
		}
	}
	argv := []string{b.dir + "/ttyd", "-W", "-p", strconv.Itoa(spec.ports[0]), "-P", ttydPing, shell}
	return command{argv: argv, env: []string{"SHELL=" + shell}, dir: b.home}, nil
}
