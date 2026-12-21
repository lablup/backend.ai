package artifactregistry

import (
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Kind is the entity kind of the entity extensions of an artifact registry.
const Kind entityext.Kind = "artifact_registry"

// The names of the entity extensions.
const (
	Huggingface = "huggingface"
	Reservoir   = "reservoir"
)

// The credential types of the entity extensions.
const (
	CredentialToken   = "token"
	CredentialKeypair = "keypair"
)

// Spec is what an entity extension of an artifact registry defines: the credential types it
// takes, whether it needs a credential and the artifact types it holds.
type Spec struct {
	CredentialTypes    []string
	CredentialRequired bool
	// ArtifactTypes are the artifact types a registry of the type holds.
	ArtifactTypes []string
}

// Extensions is the registry of the entity extensions of an artifact registry.
type Extensions = entityext.Registry[Spec]

type huggingfaceSettings struct{}

type reservoirSettings struct {
	APIVersion string `json:"api_version" description:"API version of the remote Backend.AI"`
}

// NewExtensions returns the registry with the built-in entity extensions, huggingface and
// reservoir.
func NewExtensions() (*Extensions, error) {
	hf, err := entityext.NewShape[huggingfaceSettings](nil)
	if err != nil {
		return nil, err
	}
	rs, err := entityext.NewShape[reservoirSettings](func(s reservoirSettings) entityext.FieldErrors {
		if s.APIVersion == "" {
			return entityext.FieldErrors{{Path: "api_version", Rule: "required", Msg: "must not be empty"}}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	reg := entityext.NewRegistry[Spec](Kind)
	if err := reg.Register(entityext.Extension[Spec]{
		Name: Huggingface, Settings: hf, Spec: Spec{CredentialTypes: []string{CredentialToken}, ArtifactTypes: []string{ArtifactModel}},
	}); err != nil {
		return nil, err
	}
	if err := reg.Register(entityext.Extension[Spec]{
		Name: Reservoir, Settings: rs,
		QueryKeys: []entityext.QueryKey{{Name: "api_version", Type: entityext.KeyString}},
		Spec:      Spec{CredentialTypes: []string{CredentialToken, CredentialKeypair}, CredentialRequired: true, ArtifactTypes: []string{ArtifactModel, ArtifactPackage, ArtifactImage}},
	}); err != nil {
		return nil, err
	}
	return reg, nil
}

// CheckCredential checks the credential of a registry against the entity extension: a
// credential is required where the spec says so, and its type is one the extension takes.
// credType is nil where the registry has no credential.
func CheckCredential(op errcode.Operation, name string, spec Spec, credType *string) error {
	if credType == nil {
		if spec.CredentialRequired {
			return invalid(op, fmt.Sprintf("an artifact registry of the type %q needs a credential", name))
		}
		return nil
	}
	if !slices.Contains(spec.CredentialTypes, *credType) {
		return invalid(op, fmt.Sprintf("a credential of the type %q is not taken by an artifact registry of the type %q", *credType, name))
	}
	return nil
}

// CheckTakesModel checks that the entity extension holds models, the artifact type of the
// import of a model.
func CheckTakesModel(op errcode.Operation, name string, spec Spec) error {
	if !slices.Contains(spec.ArtifactTypes, ArtifactModel) {
		return invalid(op, fmt.Sprintf("an artifact registry of the type %q holds no model", name))
	}
	return nil
}
