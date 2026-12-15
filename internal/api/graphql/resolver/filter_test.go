package resolver

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestFilterConvertersKeepANilInput(t *testing.T) {
	if stringFilter(nil) != nil || intFilter(nil) != nil || decimalFilter(nil) != nil ||
		timeFilter(nil) != nil || entityLabelFilter(nil) != nil || entityLabelRelationFilter(nil) != nil {
		t.Fatal("a nil input is not a nil filter")
	}
}

func TestStringFilterConvertsTheListOperators(t *testing.T) {
	eq, list := "a", []string{"x", "y"}
	got := stringFilter(&gen.StringFilter{Equals: &eq, In: list, NotIn: []string{}, IIn: list, INotIn: list})
	want := &query.StringFilter{Equals: &eq, In: list, NotIn: []string{}, IIn: list, INotIn: list}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filter = %+v, want %+v", got, want)
	}
}

func TestIntAndDecimalFilters(t *testing.T) {
	lo, hi := 1, 9
	got := intFilter(&gen.IntFilter{GreaterThanOrEqual: &lo, LessThan: &hi})
	if got.GreaterThanOrEqual == nil || *got.GreaterThanOrEqual != 1 || got.LessThan == nil || *got.LessThan != 9 || got.Equals != nil {
		t.Fatalf("int filter = %+v", got)
	}
	d := scalar.Decimal("0.50")
	dec := decimalFilter(&gen.DecimalFilter{LessThanOrEqual: &d})
	if dec.LessThanOrEqual == nil || *dec.LessThanOrEqual != "0.50" || dec.Equals != nil {
		t.Fatalf("decimal filter = %+v", dec)
	}
}

func TestBigIntFilter(t *testing.T) {
	v := int64(1) << 40
	got := bigIntFilter(&gen.BigIntFilter{GreaterThan: &v})
	if got.GreaterThan == nil || *got.GreaterThan != v || got.Equals != nil || bigIntFilter(nil) != nil {
		t.Fatalf("filter = %+v", got)
	}
}

func TestEntityLabelRelationFilter(t *testing.T) {
	key, id := "env", uuid.Must(uuid.NewV7())
	yes := true
	got := entityLabelRelationFilter(&gen.EntityLabelRelationFilter{
		Some:   &gen.EntityLabelFilter{Key: &gen.StringFilter{Equals: &key}, FieldID: &gen.UUIDFilter{Equals: &id}},
		Exists: &yes,
	})
	if got.Some == nil || *got.Some.Key.Equals != "env" || *got.Some.FieldID.Equals != id || got.Every != nil || got.None != nil || !*got.Exists {
		t.Fatalf("filter = %+v", got)
	}
}

func TestOrderDirection(t *testing.T) {
	if orderDirection(gen.OrderDirectionAsc) != query.Asc || orderDirection(gen.OrderDirectionDesc) != query.Desc {
		t.Fatal("direction")
	}
}
