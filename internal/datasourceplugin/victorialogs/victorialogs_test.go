package victorialogs_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/datasourceplugin/victorialogs"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

func configure(t *testing.T, addresses ...string) datasourceplugin.LogSource {
	t.Helper()
	return configureWith(t, victorialogs.Options{}, addresses...)
}

func configureWith(t *testing.T, o victorialogs.Options, addresses ...string) datasourceplugin.LogSource {
	t.Helper()
	p, err := victorialogs.NewProvider(o)
	if err != nil {
		t.Fatal(err)
	}
	config, err := entityext.EncodeSettings(victorialogs.Settings{QueryURLs: addresses})
	if err != nil {
		t.Fatal(err)
	}
	src, err := p.Configure(datasourceplugin.Config{Settings: config})
	if err != nil {
		t.Fatal(err)
	}
	logs, ok := src.(datasourceplugin.LogSource)
	if !ok {
		t.Fatalf("%T is not a log source", src)
	}
	return logs
}

// store answers every request with status and body and keeps the form of the last one.
type store struct {
	status int
	body   string
	form   map[string]string
}

func (s *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusTeapot)
		return
	}
	s.form = map[string]string{}
	for name := range r.PostForm {
		s.form[name] = r.PostForm.Get(name)
	}
	w.WriteHeader(s.status)
	_, _ = io.WriteString(w, s.body)
}

func serve(t *testing.T, s *store) string {
	t.Helper()
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	return server.URL
}

const twoLines = `{"_time":"2027-01-01T10:00:00Z","backendai_session_id":"x"}
{"_time":"2027-01-01T10:00:00Z","_msg":"b","log.iostream":"stderr"}
`

func TestQuerySendsTheConditionsApartFromTheQueryText(t *testing.T) {
	s := &store{status: http.StatusOK}
	q := logquery.Query{
		Conditions: []logquery.Condition{
			{Label: logquery.LabelProject, Values: []string{`a"} or {x="`, "b"}},
			{Label: logquery.LabelSession, Present: true},
		},
		Filter: logquery.Filter{Contains: `x") | drop * *`},
		Limit:  5,
	}
	if _, err := configure(t, serve(t, s)).Query(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	want := `_stream:{"backendai_project_id" in("a\"} or {x=\"","b"),"backendai_session_id"!=""}`
	if got := s.form["extra_stream_filters"]; got != want {
		t.Errorf("extra_stream_filters = %s, want %s", got, want)
	}
	if got := s.form["query"]; !strings.HasPrefix(got, `_msg:*"x\") | drop * *"* | sort by (`) {
		t.Errorf("query = %s", got)
	}
}

func TestQueryReadsALineWithNoBodyAndSkipsTheLinesOfItsTime(t *testing.T) {
	s := &store{status: http.StatusOK, body: twoLines}
	source := configure(t, serve(t, s))
	q := logquery.Query{Limit: 1}
	res, err := source.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 1 || !res.More || res.Lines[0].Body != "" {
		t.Fatalf("got %+v", res)
	}
	q.After = res.Lines[0].Position
	res, err = source.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.form["query"]; !strings.HasPrefix(got, "_time:>=2027-01-01T10:00:00.000000000Z | ") || !strings.Contains(got, " offset 1 limit 2 ") {
		t.Errorf("query = %s", got)
	}
}

func TestQueryMapsTheStatusOfTheStore(t *testing.T) {
	for status, want := range map[int]errcode.Kind{
		http.StatusBadRequest:          errcode.InvalidInput,
		http.StatusUnauthorized:        errcode.BadGateway,
		http.StatusInternalServerError: errcode.BadGateway,
		http.StatusServiceUnavailable:  errcode.BadGateway,
	} {
		address := serve(t, &store{status: status, body: "secret text"})
		_, err := configure(t, address).Query(t.Context(), logquery.Query{Limit: 1})
		if !errors.Is(err, want) {
			t.Errorf("status %d: got %v, want %s", status, err, want)
		}
	}
}

func TestQueryRefusesATooLargeAnswer(t *testing.T) {
	source := configure(t, serve(t, &store{status: http.StatusOK, body: twoLines}))
	_, err := source.Query(t.Context(), logquery.Query{Limit: 1, MaxResponseBytes: 10})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("got %v, want InvalidInput", err)
	}
}

