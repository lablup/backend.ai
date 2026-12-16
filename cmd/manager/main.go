// Command manager is the Backend.AI manager. `manager secrets <status|reencrypt>` runs the
// admin command of the stored secrets instead of serving.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/manager/app"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == app.SecretsCommand {
		os.Exit(app.SecretsMain(os.Args[2:]))
	}
	os.Exit(app.Main(os.Args[1:]))
}
