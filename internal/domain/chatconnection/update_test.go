package chatconnection_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

const updateKey = "HIDDEN-KEY-value"

func keys() map[string]patch.Value[*chatconnection.APIKey] {
	return map[string]patch.Value[*chatconnection.APIKey]{
		"omitted": chatconnection.APIKeyPatch(patch.Omit[string]()),
		"null":    chatconnection.APIKeyPatch(patch.Null[string]()),
		"set":     chatconnection.APIKeyPatch(patch.Set(updateKey)),
	}
}

func TestAnAddressChangeNeedsTheKeyWhenOneIsSaved(t *testing.T) {
	for _, c := range []struct {
		name      string
		cur, next string
		moves     bool
	}{
		{"same address", "https://llm.example.com/v1", "https://llm.example.com/v1", false},
		{"path only", "https://llm.example.com/v1", "https://llm.example.com/other/v2", false},
		{"case of the scheme and the host", "https://llm.example.com/v1", "HTTPS://LLM.Example.COM/v1", false},
		{"default port of https added", "https://llm.example.com", "https://llm.example.com:443", false},
		{"default port of http removed", "http://llm.example.com:80", "http://llm.example.com", false},
		{"leading zero of a port", "https://llm.example.com", "https://llm.example.com:0443", false},
		{"IPv6 host", "http://[FE80::1]:80/a", "http://[fe80::1]", false},
		{"scheme", "https://llm.example.com", "http://llm.example.com", true},
		{"scheme with the port kept", "https://llm.example.com:8443", "http://llm.example.com:8443", true},
		{"host", "https://llm.example.com", "https://evil.example.com", true},
		{"subdomain", "https://llm.example.com", "https://llm.example.com.evil.example.com", true},
		{"port", "https://llm.example.com", "https://llm.example.com:8443", true},
		{"port of the other scheme", "https://llm.example.com", "https://llm.example.com:80", true},
		{"trailing dot", "https://llm.example.com", "https://llm.example.com.", true},
		{"a letter that folds to k", "https://k.example.com", "https://\u212a.example.com", true},
	} {
		for keyName, key := range keys() {
			for _, saved := range []bool{true, false} {
				in, err := chatconnection.UpdateInput{BaseURL: &c.next, APIKey: key}.Validate()
				if err != nil {
					t.Fatalf("%s: Validate = %v", c.name, err)
				}
				err = in.CheckAddress(chatconnection.ChatConnection{BaseURL: c.cur, HasAPIKey: saved})
				refused := saved && c.moves && keyName == "omitted"
				if !refused {
					if err != nil {
						t.Errorf("%s, apiKey %s, saved key %t: %v", c.name, keyName, saved, err)
					}
					continue
				}
				if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
					t.Errorf("%s, apiKey %s, saved key %t: %v, want InvalidInput", c.name, keyName, saved, err)
					continue
				}
				if msg := err.Error(); strings.Contains(msg, updateKey) || strings.Contains(msg, "example.com") {
					t.Errorf("%s: the error repeats an input: %s", c.name, msg)
				}
			}
		}
	}
	// An input with no base URL keeps the address.
	if err := (chatconnection.UpdateInput{}).CheckAddress(chatconnection.ChatConnection{BaseURL: "https://h", HasAPIKey: true}); err != nil {
		t.Errorf("no base URL: %v", err)
	}
}

func TestTheUpdateInputIsCheckedAsACreateInput(t *testing.T) {
	empty, long, space, marker, over := "", strings.Repeat("n", 65), "https://h.example.com/a b", "bai-enc:x", strings.Repeat("k", chatconnection.MaxAPIKeyBytes+1)
	longModel := strings.Repeat("m", chatconnection.MaxModelLength+1)
	for name, in := range map[string]chatconnection.UpdateInput{
		"empty name":          {Name: &empty},
		"long name":           {Name: &long},
		"empty base URL":      {BaseURL: &empty},
		"space in base URL":   {BaseURL: &space},
		"empty API key":       {APIKey: chatconnection.APIKeyPatch(patch.Set(empty))},
		"API key marker":      {APIKey: chatconnection.APIKeyPatch(patch.Set(marker))},
		"API key over length": {APIKey: chatconnection.APIKeyPatch(patch.Set(over))},
		"long model":          {Model: patch.Set(longModel)},
	} {
		_, err := in.Validate()
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: Validate = %v, want InvalidInput", name, err)
		}
	}
	base := "https://h.example.com/v1/"
	in, err := chatconnection.UpdateInput{BaseURL: &base, Model: patch.Set("")}.Validate()
	if err != nil || *in.BaseURL != "https://h.example.com/v1" || !in.Model.IsNull() || !in.APIKey.IsOmitted() {
		t.Errorf("Validate = %+v, %v", in, err)
	}
	if in.IsEmpty() || !(chatconnection.UpdateInput{}).IsEmpty() {
		t.Errorf("IsEmpty is wrong")
	}
	if (chatconnection.UpdateInput{APIKey: chatconnection.APIKeyPatch(patch.Null[string]())}).IsEmpty() {
		t.Errorf("a null API key is empty")
	}
}

func TestAPrintedUpdateInputHoldsNoKey(t *testing.T) {
	in := chatconnection.UpdateInput{APIKey: chatconnection.APIKeyPatch(patch.Set(updateKey))}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("update", "input", in, "key", in.APIKey)
	slog.New(slog.NewJSONHandler(&log, nil)).Info("update", "input", in, "key", in.APIKey)
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := struct{ in chatconnection.UpdateInput }{in}
	for _, out := range []string{
		fmt.Sprintf("%v %+v %#v", in, in, in), fmt.Sprintf("%v %+v %#v", wrapped, &wrapped, wrapped), log.String(), string(raw),
	} {
		if strings.Contains(out, updateKey) {
			t.Errorf("the output holds the key: %s", out)
		}
	}
}
