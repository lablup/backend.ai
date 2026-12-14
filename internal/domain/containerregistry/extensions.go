package containerregistry

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ErrorDomain is the domain of the errors of this package.
const ErrorDomain errcode.ErrorDomain = "container_registry"

// Kind is the entity kind of the entity extension registry of container registries.
const Kind entityext.Kind = "container_registry"

// The names of the built-in entity extensions, the values of `container_registries.type`.
const (
	NameDocker    entityext.Name = "docker"
	NameHarbor    entityext.Name = "harbor"
	NameHarbor2   entityext.Name = "harbor2"
	NameGitHub    entityext.Name = "github"
	NameGitLab    entityext.Name = "gitlab"
	NameECR       entityext.Name = "ecr"
	NameECRPublic entityext.Name = "ecr-public"
	NameLocal     entityext.Name = "local"
	NameOCP       entityext.Name = "ocp"
)

const (
	maxNamespace    = 255
	maxEndpointLen  = 512
	maxRegionLength = 32
	harborPattern   = `^[a-z0-9]+(?:[._-][a-z0-9]+)*$`

	ownerKindUsers = "users"
	ownerKindOrgs  = "orgs"

	pathNamespace  = "namespace"
	pathCredential = "credential_id"
)

// CredentialType is the kind of the login of a credential.
type CredentialType string

// The credential types. basic is a username and a password, token is an access token (its
// principal is the account name, which may be empty) and aws_key is an access key and a
// secret access key.
const (
	CredentialNone   CredentialType = ""
	CredentialBasic  CredentialType = "basic"
	CredentialToken  CredentialType = "token"
	CredentialAWSKey CredentialType = "aws_key"
)

// Match is how the namespace selects the repositories of a registry.
type Match string

// The match modes. Exact takes the repositories of the namespace itself, Prefix those
// whose path starts with it, and None applies where the namespace is not used.
const (
	MatchNone   Match = "none"
	MatchExact  Match = "exact"
	MatchPrefix Match = "prefix"
)

// Presence is whether an entity extension takes a namespace.
type Presence string

// The namespace presence of an entity extension: a value is required, or none is accepted.
const (
	NamespaceRequired Presence = "required"
	NamespaceNone     Presence = "none"
)

// Spec is what the container registry kind defines for an entity extension. It is data,
// so a test reads it as it is.
type Spec struct {
	// Credential is the credential type the entity extension takes; empty for none. A
	// registry may be anonymous (no credential) unless the entity extension takes none.
	Credential CredentialType
	// Namespace says whether a namespace is required or none is accepted.
	Namespace Presence
	// Match is how the namespace selects repositories; None where there is no namespace.
	Match Match
	// NamespacePattern restricts a namespace; nil for any non-empty value.
	NamespacePattern *regexp.Regexp
	// Webhook is true when the entity extension receives webhooks and so has a webhook secret.
	Webhook bool
}

// Docker is the Docker registry API v2 and the Docker Hub.
func Docker() Spec {
	return Spec{Credential: CredentialBasic, Namespace: NamespaceRequired, Match: MatchPrefix}
}

// Harbor is Harbor with its API v1. Quota management and webhooks are Harbor2 only.
func Harbor() Spec {
	return Spec{
		Credential: CredentialBasic, Namespace: NamespaceRequired, Match: MatchExact,
		NamespacePattern: regexp.MustCompile(harborPattern),
	}
}

// Harbor2 is Harbor with its API v2, which also manages quota and receives webhooks.
func Harbor2() Spec {
	b := Harbor()
	b.Webhook = true
	return b
}

// GitHub is the GitHub container registry; the namespace is the owner.
func GitHub() Spec {
	return Spec{Credential: CredentialToken, Namespace: NamespaceRequired, Match: MatchExact}
}

// GitLab is the GitLab container registry; the namespace is the project path.
func GitLab() Spec {
	return Spec{Credential: CredentialToken, Namespace: NamespaceRequired, Match: MatchExact}
}

// ECR is the private AWS Elastic Container Registry; the namespace is a repository prefix.
func ECR() Spec {
	return Spec{Credential: CredentialAWSKey, Namespace: NamespaceRequired, Match: MatchPrefix}
}

// ECRPublic is the public AWS registry, the same entity extension as ECR under another name;
// the namespace is the registry alias.
func ECRPublic() Spec {
	b := ECR()
	b.Match = MatchExact
	return b
}

// Local is a registry on the node itself, with no login and no namespace.
func Local() Spec {
	return Spec{Credential: CredentialNone, Namespace: NamespaceNone, Match: MatchNone}
}

// OCP is the OpenShift Container Platform registry.
func OCP() Spec {
	return Spec{Credential: CredentialBasic, Namespace: NamespaceRequired, Match: MatchPrefix}
}

