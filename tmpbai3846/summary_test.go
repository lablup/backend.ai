package tmpbai3846_test

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

const summaryEnv = "BAI3846_SUMMARY"

type span struct{ from, to float64 }

// covered is the time in seconds that at least one of spans covers.
func covered(spans []span) float64 {
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	var sum, end float64
	for _, s := range spans {
		if s.to > end {
			sum += s.to - max(s.from, end)
			end = s.to
		}
	}
	return sum / 1000
}

type totals struct {
	count, noUserWrites, noWrites, unknown int
	lock, ensure, create, drop             []float64
}

func sum(values []float64) float64 {
	var out float64
	for _, v := range values {
		out += v
	}
	return out / 1000
}

func readMetrics(t *testing.T) []testdb.Metric {
	f, err := os.Open(os.Getenv(summaryEnv))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []testdb.Metric
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var m testdb.Metric
		if err := json.Unmarshal(scanner.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSummary(t *testing.T) {
	if os.Getenv(summaryEnv) == "" {
		t.Skip(summaryEnv + " is not set")
	}
	t.Parallel()
	kinds := map[string]*totals{}
	var creates, drops []span
	var builders, locks []float64
	// A test of prebuilt databases only, none of them written, may use ReadOnly.
	written := map[string]bool{}
	for _, m := range readMetrics(t) {
		if m.Kind == "builder" {
			builders = append(builders, m.Builder)
			continue
		}
		k := kinds[m.Kind]
		if k == nil {
			k = &totals{}
			kinds[m.Kind] = k
		}
		k.count++
		k.lock = append(k.lock, m.Lock)
		k.ensure = append(k.ensure, m.Ensure)
		k.create = append(k.create, m.Create)
		k.drop = append(k.drop, m.Drop)
		locks = append(locks, m.Lock)
		creates = append(creates, span{float64(m.CreateAt), float64(m.CreateAt) + m.Create})
		drops = append(drops, span{float64(m.DropAt), float64(m.DropAt) + m.Drop})
		switch {
		case m.UserWrites < 0:
			k.unknown++
		case m.UserWrites == 0:
			k.noUserWrites++
			if m.CatalogWrites == 0 {
				k.noWrites++
			}
		}
		if m.Kind == "prebuilt" {
			key := filepath.Base(m.Binary) + " " + m.Test
			written[key] = written[key] || m.UserWrites != 0 || m.CatalogWrites != 0
		}
	}
	for _, name := range slices.Sorted(maps.Keys(kinds)) {
		k := kinds[name]
		fmt.Printf("BAI3846|full kind=%s databases=%d lock_sum_s=%.1f ensure_sum_s=%.1f create_sum_s=%.1f drop_sum_s=%.1f no_user_writes=%d no_writes=%d unknown=%d\n",
			name, k.count, sum(k.lock), sum(k.ensure), sum(k.create), sum(k.drop), k.noUserWrites, k.noWrites, k.unknown)
		for _, part := range []struct {
			name   string
			values []float64
		}{{"lock", k.lock}, {"create", k.create}, {"drop", k.drop}} {
			fmt.Printf("BAI3846|full kind=%s %s_ms p50=%.1f p95=%.1f max=%.1f\n", name, part.name,
				percentile(part.values, 0.5), percentile(part.values, 0.95), percentile(part.values, 1))
		}
	}
	fmt.Printf("BAI3846|full all lock_sum_s=%.1f create_covered_s=%.1f drop_covered_s=%.1f builder_runs=%d builder_sum_s=%.1f\n",
		sum(locks), covered(creates), covered(drops), len(builders), sum(builders))
	var readOnly []string
	for _, key := range slices.Sorted(maps.Keys(written)) {
		if !written[key] {
			readOnly = append(readOnly, key)
		}
	}
	fmt.Printf("BAI3846|readonly prebuilt_tests=%d without_writes=%d\n", len(written), len(readOnly))
	for _, key := range readOnly {
		fmt.Printf("BAI3846|readonly %s\n", key)
	}
}
