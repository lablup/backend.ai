package namespacestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// RegistryLists is the answer of ListByRegistry: the page under each server it answered for,
// and the servers it did not, each with the reason.
type RegistryLists = query.Partial[entity.ContainerRegistryID, registrynamespace.RegistryList]

// ListByRegistry reads one page of the namespaces under each server of in.Registries in one
// statement: the filter, the order, the page and the skip apply to each server on its own. The
// permission is asked of each server (READ), and a namespace the acting user may not read is
// left out. A server the caller may not read is in Failed. A filter with no state condition
// returns the ready namespaces only. It reads from the standby when the standby replayed the
// write positions of the request and records no audit entry.
func (s *Store) ListByRegistry(ctx context.Context, in registrynamespace.RegistryListInput) (RegistryLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, registryListRead{s: s, in: in})
}

// registryListRead is the read of ListByRegistry.
type registryListRead struct {
	s  *Store
	in registrynamespace.RegistryListInput
}

func (registryListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: registrynamespace.ListRegistryNamespacesOperation()}
}

func (registryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r registryListRead) Parents() []entity.ContainerRegistryID { return r.in.Registries }

func (r registryListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := narrowing(r.in.Filter.EntityID)
	found, err := r.s.q.ListNamespaceIDsOfRegistries(ctx, tx, sqlgen.ListNamespaceIDsOfRegistriesParams{RegistryIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r registryListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryID, readable pipeline.Readable) ([]registrynamespace.RegistryList, error) {
	q, err := r.s.rows.forUser(ctx).SearchQuery(r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	if q.Where, err = readableCond(q.Where, readable, schema.ContainerRegistryNamespacesID); err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, r.s.searcher, tx, search.Partition[registrynamespace.Namespace, entity.ContainerRegistryID]{
		Parents:   parents,
		Column:    schema.ContainerRegistryNamespacesRegistryID,
		Query:     q,
		ParentKey: namespaceRegistry{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]registrynamespace.RegistryList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[registrynamespace.Namespace]{Items: []registrynamespace.Namespace{}}
		}
		out[i] = registrynamespace.RegistryList{RegistryID: p, Page: page}
	}
	return out, nil
}

// namespaceRegistry names the server of a namespace row of a partitioned search.
type namespaceRegistry struct{}

func (namespaceRegistry) ParentOf(n registrynamespace.Namespace) entity.ContainerRegistryID {
	return n.RegistryID
}

// CredentialLists is the answer of ListByCredential: the page under each credential it
// answered for, and the credentials it did not, each with the reason.
type CredentialLists = query.Partial[entity.CredentialID, registrynamespace.CredentialList]

// ListByCredential reads one page of the namespaces each credential of in.Credentials reaches:
// the filter, the order, the page and the skip apply to each credential on its own. The
// permission is asked of each credential (READ), and a namespace the acting user may not read
// is left out. A credential the caller may not read is in Failed. A filter with no state
// condition returns the ready namespaces only. It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) ListByCredential(ctx context.Context, in registrynamespace.CredentialListInput) (CredentialLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, credentialListRead{s: s, in: in})
}

// credentialListRead is the read of ListByCredential.
type credentialListRead struct {
	s  *Store
	in registrynamespace.CredentialListInput
}

func (credentialListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: registrynamespace.ListCredentialNamespacesOperation()}
}

func (credentialListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r credentialListRead) Parents() []entity.CredentialID { return r.in.Credentials }

func (r credentialListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.CredentialID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := narrowing(r.in.Filter.EntityID)
	found, err := r.s.q.ListNamespaceIDsOfCredentials(ctx, tx, sqlgen.ListNamespaceIDsOfCredentialsParams{CredentialIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, registrynamespace.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r credentialListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.CredentialID, readable pipeline.Readable) ([]registrynamespace.CredentialList, error) {
	q, err := r.s.rows.forUser(ctx).SearchQuery(r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	if q.Where, err = readableCond(q.Where, readable, schema.ContainerRegistryNamespacesID); err != nil {
		return nil, err
	}
	out := make([]registrynamespace.CredentialList, len(parents))
	for i, p := range parents {
		page, err := r.s.searcher.Scoped(ctx, tx, []entity.RuntimeID{p.Runtime()}, q)
		if err != nil {
			return nil, err
		}
		out[i] = registrynamespace.CredentialList{CredentialID: p, Page: page}
	}
	return out, nil
}
