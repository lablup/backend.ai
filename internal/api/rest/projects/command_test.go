package projectsrest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/image"
)

func TestImageAnswersTellAnUnknownAnEmptyAndASetCommandApart(t *testing.T) {
	for want, list := range map[string][]string{`null`: nil, `[]`: {}, `["run"]`: {"run"}} {
		body, err := json.Marshal(imageResponse(image.Image{Entrypoint: list, Cmd: list}))
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{`"entrypoint":`, `"cmd":`} {
			if !strings.Contains(string(body), field+want) {
				t.Errorf("%s%s is not in %s", field, want, body)
			}
		}
	}
}
