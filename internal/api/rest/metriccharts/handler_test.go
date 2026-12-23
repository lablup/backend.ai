package metricchartsrest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/metricchartapi"
	"github.com/lablup/backend.ai/internal/api/rest/metriccharts/gen"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
)

// captureOps records the calls of the handler.
type captureOps struct {
	metricchartapi.Ops
	created metricchart.CreateInput
	updated metricchart.UpdateInput
}

func (c *captureOps) CreateMy(_ context.Context, in metricchart.CreateInput) (metricchart.Chart, error) {
	c.created = in
	return metricchart.Chart{TargetType: in.TargetType, TargetID: in.TargetID, Source: in.Source, Name: in.Name, Query: in.Query, Unit: in.Unit}, nil
}

func (c *captureOps) Update(_ context.Context, id metricchart.ID, in metricchart.UpdateInput) (metricchart.Chart, error) {
	c.updated = in
	return metricchart.Chart{ID: id}, nil
}

func TestCreateMyKeepsTheFields(t *testing.T) {
	ops := &captureOps{}
	target, unit := uuid.Must(uuid.NewV7()), "%"
	res, err := (&Handler{ops: ops}).CreateMyMetricChart(t.Context(), gen.CreateMyMetricChartRequestObject{Body: &gen.CreateMyMetricChartInput{
		TargetType: "resource_group", TargetId: &target, Source: "agent_metric", Name: "n", Query: "up", Unit: &unit,
	}})
	if err != nil {
		t.Fatal(err)
	}
	in := ops.created
	if in.TargetType != metricchart.TargetResourceGroup || in.Source != metricchart.SourceAgentMetric || *in.TargetID != target || *in.Unit != unit {
		t.Fatalf("CreateMy got %+v", in)
	}
	got, ok := res.(gen.CreateMyMetricChart201JSONResponse)
	if !ok || got.TargetType != "resource_group" || got.Query != "up" || *got.TargetId != target {
		t.Fatalf("response = %#v", res)
	}
}

func TestUpdateKeepsTheOmittedFields(t *testing.T) {
	ops := &captureOps{}
	name := "n"
	_, err := (&Handler{ops: ops}).UpdateMetricChart(t.Context(), gen.UpdateMetricChartRequestObject{
		MetricChartId: uuid.Must(uuid.NewV7()), Body: &gen.UpdateMetricChartInput{Name: &name},
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := ops.updated.Name.Get(); !ok || v != name || !ops.updated.Unit.IsOmitted() || !ops.updated.TargetID.IsOmitted() {
		t.Fatalf("Update got %+v", ops.updated)
	}
}
