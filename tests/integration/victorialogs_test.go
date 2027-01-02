//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/datasourceplugin/victorialogs"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// victoriaLogsImage is the version of deploy/k8s/local/victorialogs.yaml.
const victoriaLogsImage = "victoriametrics/victoria-logs:v1.57.0"

// TestVictoriaLogsQuery reads the lines of a VictoriaLogs container through the plugin.
func TestVictoriaLogsQuery(t *testing.T) {
	id := strings.TrimSpace(docker(t, "run", "-d", "-p", "127.0.0.1::9428", victoriaLogsImage, "-defaultMsgValue="))
	t.Cleanup(func() { docker(t, "rm", "-f", id) })
	address := "http://" + strings.TrimSpace(strings.Split(docker(t, "port", id, "9428/tcp"), "\n")[0])
	waitUntil(t, "VictoriaLogs", time.Minute, func() bool {
		resp, err := http.Get(address + "/health")
		if err != nil {
			return false
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode == http.StatusOK
	})

	session, other := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	const syntax = `x") | drop * *`
	at := time.Date(2027, 1, 1, 10, 0, 0, 123456789, time.UTC)
	var rows bytes.Buffer
	add := func(session string, at time.Time, offset int, body string) {
		row := map[string]string{
			"_time": at.Format(time.RFC3339Nano), "log.file.record_offset": fmt.Sprint(offset),
			"log.iostream": "stdout", logquery.LabelSession: session,
		}
		if body != "" {
			row["_msg"] = body
		}
		if err := json.NewEncoder(&rows).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	// Lines of one time, whose offsets order differently as text.
	for _, offset := range []int{1000, 2, 100, 9, 11, 10, 3} {
		add(session, at, offset, fmt.Sprint(offset))
	}
	add(session, at.Add(time.Second), 1100, "")
	add(session, at.Add(2*time.Second), 1200, syntax)
	add(other, at.Add(2*time.Second), 1, syntax)
	// Lines Contains is checked against, after those of the order.
	texts := []string{`an error here`, `say "hi" back\slash`, `a*b | f(x)`, "  padded  ", "한글 로그입니다"}
	for i, body := range texts {
		add(session, at.Add(time.Duration(3+i)*time.Second), 1300+i, body)
		add(other, at.Add(time.Duration(3+i)*time.Second), 2+i, body)
	}
	// Lines at the ends of a second, a millisecond and a microsecond, and one nanosecond after.
	exact := uuid.Must(uuid.NewV7()).String()
	base := at.Truncate(time.Second).Add(time.Minute)
	offsets := []time.Duration{0, 1, 2 * time.Microsecond, 2*time.Microsecond + 1, time.Millisecond, time.Millisecond + 1, time.Second - 1}
	for i, offset := range offsets {
		add(exact, base.Add(offset), i, offset.String())
	}
	resp, err := http.Post(address+"/insert/jsonline?_stream_fields="+logquery.LabelSession, "application/stream+json", &rows)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	source := victoriaLogsSource(t, address)
	query := logquery.Query{
		Conditions: []logquery.Condition{{Label: logquery.LabelSession, Values: []string{session}}},
		Limit:      3,
	}
	want := append([]string{"2", "3", "9", "10", "11", "100", "1000", "", syntax}, texts...)
	waitUntil(t, "the lines", time.Minute, func() bool { return len(readAll(t, source, query)) == len(want) })
	if got := readAll(t, source, query); !slices.Equal(got, want) {
		t.Errorf("oldest first: %q", got)
	}
	slices.Reverse(want)
	query.Order = logquery.NewestFirst
	if got := readAll(t, source, query); !slices.Equal(got, want) {
		t.Errorf("newest first: %q", got)
	}
	for contains, want := range map[string]string{
		syntax: syntax, "rro": texts[0], `"hi"`: texts[1], `\`: texts[1], `a*b`: texts[2], "| f": texts[2],
		"(x)": texts[2], "  padded  ": texts[3], "글 로그입": texts[4], "ERROR": "", " padded   ": "",
	} {
		query.Filter.Contains = contains
		matched := []string{}
		if want != "" {
			matched = append(matched, want)
		}
		if got := readAll(t, source, query); !slices.Equal(got, matched) {
			t.Errorf("contains %q: %q", contains, got)
		}
	}
	query.Filter = logquery.Filter{Since: &at, Until: &at, Stream: logquery.StreamStderr}
	if got := readAll(t, source, query); len(got) != 0 {
		t.Errorf("stderr: %q", got)
	}
	query.Filter.Stream = logquery.StreamStdout
	query.Conditions = append(query.Conditions, logquery.Condition{Label: logquery.LabelSession, Present: true})
	if got := readAll(t, source, query); len(got) != 7 {
		t.Errorf("one time: %q", got)
	}
	// Two conditions with alternatives on the same label, as the permission of some sessions and
	// the replicas of a query are.
	either := func(values []string, runtime string) logquery.Condition {
		return logquery.Condition{Label: logquery.LabelSession, Values: values,
			Or: &logquery.Condition{Label: logquery.LabelRuntime, Values: []string{runtime}}}
	}
	query.Conditions = []logquery.Condition{either([]string{session, other}, "none"), either([]string{other}, "none")}
	query.Order, query.Filter = logquery.OldestFirst, logquery.Filter{}
	if got := readAll(t, source, query); !slices.Equal(got, append([]string{syntax}, texts...)) {
		t.Errorf("two conditions with alternatives: %q", got)
	}
	checkBounds(t, boundLines{source: source, session: exact, base: base, offsets: offsets})
}

// boundLines are the lines of session in source, at offsets from base.
type boundLines struct {
	source  datasourceplugin.LogSource
	session string
	base    time.Time
	offsets []time.Duration
}

// checkBounds reads the lines of b one a page with each of their times as the first and as the
// last time, in both orders.
func checkBounds(t *testing.T, b boundLines) {
	t.Helper()
	source, session, base, offsets := b.source, b.session, b.base, b.offsets
	names := make([]string, len(offsets))
	for i, offset := range offsets {
		names[i] = offset.String()
	}
	beyond := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	before := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, offset := range offsets {
		bound := base.Add(offset)
		for _, c := range []struct {
			name         string
			since, until time.Time
			want         []string
		}{
			{"until", before, bound, names[:i+1]},
			{"since", bound, beyond, names[i:]},
		} {
			for _, order := range []logquery.Order{logquery.OldestFirst, logquery.NewestFirst} {
				got := readAll(t, source, logquery.Query{
					Conditions: []logquery.Condition{{Label: logquery.LabelSession, Values: []string{session}}},
					Filter:     logquery.Filter{Since: &c.since, Until: &c.until},
					Order:      order,
					Limit:      1,
				})
				want := slices.Clone(c.want)
				if order == logquery.NewestFirst {
					slices.Reverse(want)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s %s, %s: %q, want %q", c.name, offset, order, got, want)
				}
			}
		}
	}
}

func victoriaLogsSource(t *testing.T, address string) datasourceplugin.LogSource {
	t.Helper()
	p, err := victorialogs.NewProvider(victorialogs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	config, err := entityext.EncodeSettings(victorialogs.Settings{QueryURLs: []string{address}})
	if err != nil {
		t.Fatal(err)
	}
	src, err := p.Configure(datasourceplugin.Config{Settings: config})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	logs, ok := src.(datasourceplugin.LogSource)
	if !ok {
		t.Fatalf("%T is not a log source", src)
	}
	return logs
}

// readAll is the bodies of every page of q.
func readAll(t *testing.T, source datasourceplugin.LogSource, q logquery.Query) []string {
	t.Helper()
	var out []string
	for {
		res, err := source.Query(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range res.Lines {
			out = append(out, line.Body)
			q.After = line.Position
		}
		if !res.More {
			return out
		}
	}
}
