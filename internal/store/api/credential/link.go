package credentialstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/credential/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Link makes a credential serve a container registry server. The permission is asked of both
// ends. A credential or a server that does not exist is not found. A credential or a server
// whose purge is requested or under way, a credential that serves a server already, and a
// server of a type that does not take the kind of the credential (invalid input) are refused.
func (s *Store) Link(ctx context.Context, item credential.Link) (credential.Link, error) {
	return pipeline.Write(ctx, s.std.Pipeline, linkWrite{s: s, item: item, unlink: false})
}

// Unlink ends the service of a credential to a container registry server and answers the pair
// it removed. The permission is asked of both ends. A pair that is not related is not found.
func (s *Store) Unlink(ctx context.Context, item credential.Link) (credential.Link, error) {
	return pipeline.Write(ctx, s.std.Pipeline, linkWrite{s: s, item: item, unlink: true})
}

// linkWrite is the write of Link and Unlink.
type linkWrite struct {
	s      *Store
	item   credential.Link
	unlink bool
}

func (w linkWrite) op() rbac.RelationOp {
	if w.unlink {
		return credential.UnlinkOperation()
	}
	return credential.LinkOperation()
}

func (w linkWrite) Requirement() rbac.Requirement {
	ends := w.item.Ends()
	return rbac.RelationRequirement{Op: w.op(), Ends: ends[:]}
}

func (w linkWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (credential.Link, error) {
	code := w.op().CodeOperation
	ends, err := w.s.checkLinkEnds(ctx, tx, code, w.item)
	if err != nil {
		return w.item, err
	}
	if w.unlink {
		deleted, err := row.PurgeRelation(ctx, w.s.graph, tx, linkPurge{s: w.s, code: code, item: w.item})
		if err != nil {
			return w.item, err
		}
		if !deleted {
			return w.item, credential.NotLinked(code)
		}
		return w.item, nil
	}
	if err := checkKindAccepted(ends); err != nil {
		return w.item, err
	}
	inserted, err := row.CreateRelation(ctx, w.s.graph, tx, linkCreate{s: w.s, code: code, item: w.item})
	if err != nil {
		return w.item, err
	}
	if !inserted {
		return w.item, w.s.linkConflict(ctx, tx, w.item)
	}
	return w.item, nil
}

// linkConflict is the conflict of a link that inserted no row: the credential serves the
// server already, or it serves another one.
func (s *Store) linkConflict(ctx context.Context, tx pgx.Tx, item credential.Link) error {
	serving, found, err := db.Optional(s.q.GetCredentialLink(ctx, tx, item.CredentialID))
	if err != nil {
		return db.TranslateError(err, credential.Type(), errcode.Create)
	}
	if found && serving == item.RegistryID {
		return credential.AlreadyLinked()
	}
	return credential.ServesAnother()
}

// linkEnds are the rows of the two ends of a link.
type linkEnds struct {
	cred sqlgen.Credential
	reg  sqlgen.ShareContainerRegistryOfLinkRow
}

// checkLinkEnds returns NotFound for a credential or a server that does not exist and a
// conflict for one whose purge is requested or under way. It locks the credential and holds a
// share lock on the server, so their purge waits for the link. A unlink accepts a purged end.
func (s *Store) checkLinkEnds(ctx context.Context, tx pgx.Tx, code errcode.Operation, item credential.Link) (linkEnds, error) {
	var ends linkEnds
	cred, found, err := db.Optional(s.q.LockCredential(ctx, tx, item.CredentialID))
	if err != nil {
		return ends, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return ends, credential.CredentialNotFound(code, item.CredentialID)
	}
	reg, found, err := db.Optional(s.q.ShareContainerRegistryOfLink(ctx, tx, item.RegistryID))
	if err != nil {
		return ends, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return ends, credential.RegistryNotFound(code, item.RegistryID)
	}
	ends = linkEnds{cred: cred, reg: reg}
	if code == errcode.Purge {
		return ends, nil
	}
	if err := credential.CheckCredentialLinkable(code, lifecycle.State(cred.State), lifecycle.DesiredState(cred.DesiredState.String)); err != nil {
		return ends, err
	}
	return ends, credential.CheckRegistryLinkable(code, lifecycle.State(reg.State), lifecycle.DesiredState(reg.DesiredState.String))
}

// checkKindAccepted returns invalid input when the type of the server does not take the kind of
// the credential.
func checkKindAccepted(ends linkEnds) error {
	types, _, err := containerregistry.CredentialTypesOf(ends.reg.Type)
	if err != nil {
		return err
	}
	return credential.CheckKindAccepted(ends.cred.Type, ends.reg.Type, types)
}

// linkCreate is the row.RelationCreator of one row of container_registry_credentials. The
// credential is the scope and the server the target.
type linkCreate struct {
	s    *Store
	code errcode.Operation
	item credential.Link
}

func (c linkCreate) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.s.q.InsertCredentialLink(ctx, tx, sqlgen.InsertCredentialLinkParams{CredentialID: c.item.CredentialID, RegistryID: c.item.RegistryID})
	if err != nil {
		return false, db.TranslateError(err, credential.Type(), c.code)
	}
	return n == 1, nil
}

func (c linkCreate) Pair() row.Pair {
	return row.Pair{Scope: c.item.CredentialID.Runtime(), Target: c.item.RegistryID.Runtime()}
}

