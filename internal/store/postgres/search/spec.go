package search

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
)

// DefaultMaxLimit is the page size limit of a Spec that sets no WithMaxLimit.
const DefaultMaxLimit = 100

// Errors of a misuse of the frame. They are not caused by a request.
var (
	ErrScopeMissing     = errors.New("scoped search needs at least one scope")
	ErrScopeUnsupported = errors.New("the spec has no column for the scope entity type")
	ErrColumnsMissing   = errors.New("the query selects no column")
	ErrForeignColumn    = errors.New("a column of another table")
)

func foreignColumn(t schema.Table, c schema.Column, want schema.Table) error {
	return fmt.Errorf("%w: %s.%s where the table is %s", ErrForeignColumn, t, c, want)
}

// Ref is a column of a table: the table of the Spec or a table of its Joins. Nullable
// marks a column that may hold NULL: an order by it puts the NULL rows last.
type Ref struct {
	Table    schema.Table
	Column   schema.Column
	Nullable bool
}

// Col returns the Ref of the column c.
func Col(c schema.AnyCol) Ref { return Ref{Table: c.Table(), Column: c.Name()} }

// NullableCol returns the Ref of the nullable column c.
func NullableCol(c schema.AnyCol) Ref {
	return Ref{Table: c.Table(), Column: c.Name(), Nullable: true}
}

// Join reaches a to-one relation for ordering: the rows of the table of Remote whose Remote
// column equals the Local column of the Spec table, joined with LEFT JOIN. Remote must be
// unique.
type Join struct {
	Local  schema.AnyCol
	Remote schema.AnyCol
}

func (j Join) table() schema.Table { return j.Remote.Table() }

// Spec describes the table of one entity for the search frame. Build it with NewSpec.
type Spec struct {
	table     schema.Table
	entity    entity.Type
	id        schema.AnyCol
	createdAt schema.AnyCol
	maxLimit  int
	scopes    map[entity.Type]schema.AnyCol
	joins     []Join
	exclude   Cond
}

// SpecOption sets a part of a Spec.
type SpecOption func(*Spec)

// WithEntity sets the entity type that the errors of the search carry. Required.
func WithEntity(t entity.Type) SpecOption { return func(s *Spec) { s.entity = t } }

// WithID sets the id column. It is the last key of every order. Required.
func WithID(c schema.AnyCol) SpecOption { return func(s *Spec) { s.id = c } }

// WithCreatedAt sets the column of the default order (created_at DESC). Required.
func WithCreatedAt(c schema.AnyCol) SpecOption { return func(s *Spec) { s.createdAt = c } }

// WithMaxLimit sets the page size limit. The default is DefaultMaxLimit.
func WithMaxLimit(n int) SpecOption { return func(s *Spec) { s.maxLimit = n } }

// WithScope maps a scope entity type to the column that holds the id of that scope.
func WithScope(t entity.Type, c schema.AnyCol) SpecOption {
	return func(s *Spec) {
		if s.scopes == nil {
			s.scopes = map[entity.Type]schema.AnyCol{}
		}
		s.scopes[t] = c
	}
}

// WithJoin adds a to-one relation that an order may reach.
func WithJoin(j Join) SpecOption { return func(s *Spec) { s.joins = append(s.joins, j) } }

// WithExclude sets a condition every search applies, such as the exclusion of a soft-deleted row.
func WithExclude(c Cond) SpecOption { return func(s *Spec) { s.exclude = c } }

// NewSpec returns the Spec of a table. WithEntity, WithID and WithCreatedAt are required.
func NewSpec(table schema.Table, opts ...SpecOption) (*Spec, error) {
	s := &Spec{table: table, maxLimit: DefaultMaxLimit}
	for _, o := range opts {
		o(s)
	}
	switch {
	case table == "":
		return nil, errors.New("search spec: table is required")
	case s.entity == "":
		return nil, errors.New("search spec: WithEntity is required")
	case s.id == nil:
		return nil, errors.New("search spec: WithID is required")
	case s.createdAt == nil:
		return nil, errors.New("search spec: WithCreatedAt is required")
	case s.maxLimit < 1:
		return nil, fmt.Errorf("search spec: max limit must be positive: %d", s.maxLimit)
	}
	own := []schema.AnyCol{s.id, s.createdAt}
	for _, c := range s.scopes {
		own = append(own, c)
	}
	seen := map[schema.Table]bool{table: true}
	for _, j := range s.joins {
		if j.Local == nil || j.Remote == nil {
			return nil, errors.New("search spec: a join needs local and remote")
		}
		if seen[j.table()] {
			return nil, fmt.Errorf("search spec: table %s is joined twice or is the spec table", j.table())
		}
		seen[j.table()] = true
		own = append(own, j.Local)
	}
	for _, c := range own {
		if c.Table() != table {
			return nil, fmt.Errorf("search spec: %w", foreignColumn(c.Table(), c.Name(), table))
		}
	}
	if s.exclude.msg != "" {
		return nil, fmt.Errorf("search spec: exclude: %s", s.exclude.msg)
	}
	return s, nil
}

// Table returns the table of the Spec.
func (s *Spec) Table() schema.Table { return s.table }

// IDColumn returns the id column.
func (s *Spec) IDColumn() schema.AnyCol { return s.id }

func (s *Spec) invalid(format string, args ...any) error {
	return errcode.NewEntity(s.entity, errcode.Search, errcode.InvalidInput).WithMsg(fmt.Sprintf(format, args...))
}

func (s *Spec) join(t schema.Table) (Join, bool) {
	for _, j := range s.joins {
		if j.table() == t {
			return j, true
		}
	}
	return Join{}, false
}

// OrderBy is one key of an order: a column and a direction.
type OrderBy struct {
	Ref       Ref
	Direction query.Direction
}

// OrderMap maps the order fields of an entity to the column that sorts them.
type OrderMap[F comparable] map[F]Ref

// Resolve turns the order of a request into the keys of Query.Order using the map of
// the entity. A nil list gives nil, which stands for the default order. An empty list,
// an unknown field and a field given twice are bad requests.
func Resolve[F comparable](s *Spec, m OrderMap[F], in []query.Order[F]) ([]OrderBy, error) {
	if in == nil {
		return nil, nil
	}
	if len(in) == 0 {
		return nil, s.invalid("order must not be empty")
	}
	out := make([]OrderBy, 0, len(in))
	seen := make(map[F]bool, len(in))
	for _, o := range in {
		ref, ok := m[o.Field]
		if !ok {
			return nil, s.invalid("unknown order field %v", o.Field)
		}
		if seen[o.Field] {
			return nil, s.invalid("order field %v is given twice", o.Field)
		}
		seen[o.Field] = true
		out = append(out, OrderBy{Ref: ref, Direction: o.Direction})
	}
	return out, nil
}

func ident(t schema.Table, c schema.Column) string {
	return pgx.Identifier{string(t), string(c)}.Sanitize()
}

func tableIdent(t schema.Table) string { return pgx.Identifier{string(t)}.Sanitize() }