// CheckNamespace applies the namespace rule of the entityext. A required namespace is
// non-empty, at most 255 bytes and matches the pattern; an entity extension with no namespace
// rejects any value, an empty string included (send null). A message never holds the value.
func (b Spec) CheckNamespace(ns *string) entityext.FieldErrors {
	if b.Namespace == NamespaceNone {
		if ns != nil {
			return entityext.FieldErrors{{Path: pathNamespace, Rule: "forbidden", Msg: "this entity extension takes no namespace"}}
		}
		return nil
	}
	if ns == nil || *ns == "" {
		return entityext.FieldErrors{{Path: pathNamespace, Rule: "required", Msg: "is required by this entity extension"}}
	}
	if len(*ns) > maxNamespace {
		return entityext.FieldErrors{{Path: pathNamespace, Rule: "maxLength", Msg: "is over 255 bytes"}}
	}
	if b.NamespacePattern != nil && !b.NamespacePattern.MatchString(*ns) {
		return entityext.FieldErrors{{Path: pathNamespace, Rule: "pattern", Msg: "does not match " + b.NamespacePattern.String()}}
	}
	return nil
}

// CheckCredential checks that the credential type of the registry is the one the
// entity extension takes. No credential (anonymous) is accepted by every entity extension.
func (b Spec) CheckCredential(t CredentialType) entityext.FieldErrors {
	if t == CredentialNone || t == b.Credential {
		return nil
	}
	if b.Credential == CredentialNone {
		return entityext.FieldErrors{{Path: pathCredential, Rule: "forbidden", Msg: "this entity extension takes no credential"}}
	}
	return entityext.FieldErrors{{Path: pathCredential, Rule: "type", Msg: "this entity extension takes a " + string(b.Credential) + " credential"}}
}

// NoSettings is the settings of an entity extension that has none.
type NoSettings struct{}

// GitHubSettings is the settings of a github registry.
type GitHubSettings struct {
	// OwnerKind says whether the namespace is the name of a user or of an organization.
	OwnerKind string `json:"owner_kind" description:"users or orgs: whether the namespace is a user or an organization"`
}

// Rules checks the values.
func (s GitHubSettings) Rules() entityext.FieldErrors {
	if s.OwnerKind != ownerKindUsers && s.OwnerKind != ownerKindOrgs {
		return entityext.FieldErrors{{Path: "owner_kind", Rule: "enum", Msg: "must be users or orgs"}}
	}
	return nil
}

// GitLabSettings is the settings of a gitlab registry.
type GitLabSettings struct {
	// APIEndpoint is the base URL of the GitLab API.
	APIEndpoint string `json:"api_endpoint" description:"Base URL of the GitLab API"`
}

// Rules checks the values.
func (s GitLabSettings) Rules() entityext.FieldErrors {
	if len(s.APIEndpoint) > maxEndpointLen || !validHTTPURL(s.APIEndpoint) {
		return entityext.FieldErrors{{Path: "api_endpoint", Rule: "format", Msg: "must be an http or https URL of at most 512 bytes"}}
	}
	return nil
}

// ECRSettings is the settings of an ecr and an ecr-public registry.
type ECRSettings struct {
	// Region is the AWS region of the registry.
	Region string `json:"region,omitempty" description:"AWS region of the registry"`
}

// Rules checks the values.
func (s ECRSettings) Rules() entityext.FieldErrors {
	if s.Region == "" {
		return nil
	}
	if len(s.Region) > maxRegionLength || !lowerWord(s.Region) {
		return entityext.FieldErrors{{Path: "region", Rule: "format", Msg: "must be lower case letters, digits and '-', at most 32 characters"}}
	}
	return nil
}

func lowerWord(s string) bool {
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// validHTTPURL accepts an absolute http or https URL with a host and no blank.
func validHTTPURL(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// Register registers the built-in container registry entity extensions with the shape of
// their `settings`, their query keys and their Spec. None takes a `secret`: the login is the
// credential of the registry. `app` calls it once on the registry of Kind.
func Register(r *entityext.Registry[Spec]) error {
	none, err := entityext.NewShape[NoSettings](nil)
	if err != nil {
		return fmt.Errorf("the empty settings shape: %w", err)
	}
	github, err := entityext.NewShape(GitHubSettings.Rules)
	if err != nil {
		return fmt.Errorf("the github settings shape: %w", err)
	}
	gitlab, err := entityext.NewShape(GitLabSettings.Rules)
	if err != nil {
		return fmt.Errorf("the gitlab settings shape: %w", err)
	}
	ecr, err := entityext.NewShape(ECRSettings.Rules)
	if err != nil {
		return fmt.Errorf("the ecr settings shape: %w", err)
	}
	region := []entityext.QueryKey{{Name: "region", Type: entityext.KeyString}}
	exts := []entityext.Extension[Spec]{
		{Name: NameDocker, Settings: none, Spec: Docker()},
		{Name: NameHarbor, Settings: none, Spec: Harbor()},
		{Name: NameHarbor2, Settings: none, Spec: Harbor2()},
		{
			Name: NameGitHub, Settings: github, Spec: GitHub(),
			QueryKeys: []entityext.QueryKey{{Name: "owner_kind", Type: entityext.KeyString}},
		},
		{Name: NameGitLab, Settings: gitlab, Spec: GitLab()},
		{Name: NameECR, Settings: ecr, Spec: ECR(), QueryKeys: region},
		{Name: NameECRPublic, Settings: ecr, Spec: ECRPublic(), QueryKeys: region},
		{Name: NameLocal, Settings: none, Spec: Local()},
		{Name: NameOCP, Settings: none, Spec: OCP()},
	}
	for _, e := range exts {
		if err := r.Register(e); err != nil {
			return err
		}
	}
	return nil
}
