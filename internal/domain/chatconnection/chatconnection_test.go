package chatconnection_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func input() chatconnection.CreateInput {
	return chatconnection.CreateInput{Name: "n", BaseURL: "https://llm.example.com/v1"}
}

func key(s string) *chatconnection.APIKey { k := chatconnection.APIKey(s); return &k }

func TestCreateInputBoundaries(t *testing.T) {
	t.Parallel()
	text := func(s string) *string { return &s }
	urlOf := func(n int) string {
		const head = "https://h.example.com/"
		return head + strings.Repeat("a", n-len(head))
	}
	for _, c := range []struct {
		name  string
		edit  func(*chatconnection.CreateInput)
		valid bool
	}{
		{"name empty", func(in *chatconnection.CreateInput) { in.Name = "" }, false},
		{"name 64 characters", func(in *chatconnection.CreateInput) { in.Name = strings.Repeat("가", 64) }, true},
		{"name 65 characters", func(in *chatconnection.CreateInput) { in.Name = strings.Repeat("a", 65) }, false},
		{"base URL empty", func(in *chatconnection.CreateInput) { in.BaseURL = "" }, false},
		{"base URL 2048 characters", func(in *chatconnection.CreateInput) { in.BaseURL = urlOf(2048) }, true},
		{"base URL 2049 characters", func(in *chatconnection.CreateInput) { in.BaseURL = urlOf(2049) }, false},
		{"base URL of http with a port", func(in *chatconnection.CreateInput) { in.BaseURL = "http://127.0.0.1:8000" }, true},
		{"base URL of another scheme", func(in *chatconnection.CreateInput) { in.BaseURL = "ftp://h.example.com" }, false},
		{"base URL with no scheme", func(in *chatconnection.CreateInput) { in.BaseURL = "h.example.com/v1" }, false},
		{"base URL with no host", func(in *chatconnection.CreateInput) { in.BaseURL = "https:///v1" }, false},
		{"base URL of a port alone", func(in *chatconnection.CreateInput) { in.BaseURL = "https://:80" }, false},
		{"base URL with a user", func(in *chatconnection.CreateInput) { in.BaseURL = "https://u@h.example.com" }, false},
		{"base URL with an empty user", func(in *chatconnection.CreateInput) { in.BaseURL = "https://@h.example.com" }, false},
		{"base URL with a query", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com?a=1" }, false},
		{"base URL with an empty query", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com?" }, false},
		{"base URL with a fragment", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com#a" }, false},
		{"base URL with an empty fragment", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com#" }, false},
		{"base URL with a trailing space", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com/v1 " }, false},
		{"base URL with a space after the slash", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com/v1/ " }, false},
		{"base URL with a space in the path", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com/a b" }, false},
		{"base URL with a leading space", func(in *chatconnection.CreateInput) { in.BaseURL = " https://h.example.com" }, false},
		{"base URL of port 65535", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:65535" }, true},
		{"base URL of port 65536", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:65536" }, false},
		{"base URL of port 99999", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:99999" }, false},
		{"base URL of port 0", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:0" }, false},
		{"base URL of an empty port", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:" }, false},
		{"base URL of an empty port and a slash", func(in *chatconnection.CreateInput) { in.BaseURL = "https://h.example.com:/" }, false},
		{"base URL of an IPv6 host", func(in *chatconnection.CreateInput) { in.BaseURL = "http://[::1]/v1" }, true},
		{"no API key", func(in *chatconnection.CreateInput) { in.APIKey = nil }, true},
		{"empty API key", func(in *chatconnection.CreateInput) { in.APIKey = key("") }, false},
		{"API key 8192 bytes", func(in *chatconnection.CreateInput) { in.APIKey = key(strings.Repeat("a", 8192)) }, true},
		{"API key 8193 bytes", func(in *chatconnection.CreateInput) { in.APIKey = key(strings.Repeat("a", 8193)) }, false},
		{"API key over the byte limit in fewer characters", func(in *chatconnection.CreateInput) { in.APIKey = key(strings.Repeat("가", 2731)) }, false},
		{"API key of the stored form", func(in *chatconnection.CreateInput) { in.APIKey = key("bai-enc:1:x") }, false},
		{"model 256 characters", func(in *chatconnection.CreateInput) { in.Model = text(strings.Repeat("가", 256)) }, true},
		{"model 257 characters", func(in *chatconnection.CreateInput) { in.Model = text(strings.Repeat("a", 257)) }, false},
	} {
		in := input()
		c.edit(&in)
		_, err := in.Validate()
		if c.valid {
			if err != nil {
				t.Errorf("%s: Validate = %v, want no error", c.name, err)
			}
			continue
		}
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: Validate = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestValidateRemovesTheTrailingSlashAndAnEmptyModel(t *testing.T) {
	t.Parallel()
	empty := ""
	in := input()
	in.BaseURL, in.Model = "https://llm.example.com/v1//", &empty
	got, err := in.Validate()
	if err != nil || got.BaseURL != "https://llm.example.com/v1" || got.Model != nil {
		t.Fatalf("Validate = %+v, %v", got, err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	ids := func(n int) []chatconnection.ID {
		out := make([]chatconnection.ID, n)
		for i := range out {
			out[i] = entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
		}
		return out
	}
	twice := ids(1)
	twice = append(twice, twice[0])
	for _, c := range []struct {
		name string
		ids  []chatconnection.ID
		ok   bool
	}{
		{"none", ids(0), false},
		{"one", ids(1), true},
		{"the limit", ids(chatconnection.MaxBulkItems), true},
		{"over the limit", ids(chatconnection.MaxBulkItems + 1), false},
		{"one named twice", twice, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := chatconnection.ValidateBulkIDs(c.ids)
			if c.ok {
				if err != nil {
					t.Fatalf("ValidateBulkIDs = %v, want nil", err)
				}
				return
			}
			if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
				t.Fatalf("ValidateBulkIDs = %v, want InvalidInput", err)
			}
		})
	}
}

func TestNoErrorRepeatsTheInput(t *testing.T) {
	t.Parallel()
	for _, in := range []chatconnection.CreateInput{
		{Name: "n", BaseURL: "https://user:HIDDEN-PASSWORD@h.example.com"},
		{Name: "n", BaseURL: "https://user:HIDDEN-PASSWORD@h.example.com:bad"},
		{Name: "n", BaseURL: "https://h.example.com?token=HIDDEN-PASSWORD"},
		{Name: "n", BaseURL: "https://h.example.com", APIKey: key("HIDDEN-PASSWORD" + strings.Repeat("a", 8192))},
	} {
		_, err := in.Validate()
		if err == nil || strings.Contains(err.Error(), "HIDDEN-PASSWORD") {
			t.Errorf("Validate = %v, want an error without the input", err)
		}
	}
}

func TestAPIKeyNeverPrints(t *testing.T) {
	t.Parallel()
	in := input()
	in.APIKey = key("HIDDEN-KEY")
	var logged strings.Builder
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("in", "key", *in.APIKey, "input", in)
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out := fmt.Sprintf("%v %+v %#v %s %s %s", in.APIKey, *in.APIKey, *in.APIKey, *in.APIKey, logged.String(), raw) + fmt.Sprintf("%+v", in)
	if strings.Contains(out, "HIDDEN-KEY") {
		t.Fatalf("the key is printed: %s", out)
	}
}
