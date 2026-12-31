package datasource_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/datasource"
)

func TestAConnectionIsPrintedWithoutItsSecret(t *testing.T) {
	secret := json.RawMessage(`{"password":"pa55word"}`)
	conn := datasource.Connection{Name: "default", Kind: "prometheus", Secret: secret}
	decided := datasource.Decided[int]{Source: datasource.Source{Connection: conn}}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		for _, got := range []string{fmt.Sprintf(verb, conn), fmt.Sprintf(verb, &conn), fmt.Sprintf(verb, decided)} {
			// A byte slice prints as numbers under %v: 112 97 is "pa".
			if strings.Contains(got, "pa55word") || strings.Contains(got, "112 97") || strings.Contains(got, "0x70, 0x61") {
				t.Errorf("%s: %s", verb, got)
			}
		}
	}
}
