package artifactstorage_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestRegistryValidatesSettings(t *testing.T) {
	r, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     entityext.Name
		settings string
		ok       bool
	}{
		{artifactstorage.ObjectStorage, `{"endpoint":"https://s3.example.com","region":"us-east-1"}`, true},
		{artifactstorage.ObjectStorage, `{"endpoint":"ftp://s3.example.com"}`, false},
		{artifactstorage.ObjectStorage, `{"endpoint":""}`, false},
		{artifactstorage.VFSStorage, `{"base_path":"/data/models"}`, true},
		{artifactstorage.VFSStorage, `{"base_path":"models"}`, false},
		{"unknown", `{}`, false},
	} {
		_, err := r.Validate(errcode.Create, c.name, json.RawMessage(c.settings), nil)
		if (err == nil) != c.ok {
			t.Errorf("Validate(%s, %s) = %v, want ok=%v", c.name, c.settings, err, c.ok)
		}
	}
}

func TestRegistryTakesNoSecretInSettings(t *testing.T) {
	r, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Validate(errcode.Create, artifactstorage.ObjectStorage, json.RawMessage(`{"endpoint":"https://s3.example.com"}`), json.RawMessage(`{"k":"v"}`)); err == nil {
		t.Error("a secret for a type with no secret shape is invalid input")
	}
}

func TestRegistryRejectsUnknownKeyInSettings(t *testing.T) {
	r, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for _, settings := range []string{
		`{"endpoint":"https://s3.example.com","secret_key":"v"}`,
		`{"endpoint":"https://s3.example.com","access_key":"v"}`,
	} {
		_, err := r.Validate(errcode.Create, artifactstorage.ObjectStorage, json.RawMessage(settings), nil)
		if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
			t.Errorf("Validate(%s) = %v, want invalid input (400)", settings, err)
		}
	}
}

func TestRegistryCredentialTypes(t *testing.T) {
	r, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	object, _ := r.Get(artifactstorage.ObjectStorage)
	vfs, _ := r.Get(artifactstorage.VFSStorage)
	if !object.Spec.TakesCredential(artifactstorage.CredentialTypeAWSKey) || object.Spec.TakesCredential("password") {
		t.Errorf("object storage credential types = %v", object.Spec.CredentialTypes)
	}
	if vfs.Spec.TakesCredential(artifactstorage.CredentialTypeAWSKey) {
		t.Error("a vfs storage takes no credential")
	}
}

func TestRegistryQueryKeys(t *testing.T) {
	r, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CheckQuery(nil, []entityext.KeyValue{{Key: "region", Value: entityext.StringValue("us-east-1")}}); err != nil {
		t.Errorf("region is a query key of the object storage: %v", err)
	}
	if err := r.CheckQuery(nil, []entityext.KeyValue{{Key: "base_path", Value: entityext.StringValue("/x")}}); err == nil {
		t.Error("base_path is not a query key")
	}
}

func TestNamespaceRule(t *testing.T) {
	for _, c := range []struct {
		rule      artifactstorage.NamespaceRule
		namespace string
		ok        bool
	}{
		{artifactstorage.NamespaceBucket, "models", true},
		{artifactstorage.NamespaceBucket, "", false},
		{artifactstorage.NamespaceRelativePath, "", true},
		{artifactstorage.NamespaceRelativePath, "team/a", true},
		{artifactstorage.NamespaceRelativePath, "/etc", false},
		{artifactstorage.NamespaceRelativePath, "../x", false},
		{artifactstorage.NamespaceRelativePath, "a/../..", false},
		{artifactstorage.NamespaceRelativePath, "a/../b", true},
	} {
		if err := c.rule.CheckNamespace(c.namespace); (err == nil) != c.ok {
			t.Errorf("rule %d CheckNamespace(%q) = %v, want ok=%v", c.rule, c.namespace, err, c.ok)
		}
	}
}

func TestCreateInputValidate(t *testing.T) {
	ok := artifactstorage.CreateInput{Name: "a", Type: "object_storage", StorageProxyName: "p"}
	if err := ok.Validate(); err != nil {
		t.Errorf("Validate() = %v", err)
	}
	long := ok
	long.Name = strings.Repeat("x", artifactstorage.MaxNameLength+1)
	if err := long.Validate(); err == nil {
		t.Error("a name over the limit is invalid")
	}
}

func TestUpdateInput(t *testing.T) {
	var in artifactstorage.UpdateInput
	if !in.IsEmpty() {
		t.Error("the zero input changes nothing")
	}
	in.CredentialID = patch.Null[entity.CredentialID]()
	if in.IsEmpty() || in.Validate() != nil {
		t.Error("a credential set to null is a change and is valid")
	}
	in.Name = patch.Null[string]()
	if in.Validate() == nil {
		t.Error("a name set to null is invalid")
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.ArtifactStorageKind](mustUUID(1))
	b := entity.NewID[entity.ArtifactStorageKind](mustUUID(2))
	if err := artifactstorage.ValidateBulkIDs(errcode.Purge, nil); err == nil {
		t.Error("no id is invalid")
	}
	if err := artifactstorage.ValidateBulkIDs(errcode.Purge, []entity.ArtifactStorageID{a, a}); err == nil {
		t.Error("an id twice is invalid")
	}
	if err := artifactstorage.ValidateBulkIDs(errcode.Purge, []entity.ArtifactStorageID{a, b}); err != nil {
		t.Errorf("ValidateBulkIDs() = %v", err)
	}
}
