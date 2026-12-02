// Command manager is the Backend.AI manager.
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/manager/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
