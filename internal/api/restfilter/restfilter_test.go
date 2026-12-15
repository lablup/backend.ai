package restfilter_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	agentresources "github.com/lablup/backend.ai/internal/api/rest/agentresources/gen"
	agents "github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	artifacts "github.com/lablup/backend.ai/internal/api/rest/artifacts/gen"
	domains "github.com/lablup/backend.ai/internal/api/rest/domains/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func errInvalid(msg string) error { return errors.New(msg) }

// The generated filter types of different tags convert to the inputs of the package.
func TestGeneratedTypesConvertToTheInputs(t *testing.T) {
	eq, list := "a", []string{"x"}
	id := uuid.Must(uuid.NewV7())
	one := 1
	d := agentresources.Decimal("2.50")

	str := restfilter.String((*restfilter.StringInput)(&domains.StringFilter{Equals: &eq, In: &list, INotIn: &list}))
	if *str.Equals != "a" || !reflect.DeepEqual(str.In, list) || !reflect.DeepEqual(str.INotIn, list) || str.NotIn != nil {
		t.Errorf("string = %+v", str)
	}
	in := restfilter.Int((*restfilter.IntInput)(&agents.IntFilter{GreaterThanOrEqual: &one, NotEquals: &one}))
	if *in.GreaterThanOrEqual != 1 || *in.NotEquals != 1 || in.Equals != nil {
		t.Errorf("int = %+v", in)
	}
	dec := restfilter.Decimal((*restfilter.DecimalInput)(&agentresources.DecimalFilter{LessThan: &d}))
	if *dec.LessThan != "2.50" || dec.Equals != nil {
		t.Errorf("decimal = %+v", dec)
	}
	ids := []uuid.UUID{id}
	u := restfilter.UUID((*restfilter.UUIDInput)(&domains.UUIDFilter{Equals: &id, NotIn: &ids}))
	if *u.Equals != id || len(u.NotIn) != 1 || u.In != nil {
		t.Errorf("uuid = %+v", u)
	}
	tm := restfilter.DateTime((*restfilter.DateTimeInput)(&domains.DateTimeFilter{}))
	if tm == nil || *tm != (query.TimeFilter{}) {
		t.Errorf("time = %+v", tm)
	}
}

func TestNilInputsAreNilFilters(t *testing.T) {
	if restfilter.String(nil) != nil || restfilter.Int(nil) != nil || restfilter.Decimal(nil) != nil ||
		restfilter.DateTime(nil) != nil || restfilter.UUID(nil) != nil || restfilter.Label(nil) != nil || restfilter.Labels(nil) != nil {
		t.Fatal("a nil input is not a nil filter")
	}
}

func TestBigIntFilter(t *testing.T) {
	v := artifacts.BigInt(5)
	got := restfilter.BigInt((*restfilter.BigIntInput)(&artifacts.BigIntFilter{NotEquals: &v, LessThan: &v}))
	if *got.NotEquals != 5 || *got.LessThan != 5 || got.Equals != nil {
		t.Fatalf("filter = %+v", got)
	}
}

// A handler builds the labels filter field by field from the generated type.
func TestLabelsFromAGeneratedType(t *testing.T) {
	key := "env"
	gen := &agents.EntityLabelRelationFilter{Some: &agents.EntityLabelFilter{Key: &agents.StringFilter{Equals: &key}}}
	label := func(f *agents.EntityLabelFilter) *restfilter.LabelInput {
		if f == nil {
			return nil
		}
		return &restfilter.LabelInput{
			Key: (*restfilter.StringInput)(f.Key), Value: (*restfilter.StringInput)(f.Value),
			EntityType: (*restfilter.StringInput)(f.EntityType), EntityID: (*restfilter.UUIDInput)(f.EntityId),
			ID: (*restfilter.UUIDInput)(f.Id), CreatedAt: (*restfilter.DateTimeInput)(f.CreatedAt),
			UpdatedAt: (*restfilter.DateTimeInput)(f.UpdatedAt),
		}
	}
	got := restfilter.Labels(&restfilter.LabelRelationInput{Some: label(gen.Some), Every: label(gen.Every), None: label(gen.None), Exists: gen.Exists})
	if *got.Some.Key.Equals != "env" || got.Every != nil || got.None != nil {
		t.Fatalf("labels = %+v", got)
	}
}

func TestLabels(t *testing.T) {
	key, yes := "env", true
	id := uuid.Must(uuid.NewV7())
	got := restfilter.Labels(&restfilter.LabelRelationInput{
		None:   &restfilter.LabelInput{Key: &restfilter.StringInput{Equals: &key}, ID: &restfilter.UUIDInput{Equals: &id}},
		Exists: &yes,
	})
	if got.None == nil || *got.None.Key.Equals != "env" || *got.None.FieldID.Equals != id || got.Some != nil || !*got.Exists {
		t.Fatalf("labels = %+v", got)
	}
}

func TestEnumFilter(t *testing.T) {
	v, bad := domains.Ready, domains.DomainState("nope")
	convert := func(f *domains.DomainStateEnumFilter) (*query.EnumFilter[string], error) {
		return restfilter.EnumFilter[domains.DomainState, string](errInvalid, (*restfilter.EnumInput[domains.DomainState])(f))
	}
	got, err := convert(&domains.DomainStateEnumFilter{Equals: &v, In: &[]domains.DomainState{v}})
	if err != nil || *got.Equals != string(v) || len(got.In) != 1 || got.NotEquals != nil {
		t.Fatalf("filter = %+v, %v", got, err)
	}
	if got, err := convert(nil); got != nil || err != nil {
		t.Fatalf("a nil input gave %+v, %v", got, err)
	}
	if _, err := convert(&domains.DomainStateEnumFilter{Equals: &bad}); err == nil {
		t.Fatal("a value outside the enum was accepted")
	}
	if _, err := convert(&domains.DomainStateEnumFilter{NotIn: &[]domains.DomainState{bad}}); err == nil {
		t.Fatal("a list value outside the enum was accepted")
	}
}

func TestDirection(t *testing.T) {
	asc, err := restfilter.Direction(errInvalid, domains.Asc)
	desc, err2 := restfilter.Direction(errInvalid, domains.Desc)
	if err != nil || err2 != nil || asc != query.Asc || desc != query.Desc {
		t.Fatal("direction")
	}
	if _, err := restfilter.Direction(errInvalid, domains.OrderDirection("up")); err == nil {
		t.Fatal("an unknown direction was accepted")
	}
}
