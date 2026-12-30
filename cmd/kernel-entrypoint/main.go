// Command kernel-entrypoint is the resident process of a kernel container (BEP-1090): a static
// binary (CGO_ENABLED=0).
package main

import (
	"os"

	"github.com/lablup/backend.ai/internal/kernelentrypoint/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
