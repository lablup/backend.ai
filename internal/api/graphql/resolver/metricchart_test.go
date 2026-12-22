package resolver

import (
	"strconv"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
)

// gqlgen fills the default of the schema before a resolver runs, so it must be that of the domain.
func TestMetricChartRankDefaultsToThatOfTheDomain(t *testing.T) {
	schema := gen.NewExecutableSchema(gen.Config{}).Schema()
	for _, name := range []string{"CreateMetricChartInput", "CreateMyMetricChartInput"} {
		def := schema.Types[name].Fields.ForName("rank").DefaultValue
		if def == nil || def.Raw != strconv.Itoa(metricchart.DefaultRank) {
			t.Errorf("%s.rank default = %v, want %d", name, def, metricchart.DefaultRank)
		}
	}
}

func TestMetricChartEnumsRoundTrip(t *testing.T) {
	for _, v := range metricchart.TargetTypes() {
		n := metricChartNode(metricchart.Chart{TargetType: v, Source: metricchart.SourceSessionMetric})
		if !n.TargetType.IsValid() || metricChartTargetType(n.TargetType) != v {
			t.Errorf("target type %q is %q", v, n.TargetType)
		}
	}
	for _, v := range metricchart.Sources() {
		n := metricChartNode(metricchart.Chart{TargetType: metricchart.TargetAgent, Source: v})
		if !n.Source.IsValid() || metricChartSource(n.Source) != v {
			t.Errorf("source %q is %q", v, n.Source)
		}
	}
	if got := metricChartUpdateInput(gen.UpdateMetricChartInput{}); !got.Unit.IsOmitted() || !got.TargetID.IsOmitted() {
		t.Errorf("an empty update = %+v", got)
	}
}