func (linkCreate) Preconditions() []row.Precondition { return nil }

// linkPurge is the row.RelationPurger of the same row.
type linkPurge struct {
	s    *Store
	code errcode.Operation
	item credential.Link
}

func (p linkPurge) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteCredentialLink(ctx, tx, sqlgen.DeleteCredentialLinkParams{CredentialID: p.item.CredentialID, RegistryID: p.item.RegistryID})
	if err != nil {
		return false, db.TranslateError(err, credential.Type(), p.code)
	}
	return n == 1, nil
}

func (p linkPurge) Pair() row.Pair {
	return row.Pair{Scope: p.item.CredentialID.Runtime(), Target: p.item.RegistryID.Runtime()}
}

func (linkPurge) Conflicts() []row.Conflict { return nil }

// Links is the answer of BulkGetLinks: the pairs it answered for and the pairs it did not,
// each with the reason.
type Links = query.Partial[credential.Link, credential.Link]

// BulkGetLinks reads the relation of each pair named. The permission is asked of both ends of
// each pair, and a pair with a refused end, or that is not related, is in Failed with
// Forbidden or NotFound. It reads from the primary and records no audit entry.
func (s *Store) BulkGetLinks(ctx context.Context, items []credential.Link) (Links, error) {
	return pipeline.ReadBulk(ctx, s.std.Pipeline, bulkGetLinks{pairs: items, s: s})
}

type bulkGetLinks struct {
	pairs []credential.Link
	s     *Store
}

func (b bulkGetLinks) Items() []credential.Link { return b.pairs }

func (bulkGetLinks) Targets(item credential.Link) []entity.RuntimeID {
	ends := item.Ends()
	return ends[:]
}

func (bulkGetLinks) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: credential.BulkGetLinksOperation(), Kind: rbac.BulkRelations}
}

func (bulkGetLinks) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (b bulkGetLinks) Read(ctx context.Context, tx pgx.Tx, item credential.Link) (credential.Link, error) {
	code := credential.BulkGetLinksOperation().CodeOperation
	registry, found, err := db.Optional(b.s.q.GetCredentialLink(ctx, tx, item.CredentialID))
	if err != nil {
		return item, db.TranslateError(err, credential.Type(), code)
	}
	if !found || registry != item.RegistryID {
		return item, credential.NotLinked(code)
	}
	return item, nil
}

// RegistryLists is the answer of ListByRegistry: the page under each server it answered for,
// and the servers it did not, each with the reason.
type RegistryLists = query.Partial[entity.ContainerRegistryID, credential.RegistryList]

// ListByRegistry reads one page of the credentials that serve each server of in.Registries:
// the filter, the order, the page and the skip apply to each server on its own. The permission
// is asked of each server (READ), and a credential the acting user may not read is left out. A
// server the caller may not read is in Failed. A filter with no state condition returns the
// ready credentials only. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *Store) ListByRegistry(ctx context.Context, in credential.RegistryListInput) (RegistryLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, registryListRead{s: s, in: in})
}

// registryListRead is the read of ListByRegistry.
type registryListRead struct {
	s  *Store
	in credential.RegistryListInput
}

func (registryListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: credential.ListRegistryCredentialsOperation()}
}

func (registryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r registryListRead) Parents() []entity.ContainerRegistryID { return r.in.Registries }

func (r registryListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	only, except := narrowing(r.in.Filter.EntityID)
	found, err := r.s.q.ListCredentialIDsOfRegistries(ctx, tx, sqlgen.ListCredentialIDsOfRegistriesParams{RegistryIds: ids, Included: only, Excluded: except})
	if err != nil {
		return nil, db.TranslateError(err, credential.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r registryListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryID, readable pipeline.Readable) ([]credential.RegistryList, error) {
	q, err := r.s.searchQuery(ctx, tx, r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	if !readable.All {
		ids := make([]entity.CredentialID, 0, len(readable.IDs))
		for _, id := range readable.IDs {
			cid, err := entity.As[entity.CredentialKind](id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, cid)
		}
		q.Where = search.And(q.Where, search.In(schema.CredentialsID, ids))
	}
	out := make([]credential.RegistryList, len(parents))
	for i, p := range parents {
		res, err := r.s.searcher.Scoped(ctx, tx, []entity.RuntimeID{p.Runtime()}, q)
		if err != nil {
			return nil, err
		}
		page, err := r.s.fill(ctx, tx, res)
		if err != nil {
			return nil, err
		}
		out[i] = credential.RegistryList{RegistryID: p, Page: page}
	}
	return out, nil
}

// narrowing returns the ids an id filter of a list names, so the targets the gate checks are
// only the candidates the filter can keep: the ids it asks for (empty for all) and the ids it
// excludes, never nil (a nil array is NULL in SQL). The filter still applies in the page
// statement.
func narrowing(f *query.UUIDFilter) (only, except []uuid.UUID) {
	only, except = []uuid.UUID{}, []uuid.UUID{}
	if f == nil {
		return only, except
	}
	switch {
	case f.Equals != nil:
		only = []uuid.UUID{*f.Equals}
	case len(f.In) > 0:
		only = f.In
	}
	if f.NotEquals != nil {
		except = append(except, *f.NotEquals)
	}
	except = append(except, f.NotIn...)
	return only, except
}
