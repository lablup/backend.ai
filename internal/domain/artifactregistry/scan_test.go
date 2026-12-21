package artifactregistry_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// The import of a model is a scan of the model alone that carries the import, and it passes the
// rules of a scan.
func TestImportModelInputIsAScanOfOneModelThatImports(t *testing.T) {
	rev := "main"
	cred := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	in := artifactregistry.ImportModelInput{
		RegistryID: entity.NewID[entity.ArtifactRegistryKind](uuid.Must(uuid.NewV7())),
		ModelID:    "org/model", Revision: &rev, CredentialID: &cred,
	}
	scan := in.Scan()
	if !scan.Import || scan.CredentialID != &cred || scan.RegistryID != in.RegistryID {
		t.Fatalf("Scan() = %+v, want an import with the credential on the registry", scan)
	}
	m := scan.Options.Models
	if len(m) != 1 || m[0].ModelID != "org/model" || m[0].Revision != &rev {
		t.Fatalf("models = %+v, want the one model", m)
	}
	if err := scan.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	in.ModelID = ""
	if err := in.Scan().Validate(); err == nil {
		t.Error("a model with no id is invalid")
	}
}

// A credential or a vfolder with a scan that does not import, a model with an empty revision, and
// an import of several models are invalid.
func TestScanInputRejectsAnImportThatDoesNotFit(t *testing.T) {
	cred := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	empty := ""
	one := []artifactregistry.ScanModel{{ModelID: "org/model"}}
	for name, in := range map[string]artifactregistry.ScanInput{
		"a credential with no import": {Options: artifactregistry.ScanOptions{Models: one}, CredentialID: &cred},
		"a vfolder with no import":    {Options: artifactregistry.ScanOptions{Models: one}, TargetVFolderID: &folder},
		"an empty revision":           {Import: true, Options: artifactregistry.ScanOptions{Models: []artifactregistry.ScanModel{{ModelID: "m", Revision: &empty}}}},
		"two models":                  {Import: true, Options: artifactregistry.ScanOptions{Models: append(one, artifactregistry.ScanModel{ModelID: "b"})}},
	} {
		if err := in.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
}

func TestPickModelRevision(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	v2 := "v2"
	found := []artifactregistry.AppliedRevision{
		{ID: a, Artifact: "Org/Model", Version: "main"},
		{ID: a, Artifact: "Org/Model", Version: "main"},
		{ID: b, Artifact: "Org/Model", Version: "v2"},
		{ID: uuid.Must(uuid.NewV7()), Artifact: "other", Version: "main"},
	}
	if _, err := artifactregistry.PickModelRevision(artifactregistry.ScanModel{ModelID: "org/model"}, found); err == nil {
		t.Error("two revisions and none named is an error")
	}
	got, err := artifactregistry.PickModelRevision(artifactregistry.ScanModel{ModelID: "org/model", Revision: &v2}, found)
	if err != nil || got.ID != b {
		t.Errorf("PickModelRevision(v2) = %+v, %v, want the v2 revision without regard to the case of the id", got, err)
	}
	main := "main"
	got, err = artifactregistry.PickModelRevision(artifactregistry.ScanModel{ModelID: "ORG/MODEL", Revision: &main}, found)
	if err != nil || got.ID != a {
		t.Errorf("PickModelRevision(main) = %+v, %v, want the main revision counted once", got, err)
	}
}
