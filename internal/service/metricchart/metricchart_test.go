package metricchartservice

import "testing"

func TestCheckQueryChecksTheSyntaxOnly(t *testing.T) {
	if err := (Checker{}).CheckQuery(`sum by (instance) (rate(node_cpu_seconds_total{mode!="idle"}[5m]))`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"sum(", "up{", "1 +"} {
		if err := (Checker{}).CheckQuery(q); err == nil {
			t.Errorf("%q: want an error", q)
		}
	}
}
