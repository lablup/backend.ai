// Command storage-proxy-api is the Storage Proxy api of BEP-1100: it takes the operation requests
// of the Manager worker and leaves them as request files.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/storageproxy/app"
)

func main() {
	os.Exit(app.MainAPI(os.Args[1:]))
}
