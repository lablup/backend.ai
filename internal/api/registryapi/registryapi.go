// Package registryapi holds what the REST handlers and the GraphQL resolvers of the container
// registry server, the namespace and the credential share: the operations they call and the
// errors of a request that breaks a rule the schema cannot state.
package registryapi

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// Ops are the operations of the container registry server the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[containerregistry.CreateInput, containerregistry.Registry]
	capability.Getter[entity.ContainerRegistryID, containerregistry.Registry]
	capability.Updater[entity.ContainerRegistryID, containerregistry.UpdateInput, containerregistry.UpdateItem, containerregistry.Registry]
	capability.GlobalOffsetSearcher[containerregistry.SearchInput, containerregistry.Registry]
	capability.GlobalAggregator[containerregistry.AggregateInput]
	capability.Purger[entity.ContainerRegistryID, containerregistry.Registry]
	// Types lists the types of the servers with the shape of their values. Every
	// authenticated account may call it.
	Types(ctx context.Context) ([]containerregistry.TypeInfo, error)
}

// NamespaceOps are the operations of the container registry namespace the API calls.
type NamespaceOps interface {
	capability.Creator[registrynamespace.CreateInput, registrynamespace.Namespace]
	capability.Getter[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace]
	capability.Updater[entity.ContainerRegistryNamespaceID, registrynamespace.UpdateInput, registrynamespace.UpdateItem, registrynamespace.Namespace]
	capability.GlobalOffsetSearcher[registrynamespace.SearchInput, registrynamespace.Namespace]
	capability.GlobalAggregator[registrynamespace.AggregateInput]
	capability.Purger[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace]
	capability.ScopedOffsetSearcher[registrynamespace.Scope, registrynamespace.SearchInput, registrynamespace.Namespace]
	// ListByRegistry reads one page of the namespaces under each server of the input in one
	// read; a server the caller may not read is in Failed.
	ListByRegistry(ctx context.Context, in registrynamespace.RegistryListInput) (query.Partial[entity.ContainerRegistryID, registrynamespace.RegistryList], error)
	UpdateIsGlobal(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.IsGlobalInput) (registrynamespace.Namespace, error)
	// ListByCredential reads one page of the namespaces each credential reaches in one read; a
	// credential the caller may not read is in Failed.
	ListByCredential(ctx context.Context, in registrynamespace.CredentialListInput) (query.Partial[entity.CredentialID, registrynamespace.CredentialList], error)
	// IssueWebhookSecret makes a webhook secret and returns it, shown once.
	IssueWebhookSecret(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registrynamespace.IssuedSecret, error)
}

// CredentialOps are the operations of the credential the API calls. The store methods document
// the permission and the failures of each. A response holds the names of the secret fields and
// never the secret.
type CredentialOps interface {
	capability.Creator[credential.CreateInput, credential.Credential]
	capability.Getter[entity.CredentialID, credential.Credential]
	capability.Purger[entity.CredentialID, credential.Credential]
	capability.ScopedOffsetSearcher[credential.Scope, credential.SearchInput, credential.Credential]
	Update(ctx context.Context, id entity.CredentialID, in credential.UpdateInput) (credential.Credential, error)
	// Link makes a credential serve a server and Unlink ends it.
	Link(ctx context.Context, item credential.Link) (credential.Link, error)
	Unlink(ctx context.Context, item credential.Link) (credential.Link, error)
	// BulkGetLinks reads the relation of each pair; a pair that is not related is in Failed.
	BulkGetLinks(ctx context.Context, items []credential.Link) (query.Partial[credential.Link, credential.Link], error)
	// ListByRegistry reads one page of the credentials that serve each server of the input in
	// one read; a server the caller may not read is in Failed.
	ListByRegistry(ctx context.Context, in credential.RegistryListInput) (query.Partial[entity.ContainerRegistryID, credential.RegistryList], error)
	// Types lists the credential kinds with the shape of their values. Every authenticated
	// account may call it.
	Types(ctx context.Context) ([]credential.TypeInfo, error)
}

// CredentialCheckOps are the check operation of the credential the API calls. It calls the
// registry after the decision.
type CredentialCheckOps interface {
	// Check asks the registry the credential serves which namespaces its login reaches and
	// replaces the access relation with the answer.
	Check(ctx context.Context, id entity.CredentialID) (credential.Credential, error)
}

// QuotaOps are the quota operations of the container registry namespace the API calls. Each
// calls the registry after the decision.
type QuotaOps interface {
	// GetQuota reads the storage quota of the namespace from the registry.
	GetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error)
	// SetQuota sets the storage quota of the namespace in the registry.
	SetQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID, limitBytes int64) (registryclient.Quota, error)
	// DeleteQuota removes the storage quota of the namespace in the registry.
	DeleteQuota(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registryclient.Quota, error)
}

