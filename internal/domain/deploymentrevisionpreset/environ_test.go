package deploymentrevisionpreset_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestEnvironNames(t *testing.T) {
	checks := map[string]func(json.RawMessage) error{
		"create": func(env json.RawMessage) error {
			in := valid()
			in.Environ = env
			return in.Validate()
		},
		"update": func(env json.RawMessage) error {
			return deploymentrevisionpreset.UpdateInput{Environ: env}.Validate()
		},
	}
	for path, check := range checks {
		t.Run(path, func(t *testing.T) {
			for _, name := range []string{"A=B", "A B", "1A", "", "bootstrap.sh"} {
				raw, err := json.Marshal(map[string]string{name: "s3cret"})
				if err != nil {
					t.Fatal(err)
				}
				err = check(raw)
				if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), strconv.Quote(name)) || strings.Contains(err.Error(), "s3cret") {
					t.Errorf("%q: err = %v, want InvalidInput that names it and not the value", name, err)
				}
			}
			if err := check(json.RawMessage(`{"a.b":"x"}`)); err != nil {
				t.Errorf("a.b: %v", err)
			}
		})
	}
}
