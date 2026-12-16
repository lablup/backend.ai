package credentialstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// maxNamespaces is the number of namespaces a namespace condition of a credential search may
// name. A condition that names more is invalid.
const maxNamespaces = 1000

// namespaceKey names the namespaces a matching mode of a filter resolves to. Negated is the
// namespaces that do not match the filter, which every needs.
type namespaceKey struct {
	filter  *credential.NamespaceFilter
	negated bool
}

// resolvedNamespaces holds the ids of the namespaces of each matching mode of a filter. The
// credential table has no column of a namespace, so the search reads these ids first.
type resolvedNamespaces map[namespaceKey][]entity.ContainerRegistryNamespaceID

// namespaceScanner reads the id of a namespace.
type namespaceScanner struct{}

func (namespaceScanner) Scan(r search.Row) (entity.ContainerRegistryNamespaceID, error) {
	var id entity.ContainerRegistryNamespaceID
	err := r.Scan(&id)
	return id, err
}

// resolveNamespaces reads the namespaces of the namespace conditions of the filter and of the
// filters nested in it.
func (s *Store) resolveNamespaces(ctx context.Context, tx pgx.Tx, f credential.Filter, out resolvedNamespaces) error {
	if r := f.Namespaces; r != nil {
		for _, m := range []struct {
			f       *credential.NamespaceFilter
			negated bool
		}{{r.Some, false}, {r.None, false}, {r.Every, true}} {
			if m.f == nil || m.f.IsEmpty() {
				continue
			}
			ids, err := s.matchingNamespaces(ctx, tx, *m.f, m.negated)
			if err != nil {
				return err
			}
			out[namespaceKey{filter: m.f, negated: m.negated}] = ids
		}
	}
	for _, list := range [][]credential.Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if err := s.resolveNamespaces(ctx, tx, n, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchingNamespaces reads the ids of the namespaces a credential links that match the
// filter, or those that do not when negated, in one statement. More than maxNamespaces is
// invalid.
func (s *Store) matchingNamespaces(ctx context.Context, tx pgx.Tx, f credential.NamespaceFilter, negated bool) ([]entity.ContainerRegistryNamespaceID, error) {
	where := namespaceChildCond(f)
	if negated {
		where = search.Not(where)
	}
	linked := search.Exists(schema.ContainerRegistryCredentialNamespacesNamespaceID, search.And())
	limit := maxNamespaces + 1
	res, err := s.namespaces.Global(ctx, tx, search.Query{
		Where:   search.And(where, namespaceReady(f), linked),
		Page:    query.Page{Limit: &limit},
		Columns: []schema.AnyCol{schema.ContainerRegistryNamespacesID},
		Skip:    query.Skip{Total: true},
	})
	if err != nil {
		return nil, err
	}
	if len(res.Items) > maxNamespaces {
		msg := "the namespace condition names too many namespaces; narrow it"
		if negated {
			msg = "the every condition counts the namespaces that do not match, and they are too many; narrow it"
		}
		return nil, errcode.NewEntity(credential.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
	}
	return res.Items, nil
}

// namespaceChildCond is the condition of a matching mode on the namespaces. A mode with no
// condition is invalid.
func namespaceChildCond(f credential.NamespaceFilter) search.Cond {
	if f.IsEmpty() {
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	}
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesID, *f.EntityID))
	}
	if f.RegistryID != nil {
		cs = append(cs, uuidCond(schema.ContainerRegistryNamespacesRegistryID, *f.RegistryID))
	}
	if f.Namespace != nil {
		cs = append(cs, search.Match(schema.ContainerRegistryNamespacesNamespace, *f.Namespace))
	}
	if f.HasWebhookSecret != nil {
		has := search.Not(search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash))
		if !*f.HasWebhookSecret {
			has = search.IsNull(schema.ContainerRegistryNamespacesWebhookSecretHash)
		}
		cs = append(cs, has)
	}
	if f.IsGlobal != nil {
		cs = append(cs, search.Eq(schema.ContainerRegistryNamespacesIsGlobal, *f.IsGlobal))
	}
	if f.State != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesState, f.State, false))
	}
	if f.DesiredState != nil {
		cs = append(cs, enumCond(schema.ContainerRegistryNamespacesDesiredState, f.DesiredState, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.ContainerRegistryNamespacesUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// namespaceReady limits the namespaces of a filter that names no state to the ready ones.
func namespaceReady(f credential.NamespaceFilter) search.Cond {
	if f.State != nil {
		return search.Cond{}
	}
	return search.Eq(schema.ContainerRegistryNamespacesState, string(lifecycle.StateReady))
}

// namespaceRelationCond turns the condition of a credential search on the namespaces it reaches
// into a condition on the credential: some is an Exists of a link to a matching namespace, none
// its negation, every the negation of an Exists of a link to a namespace that does not match,
// so a credential that reaches no namespace satisfies it, and exists tells whether it reaches
// a namespace at all.
func namespaceRelationCond(r credential.NamespaceRelationFilter, ids resolvedNamespaces) search.Cond {
	join := schema.ContainerRegistryCredentialNamespacesCredentialID
	reaches := func(f *credential.NamespaceFilter, negated bool) search.Cond {
		if f.IsEmpty() {
			return search.Invalid("some, every and none of a relation filter need at least one condition")
		}
		return search.Exists(join, search.In(schema.ContainerRegistryCredentialNamespacesNamespaceID, ids[namespaceKey{filter: f, negated: negated}]))
	}
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, reaches(r.Some, false))
	}
	if r.None != nil {
		cs = append(cs, search.Not(reaches(r.None, false)))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(reaches(r.Every, true)))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}
