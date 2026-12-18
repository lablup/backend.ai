package authproviderstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/authprovider/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// instanceRows is the auth_providers table as the standard operations see it:
// standard.Rows, standard.Edit, standard.Immediate, standard.Searchable and standard.Filler.
// The table has no state, so it has no soft delete, restore or purge request.
type instanceRows struct {
	s *Store
}

func (instanceRows) Type() entity.Type { return authprovider.Type() }

func (instanceRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               authprovider.GetOperation(),
		Update:            authprovider.UpdateOperation(),
		Purge:             authprovider.PurgeOperation(),
		BulkGet:           authprovider.BulkGetOperation(),
		PartialBulkUpdate: authprovider.PartialBulkUpdateOperation(),
		PartialBulkPurge:  authprovider.PartialBulkPurgeOperation(),
	}
}

func (instanceRows) ValidateIDs(op errcode.Operation, ids []entity.AuthProviderID) error {
	return authprovider.ValidateBulkIDs(op, ids)
}

// withChildren sets the secret fields, the group projects and the addresses of a row.
func (r instanceRows) withChildren(ctx context.Context, tx pgx.Tx, got sqlgen.AuthProvider) (authprovider.Instance, error) {
	v := toInstance(got)
	plain, err := r.s.decryptSecret(ctx, got.Secret)
	if err != nil {
		return authprovider.Instance{}, err
	}
	if v.SecretFields, err = authprovider.SecretFields(plain); err != nil {
		return authprovider.Instance{}, err
	}
	pairs, err := r.s.q.ListAuthProviderGroupProjects(ctx, tx, []uuid.UUID{got.ID.UUID()})
	if err != nil {
		return authprovider.Instance{}, db.TranslateError(err, authprovider.Type(), errcode.Read)
	}
	for _, p := range pairs {
		v.GroupProjects = append(v.GroupProjects, authprovider.GroupProject{Group: p.GroupValue, ProjectID: p.ProjectID})
	}
	// The addresser configures the plugin of the kind for each row it is given: a read of N rows
	// does N configurations and decrypts N secrets, and caches nothing.
	v.Addresses = r.s.addresser.Addresses(v.Kind, v.Slug, v.Settings, plain)
	return v, nil
}

func (r instanceRows) Read(ctx context.Context, tx pgx.Tx, id entity.AuthProviderID, op errcode.Operation) (authprovider.Instance, error) {
	got, err := r.s.q.GetAuthProvider(ctx, tx, id)
	if err != nil {
		return authprovider.Instance{}, db.TranslateError(err, authprovider.Type(), op)
	}
	return r.withChildren(ctx, tx, got)
}

// Lock reads the row and holds its lock until the end of the transaction.
func (r instanceRows) Lock(ctx context.Context, tx pgx.Tx, id entity.AuthProviderID, op errcode.Operation) (authprovider.Instance, error) {
	got, err := r.s.q.LockAuthProvider(ctx, tx, id)
	if err != nil {
		return authprovider.Instance{}, db.TranslateError(err, authprovider.Type(), op)
	}
	return r.withChildren(ctx, tx, got)
}

func (r instanceRows) PurgeRow(id entity.AuthProviderID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (instanceRows) Updatable(authprovider.Instance) error { return nil }

func (r instanceRows) UpdateRow(id entity.AuthProviderID, in authprovider.UpdateInput) row.Updater[authprovider.Instance] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (instanceRows) SearchOp() rbac.GlobalOp { return authprovider.SearchOperation() }

func (r instanceRows) Searcher() *search.Searcher[authprovider.Instance] { return r.s.searcher }

func (r instanceRows) SearchQuery(in authprovider.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: instanceColumns(), Skip: in.Skip}, nil
}

// Fill sets the secret fields, the group projects and the addresses of the instances of a page,
// with one statement for the secrets and one for the group projects. The secret is read to be
// decrypted here and goes no further, so each page costs one decryption per instance that has a
// secret.
func (r instanceRows) Fill(ctx context.Context, tx pgx.Tx, items []authprovider.Instance) error {
	ids := make([]uuid.UUID, len(items))
	for i, v := range items {
		ids[i] = v.ID.UUID()
	}
	secrets, err := r.s.q.ListAuthProviderSecrets(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, authprovider.Type(), errcode.Search)
	}
	plains := make(map[entity.AuthProviderID]json.RawMessage, len(secrets))
	for _, sr := range secrets {
		plain, err := r.s.decryptSecret(ctx, sr.Secret)
		if err != nil {
			return err
		}
		plains[sr.ID] = plain
	}
	pairs, err := r.s.q.ListAuthProviderGroupProjects(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, authprovider.Type(), errcode.Search)
	}
	projects := make(map[entity.AuthProviderID][]authprovider.GroupProject, len(items))
	for _, p := range pairs {
		projects[p.AuthProviderID] = append(projects[p.AuthProviderID], authprovider.GroupProject{Group: p.GroupValue, ProjectID: p.ProjectID})
	}
	for i := range items {
		it := &items[i]
		plain := plains[it.ID]
		if it.SecretFields, err = authprovider.SecretFields(plain); err != nil {
			return err
		}
		if list, ok := projects[it.ID]; ok {
			it.GroupProjects = list
		}
		it.Addresses = r.s.addresser.Addresses(it.Kind, it.Slug, it.Settings, plain)
	}
	return nil
}
