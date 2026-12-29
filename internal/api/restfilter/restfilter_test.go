package restfilter_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/restfilter"
)

func TestNilInputsAreNilFilters(t *testing.T) {
	if restfilter.String(nil) != nil || restfilter.Int(nil) != nil || restfilter.Decimal(nil) != nil ||
		restfilter.DateTime(nil) != nil || restfilter.UUID(nil) != nil || restfilter.Label(nil) != nil || restfilter.Labels(nil) != nil {
		t.Fatal("a nil input is not a nil filter")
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
