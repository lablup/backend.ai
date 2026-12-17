package resolver

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// credentialResolvers is the part of the Resolver the Credential resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type credentialResolvers struct {
	// Credentials runs the operations of the credential.
	Credentials registryapi.CredentialOps
	// CredentialCheck runs the check of a credential against its registry.
	CredentialCheck registryapi.CredentialCheckOps
}

// UseCredentials sets the operations of the credential.
func (r *Resolver) UseCredentials(ops registryapi.CredentialOps) { r.Credentials = ops }

// UseCredentialCheck sets the check operation of the credential.
func (r *Resolver) UseCredentialCheck(ops registryapi.CredentialCheckOps) { r.CredentialCheck = ops }

func (*credentialResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[credentialTypeName] = dataloadgen.NewLoader(r.credentialNodes, opts...)
	nodes[credentialContainerRegistryTypeName] = dataloadgen.NewLoader(r.credentialContainerRegistryNodes, opts...)
}

// credentialTypeName and credentialContainerRegistryTypeName are the GraphQL type names of the
// credential and of its relation to a server, the type names of their Relay ids.
const (
	credentialTypeName                  = "Credential"
	credentialContainerRegistryTypeName = "CredentialContainerRegistry"
)

func credentialID(id uuid.UUID) entity.CredentialID { return entity.NewID[entity.CredentialKind](id) }

func credentialNode(v credential.Credential) *gen.Credential {
	out := &gen.Credential{
		ID:           compat.EncodeID(credentialTypeName, v.ID),
		EntityID:     v.ID.UUID(),
		Name:         v.Name,
		Type:         v.Type,
		Settings:     v.Settings.JSON(),
		SecretFields: v.SecretFields,
		State:        gen.CredentialState(strings.ToUpper(string(v.State))),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if v.RegistryID != nil {
		// Only the id: the resolver of registry loads the node of it.
		out.Registry = &gen.ContainerRegistry{EntityID: v.RegistryID.UUID()}
	}
	if v.DesiredState != lifecycle.NoRequest {
		s := gen.CredentialDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &s
	}
	return out
}

func credentialPage(res query.Result[credential.Credential]) *gen.CredentialPage {
	out := &gen.CredentialPage{Items: make([]*gen.Credential, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, credentialNode(v))
	}
	return out
}

func credentialLinkNode(l credential.Link) *gen.CredentialContainerRegistry {
	return &gen.CredentialContainerRegistry{
		ID:                  compat.EncodePairID(credentialContainerRegistryTypeName, l.CredentialID.UUID(), l.RegistryID.UUID()),
		CredentialID:        l.CredentialID.UUID(),
		ContainerRegistryID: l.RegistryID.UUID(),
	}
}

func credentialLink(credentialUUID, registryUUID uuid.UUID) credential.Link {
	return credential.Link{CredentialID: credentialID(credentialUUID), RegistryID: containerRegistryID(registryUUID)}
}

// rawOf converts a JSON value of an input to its bytes. A value left out is nil.
func rawOf(op errcode.Operation, name string, v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, registryapi.CredentialInvalidInput(op, name+" is not valid JSON")
	}
	return raw, nil
}

func credentialScope(op errcode.Operation, s gen.CredentialScope) (credential.Scope, error) {
	switch {
	case s.DomainID != nil:
		return credential.DomainScope(entity.NewID[entity.DomainKind](*s.DomainID)), nil
	case s.ProjectID != nil:
		return credential.ProjectScope(entity.NewID[entity.ProjectKind](*s.ProjectID)), nil
	case s.UserID != nil:
		return credential.UserScope(entity.NewID[entity.UserKind](*s.UserID)), nil
	}
	return credential.Scope{}, registryapi.CredentialInvalidInput(op, "the scope names no domain, no project and no user")
}

func credentialCreateInput(in gen.CreateCredentialInput) (credential.CreateInput, error) {
	out := credential.CreateInput{Name: in.Name, Type: in.Type}
	var err error
	if out.Secret, err = rawOf(errcode.Create, "secret", in.Secret); err != nil {
		return out, err
	}
	if out.Settings, err = rawOf(errcode.Create, "settings", in.Settings); err != nil {
		return out, err
	}
	if in.Scope != nil {
		scope, err := credentialScope(errcode.Create, *in.Scope)
		if err != nil {
			return out, err
		}
		out.Scope = &scope
	}
	return out, nil
}

func credentialUpdateInput(in gen.UpdateCredentialInput) (credential.UpdateInput, error) {
	var out credential.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	settings, err := rawOf(errcode.Update, "settings", in.Settings)
	if err != nil {
		return out, err
	}
	if settings != nil {
		out.Settings = patch.Set(settings)
	}
	out.Secret, err = rawOf(errcode.Update, "secret", in.Secret)
	return out, err
}

