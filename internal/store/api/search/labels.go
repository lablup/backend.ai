package search

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Labels turns the condition of a search on the labels of an entity into a condition on the
// row of the entity: some is an Exists, none its negation, every the negation of an Exists
// of the labels that do not match, so an entity with no label satisfies it, and exists tells
// whether there is a label at all. A matching mode with no condition, and a filter that sets
// no mode, are invalid.
//
// The entity type is the type of the rows of the search. The labels are those of the row id
// (the ID column of the Spec). The condition adds no permission check: the search is
// already limited to the entities the acting user may read, and a label is read with its
// entity.
func Labels(typ entity.Type, f query.EntityLabelRelationFilter) Cond {
	if typ == "" {
		return Invalid("a label filter needs the entity type")
	}
	join := schema.EntityLabelsEntityID
	own := Eq(schema.EntityLabelsEntityType, string(typ))
	var cs []Cond
	if f.Some != nil {
		cs = append(cs, Exists(join, And(own, labelChildCond(*f.Some))))
	}
	if f.None != nil {
		cs = append(cs, Not(Exists(join, And(own, labelChildCond(*f.None)))))
	}
	if f.Every != nil {
		cs = append(cs, Not(Exists(join, And(own, Not(labelChildCond(*f.Every))))))
	}
	if f.Exists != nil {
		has := Exists(join, own)
		if !*f.Exists {
			has = Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return Invalid("a label filter needs one of some, every, none and exists")
	}
	return And(cs...)
}

// labelChildCond is the condition of a matching mode of a label filter. A mode with no
// condition is invalid.
func labelChildCond(f query.EntityLabelFilter) Cond {
	if f.IsEmpty() {
		return Invalid("some, every and none of a label filter need at least one condition")
	}
	return LabelFilter(f)
}

// LabelFilter turns a filter of labels into a condition on the columns of entity_labels: the
// conditions that are set apply together to the same row. A condition with no operator is
// invalid.
func LabelFilter(f query.EntityLabelFilter) Cond {
	var cs []Cond
	if f.Key != nil {
		cs = append(cs, Match(schema.EntityLabelsKey, *f.Key))
	}
	if f.Value != nil {
		cs = append(cs, Match(schema.EntityLabelsValue, *f.Value))
	}
	if f.EntityType != nil {
		cs = append(cs, Match(schema.EntityLabelsEntityType, *f.EntityType))
	}
	if f.EntityID != nil {
		cs = append(cs, uuidFilter(schema.EntityLabelsEntityID, *f.EntityID))
	}
	if f.FieldID != nil {
		cs = append(cs, uuidFilter(schema.EntityLabelsID, *f.FieldID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, Time(schema.EntityLabelsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, Time(schema.EntityLabelsUpdatedAt, *f.UpdatedAt))
	}
	return And(cs...)
}

// uuidFilter turns a UUID filter on a uuid column that is never NULL into a condition. A
// filter with no operator is invalid.
func uuidFilter(col schema.Col[uuid.UUID], f query.UUIDFilter) Cond {
	var cs []Cond
	if f.Equals != nil {
		cs = append(cs, Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, Not(Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, Or(eqAll(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, Not(Or(eqAll(col, f.NotIn)...)))
	}
	if len(cs) == 0 {
		return Invalid("a UUID filter needs at least one operator")
	}
	return And(cs...)
}

func eqAll(col schema.Col[uuid.UUID], ids []uuid.UUID) []Cond {
	out := make([]Cond, len(ids))
	for i, id := range ids {
		out[i] = Eq(col, id)
	}
	return out
}
