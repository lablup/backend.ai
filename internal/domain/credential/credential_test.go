package credential_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/credential"
)

func TestCreateInputValidate(t *testing.T) {
	cases := map[string]struct {
		in credential.CreateInput
		ok bool
	}{
		"basic":                   {credential.CreateInput{Name: "n", Type: "basic", Settings: json.RawMessage(`{"username":"u"}`), Secret: json.RawMessage(`{"password":"p"}`)}, true},
		"token without username":  {credential.CreateInput{Name: "n", Type: "token", Secret: json.RawMessage(`{"token":"t"}`)}, true},
		"aws with session token":  {credential.CreateInput{Name: "n", Type: "aws_key", Settings: json.RawMessage(`{"access_key_id":"a"}`), Secret: json.RawMessage(`{"secret_access_key":"s","session_token":"x"}`)}, true},
		"unknown kind":            {credential.CreateInput{Name: "n", Type: "nope", Secret: json.RawMessage(`{}`)}, false},
		"empty name":              {credential.CreateInput{Name: "", Type: "token", Secret: json.RawMessage(`{"token":"t"}`)}, false},
		"missing secret field":    {credential.CreateInput{Name: "n", Type: "basic", Settings: json.RawMessage(`{"username":"u"}`), Secret: json.RawMessage(`{}`)}, false},
		"empty secret value":      {credential.CreateInput{Name: "n", Type: "token", Secret: json.RawMessage(`{"token":""}`)}, false},
		"unknown secret field":    {credential.CreateInput{Name: "n", Type: "token", Secret: json.RawMessage(`{"token":"t","x":"y"}`)}, false},
		"unknown settings field":  {credential.CreateInput{Name: "n", Type: "token", Settings: json.RawMessage(`{"x":"y"}`), Secret: json.RawMessage(`{"token":"t"}`)}, false},
		"missing settings field":  {credential.CreateInput{Name: "n", Type: "basic", Secret: json.RawMessage(`{"password":"p"}`)}, false},
		"settings is not objects": {credential.CreateInput{Name: "n", Type: "token", Settings: json.RawMessage(`[]`), Secret: json.RawMessage(`{"token":"t"}`)}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := c.in.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

func TestMergeSecret(t *testing.T) {
	kind, ok, err := credential.KindOf("aws_key")
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	cur := json.RawMessage(`{"secret_access_key":"s","session_token":"x"}`)
	got, err := kind.MergeSecret(cur, json.RawMessage(`{"session_token":null}`))
	if err != nil || string(got) != `{"secret_access_key":"s"}` {
		t.Fatalf("clear = %s %v", got, err)
	}
	got, err = kind.MergeSecret(cur, json.RawMessage(`{"secret_access_key":"t"}`))
	if err != nil || string(got) != `{"secret_access_key":"t","session_token":"x"}` {
		t.Fatalf("replace = %s %v", got, err)
	}
	if _, err := kind.MergeSecret(cur, json.RawMessage(`{"secret_access_key":null}`)); err == nil {
		t.Fatal("a required field was cleared")
	}
	if _, err := kind.MergeSecret(cur, json.RawMessage(`{"other":"y"}`)); err == nil {
		t.Fatal("an unknown field was accepted")
	}
}

func TestKindsSecretFields(t *testing.T) {
	kinds, err := credential.Kinds()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"aws_key": 2, "basic": 1, "keypair": 1, "token": 1}
	for _, k := range kinds {
		if len(k.SecretFields()) != want[k.Name] {
			t.Errorf("%s: %v", k.Name, k.SecretFields())
		}
	}
}
