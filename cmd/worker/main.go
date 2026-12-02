// Command worker is the Backend.AI worker.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/worker/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
