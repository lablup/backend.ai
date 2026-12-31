package dbtest_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
)

// A package without the generated registration fails, under -short too.
func TestNewFailsWithoutUses(t *testing.T) {
	const child = "DBTEST_WITHOUT_USES"
	if os.Getenv(child) != "" {
		dbtest.Uses()
		if os.Getenv(child) == "new" {
			dbtest.New(t)
		}
		dbtest.ReadOnly(t)
		return
	}
	t.Parallel()
	for _, call := range []string{"new", "readonly"} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNewFailsWithoutUses$", "-test.short")
		cmd.Env = append(os.Environ(), child+"="+call)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "go generate ./tools/dbuses") {
			t.Errorf("%s: error %v, output %s", call, err, out)
		}
	}
}