// ScanOps are the operations of the scan of a container registry namespace the API calls.
type ScanOps interface {
	Get(ctx context.Context, id entity.ContainerRegistryNamespaceScanID) (registrynamespace.Scan, error)
	// Request asks for a scan and returns its row without waiting for the worker.
	Request(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.ScanInput) (registrynamespace.Scan, error)
	// ListByNamespace reads one page of the scans under each namespace of the input in one
	// read; a namespace the caller may not read is in Failed.
	ListByNamespace(ctx context.Context, in registrynamespace.ScanListInput) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.ScanList], error)
	// Receive handles a Harbor webhook. It takes no user: the secret in the input is the proof,
	// and it selects the namespace the event is for.
	Receive(ctx context.Context, in registrynamespace.WebhookInput) error
}

// ProjectOps are the operations of the relation of projects and container registry namespaces
// the API calls. A link of a pair related already is a conflict, and an unlink, a change of the
// default or a read of a pair that is not related is not found.
type ProjectOps interface {
	capability.Linker[registrynamespace.ProjectRelation]
	capability.GlobalOffsetSearcher[registrynamespace.ProjectSearchInput, registrynamespace.ProjectRelation]
	// UpdateDefault sets or clears the default of a relation.
	UpdateDefault(ctx context.Context, item registrynamespace.ProjectRelation) (registrynamespace.ProjectRelation, error)
	// ListByProject reads one page of the relations under each project of the input in one
	// read; a project the caller may not read is in Failed.
	ListByProject(ctx context.Context, in registrynamespace.ProjectListInput) (query.Partial[entity.ProjectID, registrynamespace.ProjectList], error)
	// ListByNamespace reads one page of the relations under each namespace of the input.
	ListByNamespace(ctx context.Context, in registrynamespace.NamespaceProjectListInput) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.NamespaceProjectList], error)
}

// UnsupportedIncludeEmpty is the message of an enum group that sets includeEmpty.
const UnsupportedIncludeEmpty = "includeEmpty of a group is not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(containerregistry.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// SettingsConds converts the `settings` condition of a server filter, a JSON object such as
// `{"region": "us-east-1"}`, to equality conditions on query keys in key order. A value that
// is not a string, a boolean or an integer, and an empty object, are invalid.
func SettingsConds(raw json.RawMessage) ([]entityext.KeyValue, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || len(obj) == 0 {
		return nil, InvalidFilter("settings of a filter must be an object with at least one key")
	}
	out := make([]entityext.KeyValue, 0, len(obj))
	for _, k := range slices.Sorted(maps.Keys(obj)) {
		v, err := queryValue(obj[k])
		if err != nil {
			return nil, InvalidFilter("settings key " + strconv.Quote(k) + " must be a string, an integer or a boolean")
		}
		out = append(out, entityext.KeyValue{Key: k, Value: v})
	}
	return out, nil
}

func queryValue(raw json.RawMessage) (entityext.QueryValue, error) {
	var zero entityext.QueryValue
	switch {
	case len(raw) == 0:
		return zero, errors.New("empty value")
	case raw[0] == '"':
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return zero, err
		}
		return entityext.StringValue(v), nil
	case string(raw) == "true" || string(raw) == "false":
		return entityext.BooleanValue(string(raw) == "true"), nil
	}
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return zero, err
	}
	return entityext.IntegerValue(n), nil
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(containerregistry.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// NamespaceInvalidFilter is InvalidFilter for the namespace.
func NamespaceInvalidFilter(msg string) error {
	return errcode.NewEntity(registrynamespace.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// NamespaceInvalidInput is InvalidInput for the namespace.
func NamespaceInvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(registrynamespace.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ParseSettings checks the settings of a request of the operation on the entity type t. A
// settings that breaks the rule is invalid input of that entity and that operation, and
// keeps the field errors of the cause.
func ParseSettings(t entity.Type, op errcode.Operation, raw []byte) (entityext.Settings, error) {
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(t, op, errcode.InvalidInput).WithMsg(FailureMessage(err)).Wrap(err)
	}
	return s, nil
}

// CredentialInvalidFilter is InvalidFilter for the credential.
func CredentialInvalidFilter(msg string) error {
	return errcode.NewEntity(credential.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// CredentialInvalidInput is InvalidInput for the credential.
func CredentialInvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(credential.Type(), op, errcode.InvalidInput).WithMsg(msg)
}
