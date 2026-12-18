// Command manager is the Backend.AI manager. `manager secrets <status|reencrypt>` runs the
// admin command of the stored secrets instead of serving, `manager seed apply [dir]` loads the
// seed files of dir (default seeds/manager) into the database instead of serving,
// `manager migrate up` applies the migrations, and `manager token issue` issues a user token.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/manager/app"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == app.SecretsCommand {
		os.Exit(app.SecretsMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == app.SeedCommand {
		os.Exit(app.SeedMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == app.MigrateCommand {
		os.Exit(app.MigrateMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == app.TokenCommand {
		os.Exit(app.TokenMain(os.Args[2:]))
	}
	os.Exit(app.Main(os.Args[1:]))
}
