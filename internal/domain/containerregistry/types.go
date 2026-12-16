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
	// QueryKeys are the settings keys the server search accepts.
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

// Kind is the entity kind of the query keys of the server types.
const Kind entityext.Kind = "container_registry"

// QueryRegistry is the registry of the query keys of the server types: the settings keys the
// server search takes an equality condition on.
type QueryRegistry = entityext.Registry[struct{}]

// NewQueryRegistry returns the registry of the server types with their query keys.
func NewQueryRegistry() (*QueryRegistry, error) {
	table, err := typeTable()
	if err != nil {
		return nil, err
	}
	r := entityext.NewRegistry[struct{}](Kind)
	for _, t := range table {
		if err := r.Register(entityext.Extension[struct{}]{Name: entityext.Name(t.name), Settings: t.server, QueryKeys: t.queryKeys}); err != nil {
			return nil, err
		}
	}
	return r, nil
}

type typeRow struct {
	name            string
	server, ns      entityext.Shape
	credentialTypes []string
	webhook         bool
	queryKeys       []entityext.QueryKey
}

// typeTable lists every type in the order of Types.
func typeTable() ([]typeRow, error) {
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
	return []typeRow{
		{name: "docker", server: empty, ns: empty, credentialTypes: []string{CredentialBasic, CredentialToken}},
		{name: "harbor", server: empty, ns: empty, credentialTypes: basic},
		{name: "harbor2", server: empty, ns: empty, credentialTypes: basic, webhook: true},
		{name: "github", server: empty, ns: github, credentialTypes: []string{CredentialToken}},
		{name: "gitlab", server: gitlab, ns: empty, credentialTypes: []string{CredentialToken},
			queryKeys: []entityext.QueryKey{{Name: "api_endpoint", Type: entityext.KeyString}}},
		{name: "ecr", server: ecr, ns: empty, credentialTypes: []string{CredentialAWSKey},
			queryKeys: []entityext.QueryKey{{Name: "region", Type: entityext.KeyString}}},
		{name: "ecr-public", server: empty, ns: empty, credentialTypes: []string{CredentialAWSKey}},
		{name: "local", server: empty, ns: empty},
		{name: "ocp", server: empty, ns: empty, credentialTypes: basic},
	}, nil
}

// TypeInfos describes every type in the order of Types.
func TypeInfos() ([]TypeInfo, error) {
	table, err := typeTable()
	if err != nil {
		return nil, err
	}
	out := make([]TypeInfo, len(table))
	for i, t := range table {
		keys := make([]string, len(t.queryKeys))
		for j, k := range t.queryKeys {
			keys[j] = k.Name
		}
		out[i] = TypeInfo{
			Name:                    t.name,
			SettingsSchema:          t.server.Schema(),
			NamespaceSettingsSchema: t.ns.Schema(),
			CredentialTypes:         append([]string{}, t.credentialTypes...),
			NamespaceRequired:       !NamespaceRuleOf(t.name).Empty,
			Webhook:                 t.webhook,
			QueryKeys:               keys,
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
