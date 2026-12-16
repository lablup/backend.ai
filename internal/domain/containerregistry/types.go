package containerregistry

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The credential kinds a server takes.
const (
	CredentialBasic   = "basic"
	CredentialToken   = "token"
	CredentialAWSKey  = "aws_key"
	CredentialKeypair = "keypair"
)

// TypeInfo describes a type of the container registry servers: the shape of its settings and
// of the settings of its namespaces, the credential kinds it takes and what its namespaces
// are.
type TypeInfo struct {
	Name                    string
	SettingsSchema          json.RawMessage
	NamespaceSettingsSchema json.RawMessage
	// CredentialTypes are the credential kinds a credential of the server may have.
	CredentialTypes []string
	// NamespaceRequired is false for a type that takes no namespace.
	NamespaceRequired bool
	// Webhook is true for a type whose namespaces receive webhooks.
	Webhook bool
	// QueryKeys are the settings keys the server search accepts; none do.
	QueryKeys []string
}

type noSettings struct{}

type gitlabSettings struct {
	APIEndpoint string `json:"api_endpoint" description:"API endpoint of the GitLab server"`
}

type ecrSettings struct {
	Region string `json:"region,omitempty" description:"AWS region of the registry"`
}

type githubNamespaceSettings struct {
	OwnerKind string `json:"owner_kind" description:"Whether the namespace is a user or an organization" enum:"users,orgs"`
}

// TypeInfos describes every type in the order of Types.
func TypeInfos() ([]TypeInfo, error) {
	empty, err := entityext.NewShape[noSettings](nil)
	if err != nil {
		return nil, err
	}
	gitlab, err := entityext.NewShape[gitlabSettings](nil)
	if err != nil {
		return nil, err
	}
	ecr, err := entityext.NewShape[ecrSettings](nil)
	if err != nil {
		return nil, err
	}
	github, err := entityext.NewShape[githubNamespaceSettings](nil)
	if err != nil {
		return nil, err
	}
	basic := []string{CredentialBasic}
	table := []struct {
		name            string
		server, ns      entityext.Shape
		credentialTypes []string
		webhook         bool
	}{
		{name: "docker", server: empty, ns: empty, credentialTypes: []string{CredentialBasic, CredentialToken}},
		{name: "harbor", server: empty, ns: empty, credentialTypes: basic},
		{name: "harbor2", server: empty, ns: empty, credentialTypes: basic, webhook: true},
		{name: "github", server: empty, ns: github, credentialTypes: []string{CredentialToken}},
		{name: "gitlab", server: gitlab, ns: empty, credentialTypes: []string{CredentialToken}},
		{name: "ecr", server: ecr, ns: empty, credentialTypes: []string{CredentialAWSKey}},
		{name: "ecr-public", server: empty, ns: empty, credentialTypes: []string{CredentialAWSKey}},
		{name: "local", server: empty, ns: empty},
		{name: "ocp", server: empty, ns: empty, credentialTypes: basic},
	}
	out := make([]TypeInfo, len(table))
	for i, t := range table {
		out[i] = TypeInfo{
			Name:                    t.name,
			SettingsSchema:          t.server.Schema(),
			NamespaceSettingsSchema: t.ns.Schema(),
			CredentialTypes:         append([]string{}, t.credentialTypes...),
			NamespaceRequired:       !NamespaceRuleOf(t.name).Empty,
			Webhook:                 t.webhook,
			QueryKeys:               []string{},
		}
	}
	return out, nil
}

// CredentialTypesOf returns the credential kinds a server of the type takes, and false for a
// type that does not exist.
func CredentialTypesOf(typ string) ([]string, bool, error) {
	infos, err := TypeInfos()
	if err != nil {
		return nil, false, err
	}
	for _, t := range infos {
		if t.Name == typ {
			return t.CredentialTypes, true, nil
		}
	}
	return nil, false, nil
}
