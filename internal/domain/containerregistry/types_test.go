package containerregistry_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
)

func TestTypeInfosCoverTypes(t *testing.T) {
	infos, err := containerregistry.TypeInfos()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(infos))
	for i, info := range infos {
		names[i] = info.Name
		if info.CredentialTypes == nil || info.QueryKeys == nil {
			t.Errorf("%s: a list is nil", info.Name)
		}
	}
	if !slices.Equal(names, containerregistry.Types()) {
		t.Errorf("names = %v, want %v", names, containerregistry.Types())
	}
}

func TestCredentialTypesOf(t *testing.T) {
	got, ok, err := containerregistry.CredentialTypesOf("ecr")
	if err != nil || !ok || !slices.Equal(got, []string{containerregistry.CredentialAWSKey}) {
		t.Errorf("ecr = %v %v %v", got, ok, err)
	}
	if _, ok, _ := containerregistry.CredentialTypesOf("nope"); ok {
		t.Error("an unknown type was found")
	}
	if got, _, _ := containerregistry.CredentialTypesOf("local"); len(got) != 0 {
		t.Errorf("local = %v, want none", got)
	}
}
