package sessionsrest

import (
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// relationIn has the fields of a generated relation filter on the filter I of one related row.
type relationIn[I any] struct {
	Every  *I
	Exists *bool
	None   *I
	Some   *I
}

// relationOf converts a relation filter: conv converts the filter of one mode.
func relationOf[I, O any](f relationIn[I], conv func(I) O) *query.Relation[O] {
	out := &query.Relation[O]{Exists: f.Exists}
	for _, e := range []struct {
		in  *I
		out **O
	}{{f.Some, &out.Some}, {f.Every, &out.Every}, {f.None, &out.None}} {
		if e.in == nil {
			continue
		}
		c := conv(*e.in)
		*e.out = &c
	}
	return out
}

// kernelGroupEnvironRelation converts a filter on the environment variables of the kernel
// groups of a session. A nil filter is nil.
func kernelGroupEnvironRelation(f *gen.KernelGroupEnvironRelationFilter) *query.Relation[session.KernelGroupEnvironFilter] {
	if f == nil {
		return nil
	}
	return relationOf(relationIn[gen.KernelGroupEnvironFilter](*f), func(e gen.KernelGroupEnvironFilter) session.KernelGroupEnvironFilter {
		return session.KernelGroupEnvironFilter{ID: uuidFilter(e.Id), Key: stringFilter(e.Key)}
	})
}

// kernelGroupResourceSlotRelation converts a filter on the resource slots of the kernel groups of
// a session. A nil filter is nil.
func kernelGroupResourceSlotRelation(f *gen.KernelGroupResourceSlotRelationFilter) *query.Relation[session.KernelGroupResourceSlotFilter] {
	if f == nil {
		return nil
	}
	return relationOf(relationIn[gen.KernelGroupResourceSlotFilter](*f), func(r gen.KernelGroupResourceSlotFilter) session.KernelGroupResourceSlotFilter {
		return session.KernelGroupResourceSlotFilter{
			ID: uuidFilter(r.Id), SlotName: stringFilter(r.SlotName), Quantity: restfilter.Decimal((*restfilter.DecimalInput)(r.Quantity)),
		}
	})
}
