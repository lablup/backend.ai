package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/sshkeyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
)

// sshKeyTypeName is the GraphQL type name of an SSH key, the type name of its Relay id.
const sshKeyTypeName = "SSHKey"

// sshKeyResolvers is the part of the Resolver the SSHKey resolvers read: its Ops and its node
// loader.
type sshKeyResolvers struct {
	// SSHKeys runs the operations of the SSH key. The slot of the entity sets it.
	SSHKeys sshkeyapi.Ops
}

// UseSSHKeys sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseSSHKeys(ops sshkeyapi.Ops) { r.SSHKeys = ops }

func (*sshKeyResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[sshKeyTypeName] = dataloadgen.NewLoader(r.sshKeyNodes, opts...)
}

func sshKeyID(id uuid.UUID) entity.SSHKeyID { return entity.NewFieldID[entity.SSHKeyKind](id) }

func sshKeyNode(k sshkey.SSHKey) *gen.SSHKey {
	return &gen.SSHKey{
		ID: compat.EncodeRelayID(sshKeyTypeName, k.ID.UUID()), FieldID: k.ID.UUID(), UserID: k.UserID.UUID(),
		PublicKey: k.PublicKey, IsDefault: k.IsDefault, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
}

func sshKeyPage(res query.Result[sshkey.SSHKey]) *gen.SSHKeyPage {
	out := &gen.SSHKeyPage{Items: make([]*gen.SSHKey, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, sshKeyNode(k))
	}
	return out
}

func sshKeyOrders(keys []*gen.SSHKeyOrderBy) []query.Order[sshkey.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[sshkey.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[sshkey.OrderField]{Field: sshkey.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[sshkey.OrderField]{Field: sshkey.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

// sshKeyFilterOf converts the conditions the plain and the scoped filter share.
func sshKeyFilterOf(fieldID, userID *gen.UUIDFilter, isDefault *bool, createdAt, updatedAt *gen.DateTimeFilter) sshkey.Filter {
	return sshkey.Filter{
		FieldID: uuidFilter(fieldID), UserID: uuidFilter(userID), IsDefault: isDefault,
		CreatedAt: timeFilter(createdAt), UpdatedAt: timeFilter(updatedAt),
	}
}

func sshKeyScopedFilter(f gen.ScopedSSHKeyFilter) sshkey.Filter {
	out := sshKeyFilterOf(f.FieldID, f.UserID, f.IsDefault, f.CreatedAt, f.UpdatedAt)
	nest := func(list []*gen.ScopedSSHKeyFilter) []sshkey.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]sshkey.Filter, len(list))
		for i, c := range list {
			res[i] = sshKeyScopedFilter(*c)
		}
		return res
	}
	out.And, out.Or, out.Not = nest(f.And), nest(f.Or), nest(f.Not)
	return out
}

// sshKeySearchInput builds the search input of the arguments the three searches share.
func sshKeySearchInput(ctx context.Context, filter *gen.ScopedSSHKeyFilter, orderBy []*gen.SSHKeyOrderBy, limit, offset *int) (sshkey.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return sshkey.SearchInput{}, err
	}
	in := sshkey.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = sshKeyScopedFilter(*filter)
	}
	if orderBy != nil {
		in.Order = sshKeyOrders(orderBy)
	}
	return in, nil
}

// sshKeyNodes is the batch function of the SSHKey node loader: one BulkGet for all the keys.
// A key that is missing or unreadable, and a key that is not of a row, is a nil node and no error.
func (r *Resolver) sshKeyNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.SSHKeyID
	seen := map[uuid.UUID]bool{}
	for _, k := range keys {
		if k.isRow() && !seen[k.First] {
			seen[k.First] = true
			want = append(want, sshKeyID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.SSHKeys.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.SSHKey, len(res.Successes))
	for _, k := range res.Successes {
		found[k.ID.UUID()] = sshKeyNode(k)
	}
	for i, k := range keys {
		if n, ok := found[k.First]; ok && k.isRow() {
			out[i] = n
		}
	}
	return out, nil
}

// sshKeysOf reads one page of the keys of the user: the scoped search with one user.
func (r *Resolver) sshKeysOf(ctx context.Context, user uuid.UUID, filter *gen.SSHKeyFilter, orderBy []*gen.SSHKeyOrderBy, limit, offset *int) (*gen.SSHKeyPage, error) {
	var scoped *gen.ScopedSSHKeyFilter
	if filter != nil {
		scoped = &gen.ScopedSSHKeyFilter{
			FieldID: filter.FieldID, UserID: filter.UserID, IsDefault: filter.IsDefault,
			CreatedAt: filter.CreatedAt, UpdatedAt: filter.UpdatedAt,
		}
	}
	in, err := sshKeySearchInput(ctx, scoped, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	res, err := r.SSHKeys.ScopedSearch(ctx, sshkey.ScopedSearchInput{UserIDs: []entity.UserID{userID(user)}, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return sshKeyPage(res), nil
}
