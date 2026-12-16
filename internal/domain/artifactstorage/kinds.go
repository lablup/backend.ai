package artifactstorage

import (
	"fmt"
	"net/url"
	"path"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Kind is the entity kind of the entity extensions of an artifact storage (BEP-1096).
const Kind entityext.Kind = "artifact_storage"

// The names of the entity extensions.
const (
	ObjectStorage entityext.Name = "object_storage"
	VFSStorage    entityext.Name = "vfs_storage"
)

// CredentialTypeAWSKey is the type of a credential an object storage takes.
const CredentialTypeAWSKey = "aws_key"

// Spec is what the artifact storage reads of an entity extension.
type Spec struct {
	// CredentialTypes are the types of the credentials the entity extension takes. Empty for
	// one that takes no credential.
	CredentialTypes []string
	// NamespaceRule decides the namespaces of a storage of the entity extension.
	NamespaceRule NamespaceRule
}

// NamespaceRule is what a storage type asks of its namespaces.
type NamespaceRule int

// The namespace rules.
const (
	// NamespaceBucket needs a non-empty namespace: a bucket name.
	NamespaceBucket NamespaceRule = iota
	// NamespaceRelativePath takes a path below the base path: empty is the base path itself,
	// an absolute path and a path that leaves the base path are rejected.
	NamespaceRelativePath
)

// Registry is the registry of the entity extensions of an artifact storage.
type Registry = entityext.Registry[Spec]

type objectSettings struct {
	Endpoint string `json:"endpoint" description:"http or https URL of the object storage"`
	Region   string `json:"region,omitempty" description:"region of the object storage"`
}

type vfsSettings struct {
	BasePath string `json:"base_path" description:"absolute path of the directory in the file system of the Storage Proxy"`
}

// NewRegistry returns the registry with the built-in entity extensions: object_storage and
// vfs_storage.
func NewRegistry() (*Registry, error) {
	object, err := entityext.NewShape(func(v objectSettings) entityext.FieldErrors {
		u, err := url.Parse(v.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return entityext.FieldErrors{{Path: "endpoint", Rule: "invalid", Msg: "must be an http or https URL"}}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	vfs, err := entityext.NewShape(func(v vfsSettings) entityext.FieldErrors {
		if !path.IsAbs(v.BasePath) {
			return entityext.FieldErrors{{Path: "base_path", Rule: "invalid", Msg: "must be an absolute path"}}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r := entityext.NewRegistry[Spec](Kind)
	for _, e := range []entityext.Extension[Spec]{
		{
			Name:      ObjectStorage,
			Settings:  object,
			QueryKeys: []entityext.QueryKey{{Name: "region", Type: entityext.KeyString}},
			Spec:      Spec{CredentialTypes: []string{CredentialTypeAWSKey}, NamespaceRule: NamespaceBucket},
		},
		{
			Name:     VFSStorage,
			Settings: vfs,
			Spec:     Spec{NamespaceRule: NamespaceRelativePath},
		},
	} {
		if err := r.Register(e); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// TypeInfo is an entity extension of the artifact storage as the API lists it: the description
// and the credential types it takes.
type TypeInfo struct {
	entityext.Description
	CredentialTypes []string
}

// TakesCredential reports whether the credential type is one the spec takes.
func (s Spec) TakesCredential(credentialType string) bool {
	return slices.Contains(s.CredentialTypes, credentialType)
}

// CheckNamespace returns invalid input for a namespace the storage type does not accept.
func (r NamespaceRule) CheckNamespace(namespace string) error {
	switch r {
	case NamespaceBucket:
		if namespace == "" {
			return fmt.Errorf("a storage of this type needs a namespace")
		}
	case NamespaceRelativePath:
		if path.IsAbs(namespace) {
			return fmt.Errorf("the namespace of this storage type must be a relative path")
		}
		if namespace != "" {
			c := path.Clean(namespace)
			if c == ".." || len(c) >= 3 && c[:3] == "../" {
				return fmt.Errorf("the namespace of this storage type must not leave the base path")
			}
		}
	}
	return nil
}
