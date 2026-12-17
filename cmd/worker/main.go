// Command worker is the Backend.AI worker. `worker storage-proxy-key <put|list>` runs the admin
// command of the worker keys of the Storage Proxies instead of running the worker.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/worker/app"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == app.StorageProxyKeyCommand {
		os.Exit(app.StorageProxyKeyMain(os.Args[2:]))
	}
	os.Exit(app.Main(os.Args[1:]))
}
