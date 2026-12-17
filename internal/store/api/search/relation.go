package search

import (
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Link is one step of a relation: the rows of the table of Child whose Child column equals the
// Parent column of the table before it. The first step's Parent is a column of the Spec table.
//
//	to-many   Child is the foreign key of the child table, Parent the id of the row
//	to-one    Child is the id of the target table, Parent the foreign key column of the row
//	two steps a second Link whose Parent is a column of the first Link's table
//
// Where is a condition on the columns of the table of the step (the entity type of a
// virtual_entities row). Each step reads its table under its own alias, so a path may pass the
// same table twice (project, virtual_entities, entity_memberships, virtual_entities, users), or
// the Spec table again (a to-one relation of an entity to its own table).
type Link struct {
	Child  schema.AnyCol
	Parent schema.AnyCol
	Where  Cond
	// ID is the id column of the table of the step. A condition under the step may use Exists
	// or Labels (the labels of the row) when it is set; without it they are invalid.
	ID schema.AnyCol
}

// Reach matches the rows from which the chain of links reaches a row that matches where: one
// nested EXISTS for each link, where on the row of the last link. A zero where matches any row
// the chain reaches. Without a link it is an invalid condition.
func Reach(links []Link, where Cond) Cond {
	if len(links) == 0 {
		return Invalid("Reach needs at least one link")
	}
	out := where
	for i := len(links) - 1; i >= 0; i-- {
		l := links[i]
		if l.Child == nil || l.Parent == nil {
			return Invalid("a link needs a child and a parent column")
		}
		var id schema.Column
		if l.ID != nil {
			id = l.ID.Name()
		}
		out = Cond{
			kind: condExists, chain: true, id: id,
			table: l.Child.Table(), join: l.Child.Name(),
			parentTable: l.Parent.Table(), parent: l.Parent.Name(),
			subs: []Cond{And(l.Where, out)},
		}
	}
	return out
}

// Relation is a relation of an entity registered with its links and the condition of its filter
// F on the columns of the last table. An entity registers each relation once, in its store.
type Relation[F any] struct {
	links []Link
	cond  func(F) Cond
}

// NewRelation registers a relation: the links from the Spec table to the related table and the
// function that turns a filter on the related rows into a condition on its columns.
func NewRelation[F any](cond func(F) Cond, links ...Link) Relation[F] {
	return Relation[F]{links: links, cond: cond}
}

// Cond turns the filter of a relation into a condition: some is a Reach, none its negation,
// every the negation of a Reach to the rows that do not match (a row with no related row
// satisfies it, a row whose foreign key is NULL too) and exists tells whether the chain reaches
// a row at all. A mode with no condition, and a filter that sets no mode, are invalid.
func (r Relation[F]) Cond(f query.Relation[F]) Cond {
	one := func(m *F) Cond {
		c := r.cond(*m)
		if c.kind == condNone && c.msg == "" {
			return Invalid("some, every and none of a relation filter need at least one condition")
		}
		return c
	}
	var cs []Cond
	if f.Some != nil {
		cs = append(cs, Reach(r.links, one(f.Some)))
	}
	if f.None != nil {
		cs = append(cs, Not(Reach(r.links, one(f.None))))
	}
	if f.Every != nil {
		cs = append(cs, Not(Reach(r.links, Not(one(f.Every)))))
	}
	if f.Exists != nil {
		has := Reach(r.links, Cond{})
		if !*f.Exists {
			has = Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return Invalid("a relation filter needs one of some, every, none and exists")
	}
	return And(cs...)
}
