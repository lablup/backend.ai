package executionenvironment_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
)

func ptr[T any](v T) *T { return &v }

func TestCreateInputValidate(t *testing.T) {
	cred := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	kube := executionenvironment.CreateInput{
		Name: "cluster-a", Kind: executionenvironment.KindKubernetes, APIAddress: ptr("https://kube.example.com:6443"),
		CredentialID: &cred, Namespace: ptr("backend-ai"),
	}
	for _, c := range []struct {
		name   string
		mutate func(*executionenvironment.CreateInput)
		valid  bool
	}{
		{"kubernetes with all its fields", func(*executionenvironment.CreateInput) {}, true},
		{"fake needs nothing else", func(in *executionenvironment.CreateInput) {
			*in = executionenvironment.CreateInput{Name: "local", Kind: executionenvironment.KindFake}
		}, true},
		{"kubernetes without an address", func(in *executionenvironment.CreateInput) { in.APIAddress = nil }, false},
		{"kubernetes without a credential", func(in *executionenvironment.CreateInput) { in.CredentialID = nil }, false},
		{"kubernetes without a namespace", func(in *executionenvironment.CreateInput) { in.Namespace = nil }, false},
		{"an address that is not https", func(in *executionenvironment.CreateInput) { in.APIAddress = ptr("http://kube.example.com") }, false},
		{"an upper case name", func(in *executionenvironment.CreateInput) { in.Name = "Cluster" }, false},
		{"a name that starts with a hyphen", func(in *executionenvironment.CreateInput) { in.Name = "-a" }, false},
		{"a name of 64 characters", func(in *executionenvironment.CreateInput) { in.Name = strings.Repeat("a", 64) }, false},
		{"an unknown kind", func(in *executionenvironment.CreateInput) { in.Kind = "nomad" }, false},
		{"a negative data gid", func(in *executionenvironment.CreateInput) { in.DataGID = ptr(int32(-1)) }, false},
	} {
		in := kube
		c.mutate(&in)
		err := in.Validate()
		if c.valid && err != nil {
			t.Errorf("%s: Validate = %v, want nil", c.name, err)
		}
		if !c.valid && err == nil {
			t.Errorf("%s: Validate = nil, want an error", c.name)
		}
	}
}

func TestLeaseNameRoundTripsAndFitsTheLeaseColumn(t *testing.T) {
	id := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	name := executionenvironment.LeaseName(id)
	if len(name) > 64 {
		t.Fatalf("lease name %q is %d characters, the column holds 64", name, len(name))
	}
	got, err := executionenvironment.ParseLeaseName(name)
	if err != nil || got != id {
		t.Fatalf("ParseLeaseName = %v, %v, want %v", got, err, id)
	}
	for _, bad := range []string{"global", "execution_environment:nope", ""} {
		if _, err := executionenvironment.ParseLeaseName(bad); err == nil {
			t.Errorf("ParseLeaseName(%q) = nil error", bad)
		}
	}
}

func TestCredentialMaterialHidesTheSecret(t *testing.T) {
	m := executionenvironment.CredentialMaterial{Kind: "token", Secret: []byte("s3cr3t")}
	for _, got := range []string{m.String(), m.GoString()} {
		if strings.Contains(got, "s3cr3t") {
			t.Fatalf("%q shows the secret", got)
		}
	}
}