func credentialOrders(keys []*gen.CredentialOrderBy) []query.Order[credential.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[credential.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field credential.OrderField
			dir   *gen.OrderDirection
		}{
			{credential.OrderCreatedAt, k.CreatedAt}, {credential.OrderUpdatedAt, k.UpdatedAt},
			{credential.OrderName, k.Name}, {credential.OrderType, k.Type},
		} {
			if e.dir != nil {
				out = append(out, query.Order[credential.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// plainCredentialFilter converts the filter of the credentials under a server, which names no
// relation.
func plainCredentialFilter(f gen.CredentialFilter) credential.Filter {
	out := credential.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Type: stringFilter(f.Type),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.CredentialState, lifecycle.State](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.DesiredState; s != nil {
		out.DesiredState = enumFilter[gen.CredentialDesiredState, lifecycle.DesiredState](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

// scopedCredentialFilter converts the filter of the scoped search.
func scopedCredentialFilter(f gen.ScopedCredentialFilter) (credential.Filter, error) {
	out := plainCredentialFilter(gen.CredentialFilter{
		EntityID: f.EntityID, Name: f.Name, Type: f.Type, DesiredState: f.DesiredState, State: f.State,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Namespaces = credentialNamespaceRelation(f.Namespaces)
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if out.And, err = nestedCredentialFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedCredentialFilters(f.Or); err != nil {
		return out, err
	}
	if out.Not, err = nestedCredentialFilters(f.Not); err != nil {
		return out, err
	}
	return out, nil
}

func nestedCredentialFilters(list []*gen.ScopedCredentialFilter) ([]credential.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]credential.Filter, len(list))
	for i, f := range list {
		c, err := scopedCredentialFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// credentialNodes is the batch function of the Credential loader: one bulk get of the
// credentials of keys, one node per key. A credential that is missing or unreadable is a nil
// node and no error.
func (r *Resolver) credentialNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.CredentialID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, credentialID(k.First))
		}
	}
	if len(want) == 0 || r.Credentials == nil {
		return out, nil
	}
	res, err := r.Credentials.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Credential, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = credentialNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// credentialContainerRegistryNodes is the batch function of the CredentialContainerRegistry
// loader: one bulk read of the pairs of keys. A pair that is not related, one with an end the
// caller cannot read, and a key that is not of a pair, is a nil node and no error.
func (r *Resolver) credentialContainerRegistryNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []credential.Link
	for _, k := range keys {
		if !k.isRow() {
			want = append(want, credentialLink(k.First, k.Second))
		}
	}
	if len(want) == 0 || r.Credentials == nil {
		return out, nil
	}
	res, err := r.Credentials.BulkGetLinks(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	type pair struct{ credential, registry uuid.UUID }
	found := make(map[pair]*gen.CredentialContainerRegistry, len(res.Successes))
	for _, l := range res.Successes {
		found[pair{l.CredentialID.UUID(), l.RegistryID.UUID()}] = credentialLinkNode(l)
	}
	for i, k := range keys {
		if n, ok := found[pair{k.First, k.Second}]; ok && !k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// registryCredentialList reads the page of the credentials under one server.
func (r *Resolver) registryCredentialList(ctx context.Context, registry uuid.UUID, filter *gen.CredentialFilter, orderBy []*gen.CredentialOrderBy, limit, offset *int) (*gen.CredentialPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := credential.RegistryListInput{
		Registries:  []entity.ContainerRegistryID{containerRegistryID(registry)},
		SearchInput: credential.SearchInput{Order: credentialOrders(orderBy), Page: page, Skip: pageSkip(ctx)},
	}
	if filter != nil {
		in.Filter = plainCredentialFilter(*filter)
	}
	res, err := r.Credentials.ListByRegistry(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return &gen.CredentialPage{Items: []*gen.Credential{}}, nil
	}
	return credentialPage(res.Successes[0].Page), nil
}

// credentialNamespaceList reads the page of the namespaces one credential reaches.
func (r *Resolver) credentialNamespaceList(ctx context.Context, id uuid.UUID, filter *gen.ContainerRegistryNamespaceFilter, orderBy []*gen.ContainerRegistryNamespaceOrderBy, limit, offset *int) (*gen.ContainerRegistryNamespacePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := registrynamespace.CredentialListInput{
		Credentials: []entity.CredentialID{credentialID(id)},
		SearchInput: registrynamespace.SearchInput{Order: containerRegistryNamespaceOrders(orderBy), Page: page, Skip: pageSkip(ctx)},
	}
	if filter != nil {
		if in.Filter, err = plainContainerRegistryNamespaceFilter(*filter); err != nil {
			return nil, err
		}
	}
	res, err := r.ContainerRegistryNamespaces.ListByCredential(ctx, in)
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	if len(res.Successes) == 0 {
		return &gen.ContainerRegistryNamespacePage{Items: []*gen.ContainerRegistryNamespace{}}, nil
	}
	return containerRegistryNamespacePage(res.Successes[0].Page), nil
}

func credentialNamespaceRelation(f *gen.ContainerRegistryNamespaceRelationFilter) *credential.NamespaceRelationFilter {
	if f == nil {
		return nil
	}
	out := &credential.NamespaceRelationFilter{Exists: f.Exists}
	for _, m := range []struct {
		dst **credential.NamespaceFilter
		src *gen.ContainerRegistryNamespaceFilter
	}{{&out.Some, f.Some}, {&out.Every, f.Every}, {&out.None, f.None}} {
		if m.src == nil {
			continue
		}
		c := credential.NamespaceFilter{
			EntityID: uuidFilter(m.src.EntityID), RegistryID: uuidFilter(m.src.RegistryID), Namespace: stringFilter(m.src.Namespace),
			HasWebhookSecret: m.src.HasWebhookSecret, IsGlobal: m.src.IsGlobal,
			CreatedAt: timeFilter(m.src.CreatedAt), UpdatedAt: timeFilter(m.src.UpdatedAt),
		}
		if st := m.src.State; st != nil {
			c.State = enumFilter[gen.ContainerRegistryNamespaceState, lifecycle.State](st.Equals, st.NotEquals, st.In, st.NotIn)
		}
		if st := m.src.DesiredState; st != nil {
			c.DesiredState = enumFilter[gen.ContainerRegistryNamespaceDesiredState, lifecycle.DesiredState](st.Equals, st.NotEquals, st.In, st.NotIn)
		}
		*m.dst = &c
	}
	return out
}
