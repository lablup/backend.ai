package ingressaccesstokenstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingressfrontend.TokenFilter] {
	return search.FilterSpec[ingressfrontend.TokenFilter]{
		Fields: []search.Field[ingressfrontend.TokenFilter]{
			func(f ingressfrontend.TokenFilter) search.Cond { return idCond(f.ID) },
			func(f ingressfrontend.TokenFilter) search.Cond {
				if f.ExpiresAt == nil {
					return search.Cond{}
				}
				return search.TimeNullable(schema.IngressAccessTokensExpiresAt, *f.ExpiresAt)
			},
			search.TimeField(schema.IngressAccessTokensCreatedAt, func(f ingressfrontend.TokenFilter) *query.TimeFilter { return f.CreatedAt }),
			func(f ingressfrontend.TokenFilter) search.Cond { return userCond(f.HasUser) },
		},
		Nested: func(f ingressfrontend.TokenFilter) search.Nested[ingressfrontend.TokenFilter] {
			return search.Nested[ingressfrontend.TokenFilter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// userCond is the condition that a token records a user, or that it records none.
func userCond(has *bool) search.Cond {
	if has == nil {
		return search.Cond{}
	}
	none := search.IsNull(schema.IngressAccessTokensUserID)
	if *has {
		return search.Not(none)
	}
	return none
}

// idCond is the condition of the id, a field id that search.UUIDField does not take.
func idCond(f *query.UUIDFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(id uuid.UUID) search.Cond {
		return search.Eq(schema.IngressAccessTokensID, entity.NewFieldID[ingressfrontendid.AccessTokenKind](id))
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = eq(id)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}
