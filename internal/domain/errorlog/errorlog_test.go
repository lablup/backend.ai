package errorlog_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errorlog"
)

func valid() errorlog.CreateInput {
	return errorlog.CreateInput{
		Severity: errorlog.SeverityError, Source: "webui", Message: "boom", ContextLang: "en", ContextEnv: []byte(`{"a":1}`),
	}
}

func TestCreateInputValidate(t *testing.T) {
	long := strings.Repeat("x", errorlog.MaxTracebackChars+1)
	cases := map[string]struct {
		change  func(*errorlog.CreateInput)
		wantErr bool
	}{
		"valid":            {func(*errorlog.CreateInput) {}, false},
		"unknown severity": {func(in *errorlog.CreateInput) { in.Severity = "fatal" }, true},
		"empty source":     {func(in *errorlog.CreateInput) { in.Source = "" }, true},
		"empty language":   {func(in *errorlog.CreateInput) { in.ContextLang = "" }, true},
		"empty message":    {func(in *errorlog.CreateInput) { in.Message = "" }, true},
		"long message":     {func(in *errorlog.CreateInput) { in.Message = strings.Repeat("x", errorlog.MaxMessageChars+1) }, true},
		"long traceback":   {func(in *errorlog.CreateInput) { in.Traceback = &long }, true},
		"env array":        {func(in *errorlog.CreateInput) { in.ContextEnv = []byte(`[]`) }, true},
		"env null":         {func(in *errorlog.CreateInput) { in.ContextEnv = []byte(`null`) }, true},
		"env over the size": {func(in *errorlog.CreateInput) {
			in.ContextEnv = []byte(`{"k":"` + strings.Repeat("v", errorlog.MaxContextEnvSize) + `"}`)
		}, true},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			in := valid()
			c.change(&in)
			if err := in.Validate(); (err != nil) != c.wantErr {
				t.Fatalf("Validate = %v, want error %v", err, c.wantErr)
			}
		})
	}
}
