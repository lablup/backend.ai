package storagebackendstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func uuidCond[T comparable](col schema.Col[T], f query.UUIDFilter, nullable bool, conv func(uuid.UUID) T) search.Cond {
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = search.Eq(col, conv(id))
		}
		return search.Or(cs...)
	}
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, conv(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, conv(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// idCond turns a UUID filter on the typed id column col into a condition. A column that may be
// NULL (nullable) matches a not condition on its NULL rows too.
func idCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	conv := entity.NewID[K]
	return uuidCond(col, f, nullable, conv)
}

// rawCond turns a UUID filter on the uuid column col into a condition.
func rawCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	return uuidCond(col, f, false, func(u uuid.UUID) uuid.UUID { return u })
}

// allConds maps each filter of a list to its condition.
func allConds[F any](fs []F, cond func(F) search.Cond) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = cond(f)
	}
	return out
}