func TestQueryReadsOnFromTheAddressOfThePositionOnly(t *testing.T) {
	first := &store{status: http.StatusInternalServerError}
	second := &store{status: http.StatusOK, body: twoLines}
	addresses := []string{serve(t, first), serve(t, second)}
	source := configure(t, addresses...)
	q := logquery.Query{Limit: 1}
	res, err := source.Query(t.Context(), q)
	if err != nil {
		t.Fatalf("the second address answers the first page: %v", err)
	}
	q.After = res.Lines[0].Position
	if strings.Contains(string(q.After), "127.0.0.1") {
		t.Errorf("the position holds an address: %s", q.After)
	}
	first.status, second.status = http.StatusOK, http.StatusInternalServerError
	if _, err := source.Query(t.Context(), q); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("got %v, want Conflict", err)
	}
	// An address the config no longer holds.
	if _, err := configure(t, addresses[0]).Query(t.Context(), q); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("got %v, want Conflict", err)
	}
}

func TestQueryRejectsAPositionTheClientBroke(t *testing.T) {
	source := configure(t, "http://127.0.0.1:1")
	for _, after := range []string{"x", "{}", `{"a":"0","t":"2027-01-01T10:00:00Z","n":1}`, `{"a":"0011223344556677","t":"2027-01-01T10:00:00Z","n":0}`, strings.Repeat(" ", 300)} {
		_, err := source.Query(t.Context(), logquery.Query{Limit: 1, After: logquery.Position(after)})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%q: got %v, want InvalidInput", after, err)
		}
	}
}

// hung is a transport whose host `hung` answers nothing until the request is given up.
type hung struct{}

func (hung) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "hung" {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(twoLines))}, nil
}

func TestQueryLeavesTimeForTheAddressAfterOneThatDoesNotAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := configureWith(t, victorialogs.Options{Client: &http.Client{Transport: hung{}}}, "http://hung", "http://answers")
		start := time.Now()
		res, err := source.Query(t.Context(), logquery.Query{Limit: 1, Timeout: 10 * time.Second})
		if err != nil || len(res.Lines) != 1 {
			t.Fatalf("got %+v, %v", res, err)
		}
		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("took %s, want the share of the first address", took)
		}
	})
}

func TestCheckReadsTheAnswerAsThatOfAQuery(t *testing.T) {
	for body, want := range map[string]bool{
		"": true, twoLines: true, "<html></html>": false, `{"status":"ok"}`: false,
	} {
		err := configure(t, serve(t, &store{status: http.StatusOK, body: body})).Check(t.Context())
		if want && err != nil || !want && !errors.Is(err, errcode.BadGateway) {
			t.Errorf("%q: got %v", body, err)
		}
	}
}

func TestConfigureRejectsAnAddressWithAQueryString(t *testing.T) {
	p, err := victorialogs.NewProvider(victorialogs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, addresses := range [][]string{{}, {"ftp://h"}, {"http://u:p@h"}, {"http://h?extra_stream_filters=x"}} {
		config, err := entityext.EncodeSettings(victorialogs.Settings{QueryURLs: addresses})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Configure(datasourceplugin.Config{Settings: config}); err == nil {
			t.Errorf("%v: no error", addresses)
		}
	}
}

func TestQueryRepeatsTheConditionsForEachAlternative(t *testing.T) {
	s := &store{status: http.StatusOK}
	q := logquery.Query{
		Conditions: []logquery.Condition{
			{Label: logquery.LabelProject, Values: []string{"p"}},
			{Label: logquery.LabelSession, Values: []string{"s"}, Or: &logquery.Condition{Label: logquery.LabelSessionlessDeployment, Values: []string{"d"}}},
		},
		Limit: 5,
	}
	if _, err := configure(t, serve(t, s)).Query(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	want := `_stream:{"backendai_project_id" in("p"),"backendai_session_id" in("s") or "backendai_project_id" in("p"),"backendai_sessionless_deployment_id" in("d")}`
	if got := s.form["extra_stream_filters"]; got != want {
		t.Errorf("extra_stream_filters = %s, want %s", got, want)
	}
}

func TestQueryReadsTheReplicaOfALine(t *testing.T) {
	group := uuid.Must(uuid.NewV7())
	s := &store{status: http.StatusOK, body: `{"_time":"2027-01-01T00:00:00Z","_msg":"a","backendai_replica_group_id":"` +
		group.String() + `","backendai_runtime_id":"pod-1"}` + "\n"}
	res, err := configure(t, serve(t, s)).Query(t.Context(), logquery.Query{Limit: 5})
	if err != nil || len(res.Lines) != 1 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if got := res.Lines[0]; got.ReplicaGroupID.UUID() != group || got.RuntimeID != "pod-1" {
		t.Errorf("line = %+v", got)
	}
	if got := s.form["query"]; !strings.HasSuffix(got, ", backendai_replica_group_id, backendai_runtime_id") {
		t.Errorf("query = %s", got)
	}
}
