package metricqueryservice

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/datasource"
)

func TestPrintingAGrantHidesTheSecret(t *testing.T) {
	g := grant{nil, datasource.Source{Connection: datasource.Connection{Secret: json.RawMessage(`{"token":"hidden-token"}`)}}}
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		out := fmt.Sprintf(verb, g)
		// The bytes of the secret print as text or as numbers, "104 105" for "hi".
		if strings.Contains(out, "hidden-token") || strings.Contains(out, "104 105 100") || strings.Contains(out, "0x68, 0x69, 0x64") {
			t.Fatalf("%s prints the secret: %s", verb, out)
		}
	}
}
