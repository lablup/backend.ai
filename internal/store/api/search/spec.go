package search

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// DefaultMaxLimit is the page size limit of a Spec that sets no MaxLimit.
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
	table      schema.Table
	entity     entity.Type
	id         schema.AnyCol
	createdAt  schema.AnyCol
	key        []schema.AnyCol
	maxLimit   int
	maxGroupBy int
	settle     time.Duration
	scopes     map[entity.Type]schema.AnyCol
	joins      []Join
	exclude    Cond
}

// SpecOptions holds the parts of a Spec. Table and Entity are required, and so are ID and
// CreatedAt, or Key for a row that is not an entity.
type SpecOptions struct {
	Table  schema.Table
	Entity entity.Type // the entity type that the errors of the search carry
	// ID is the id column. It is the last key of every order.
	ID schema.AnyCol
	// CreatedAt is the column of the default order (created_at DESC).
	CreatedAt schema.AnyCol
	// Key makes the Spec the one of a row that is not an entity: the columns that identify a
	// row, together unique (a composite key is allowed). It excludes ID and CreatedAt. An empty
	// Key is no key. The
	// default order is the key ascending and the key follows every other order key; the Spec
	// has no cursor search.
	Key []schema.AnyCol
	// MaxLimit is the page size limit. Zero is DefaultMaxLimit.
	MaxLimit int
	// MaxGroupBy is the number of group fields an aggregate takes. Zero is DefaultMaxGroupBy.
	MaxGroupBy int
	// Settle is the settle window of the cursor search: a row created within the window before
	// the reference time is left out, because the commit order of such rows is not final. Zero
	// leaves out nothing.
	Settle time.Duration
	// Scopes maps a scope entity type to the column that holds the id of that scope.
	Scopes map[entity.Type]schema.AnyCol
	// Joins are the to-one relations that an order may reach.
	Joins []Join
	// Exclude is a condition every search applies, such as the exclusion of a soft-deleted row.
	Exclude Cond
}

// NewSpec returns the Spec of the options.
func NewSpec(o SpecOptions) (*Spec, error) {
	table := o.Table
	s := &Spec{
		table: table, entity: o.Entity, id: o.ID, createdAt: o.CreatedAt,
		maxLimit: o.MaxLimit, maxGroupBy: o.MaxGroupBy, settle: o.Settle,
		scopes: maps.Clone(o.Scopes), joins: slices.Clone(o.Joins), exclude: o.Exclude,
	}
	if len(o.Key) > 0 {
		s.key = slices.Clone(o.Key)
	}
	if s.maxLimit == 0 {
		s.maxLimit = DefaultMaxLimit
	}
	switch {
	case table == "":
		return nil, errors.New("search spec: table is required")
	case s.entity == "":
		return nil, errors.New("search spec: Entity is required")
	case s.key != nil && (s.id != nil || s.createdAt != nil):
		return nil, errors.New("search spec: Key excludes ID and CreatedAt")
	case s.key == nil && s.id == nil:
		return nil, errors.New("search spec: ID is required")
	case s.key == nil && s.createdAt == nil:
		return nil, errors.New("search spec: CreatedAt is required")
	case s.maxGroupBy < 0:
		return nil, fmt.Errorf("search spec: max group by must not be negative: %d", s.maxGroupBy)
	case s.maxLimit < 1:
		return nil, fmt.Errorf("search spec: max limit must be positive: %d", s.maxLimit)
	case s.settle < 0:
		return nil, fmt.Errorf("search spec: settle window must not be negative: %s", s.settle)
	}
	own := slices.Clone(s.key)
	if s.key == nil {
		own = []schema.AnyCol{s.id, s.createdAt}
	}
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

// IDColumn returns the id column, or the first key column of a Spec with Key.
func (s *Spec) IDColumn() schema.AnyCol {
	if s.key != nil {
		return s.key[0]
	}
	return s.id
}

// rootKey is the column an Exists joins to: the id, or the only key column. It is empty
// for a composite key.
func (s *Spec) rootKey() schema.Column {
	switch {
	case s.key == nil:
		return s.id.Name()
	case len(s.key) == 1:
		return s.key[0].Name()
	}
	return ""
}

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
