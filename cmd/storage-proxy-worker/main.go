// Command storage-proxy-worker is the Storage Proxy worker of BEP-1100: it has no listening port, and
// verifies and runs the request files and writes the state files.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/storageproxy/app"
)

func main() {
	os.Exit(app.MainWorker(os.Args[1:]))
}
