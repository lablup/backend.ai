package prometheus_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func newProvider(t *testing.T, o prometheus.Options) *prometheus.Provider {
	t.Helper()
	p, err := prometheus.NewProvider(o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// configure is the source of the data source Bootstrap makes of address.
func configure(t *testing.T, o prometheus.Options, address string) datasourceplugin.MetricSource {
	t.Helper()
	b, err := prometheus.Bootstrap(address)
	if err != nil {
		t.Fatal(err)
	}
	src, err := newProvider(t, o).Configure(datasourceplugin.Config{Settings: b.Config, Secret: b.Secret})
	if err != nil {
		t.Fatal(err)
	}
	metrics, ok := src.(datasourceplugin.MetricSource)
	if !ok {
		t.Fatalf("%T is not a metric source", src)
	}
	return metrics
}

func wantKind(t *testing.T, err error, k errcode.Kind) {
	t.Helper()
	if !errors.Is(err, k) {
		t.Fatalf("err = %v, want kind %s", err, k)
	}
}

func serve(t *testing.T, status int, body string, seen *http.Request) datasourceplugin.MetricSource {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			_ = r.ParseForm()
			*seen = *r
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return configure(t, prometheus.Options{}, srv.URL)
}

func TestPrometheusInstantReadsAVector(t *testing.T) {
	var seen http.Request
	p := serve(t, 200, `{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"b":"2","a":"1"},"value":[1735722000.5,"0.25"]}]}}`, &seen)
	got, err := p.Instant(t.Context(), `up`, time.Unix(1735722000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if seen.URL.Path != "/api/v1/query" || seen.Method != http.MethodPost || seen.PostForm.Get("query") != "up" || seen.PostForm.Get("time") != "1735722000.000" {
		t.Errorf("request = %s %s %v", seen.Method, seen.URL.Path, seen.PostForm)
	}
	if got.Status != "success" || got.ResultType != "vector" || len(got.Result) != 1 {
		t.Fatalf("result = %+v", got)
	}
	s := got.Result[0]
	if len(s.Metric) != 2 || s.Metric[0].Key != "a" || s.Metric[1].Key != "b" || len(s.Values) != 1 || s.Values[0].Timestamp != 1735722000.5 || s.Values[0].Value != "0.25" {
		t.Errorf("series = %+v", s)
	}
}

func TestPrometheusRangeReadsAMatrix(t *testing.T) {
	var seen http.Request
	p := serve(t, 200, `{"status":"success","data":{"resultType":"matrix","result":[
		{"metric":{},"values":[[1,"1"],[2,"2"]]}]}}`, &seen)
	r := metric.TimeRange{Start: time.Unix(1, 0), End: time.Unix(2, 0), Step: "60s"}
	got, err := p.Range(t.Context(), `up`, r)
	if err != nil {
		t.Fatal(err)
	}
	if seen.URL.Path != "/api/v1/query_range" || seen.PostForm.Get("step") != "60s" || seen.PostForm.Get("start") != "1.000" || seen.PostForm.Get("end") != "2.000" {
		t.Errorf("request = %s %v", seen.URL.Path, seen.PostForm)
	}
	if len(got.Result) != 1 || len(got.Result[0].Values) != 2 || got.Result[0].Values[1].Value != "2" {
		t.Errorf("result = %+v", got)
	}
}

func TestPrometheusReadsAScalarAndAnEmptyVector(t *testing.T) {
	scalar := serve(t, 200, `{"status":"success","data":{"resultType":"scalar","result":[1,"3"]}}`, nil)
	got, err := scalar.Instant(t.Context(), `1+2`, time.Now())
	if err != nil || len(got.Result) != 1 || got.Result[0].Values[0].Value != "3" {
		t.Errorf("scalar = %+v, %v", got, err)
	}
	empty := serve(t, 200, `{"status":"success","data":{"resultType":"vector","result":[]}}`, nil)
	got, err = empty.Instant(t.Context(), `up`, time.Now())
	if err != nil || got.Result == nil || len(got.Result) != 0 {
		t.Errorf("empty = %+v, %v", got, err)
	}
}

func TestPrometheusErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		kind   errcode.Kind
	}{
		{"a query it refuses", 400, `{"status":"error","errorType":"bad_data","error":"parse error"}`, errcode.InvalidInput},
		{"a query it cannot run", 422, `{"status":"error","errorType":"execution","error":"too many samples"}`, errcode.InvalidInput},
		{"a failure", 503, `unavailable`, errcode.BadGateway},
		{"not JSON", 200, `<html>`, errcode.BadGateway},
		{"an error status", 200, `{"status":"error","errorType":"timeout","error":"query timed out"}`, errcode.BadGateway},
		{"a result type it does not read", 200, `{"status":"success","data":{"resultType":"other","result":[]}}`, errcode.BadGateway},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := serve(t, c.status, c.body, nil).Instant(t.Context(), `up`, time.Now())
			wantKind(t, err, c.kind)
		})
	}
}

func TestPrometheusDoesNotAnswerInTime(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	p := configure(t, prometheus.Options{Timeout: 50 * time.Millisecond}, srv.URL)
	_, err := p.Instant(t.Context(), `up`, time.Now())
	wantKind(t, err, errcode.BadGateway)
}

func TestPrometheusAnswerOverTheLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[` + strings.Repeat(" ", 200) + `]}}`))
	}))
	t.Cleanup(srv.Close)
	p := configure(t, prometheus.Options{MaxResponseBytes: 100}, srv.URL)
	_, err := p.Instant(t.Context(), `up`, time.Now())
	wantKind(t, err, errcode.BadGateway)
}

func TestBootstrapChecksTheAddress(t *testing.T) {
	for _, base := range []string{"", "prometheus:9090", "ftp://x", "http://"} {
		if _, err := prometheus.Bootstrap(base); err == nil {
			t.Errorf("%q was accepted", base)
		}
	}
}

// The error of an address does not show the password of its userinfo.
func TestBootstrapErrorHidesTheAddress(t *testing.T) {
	for _, address := range []string{"ftp://user:pa55word@host", "reader:pa55word@prometheus:9090", "http://reader:pa55word@[bad"} {
		_, err := prometheus.Bootstrap(address)
		if err == nil || strings.Contains(err.Error(), "pa55word") || strings.Contains(err.Error(), "reader") {
			t.Errorf("Bootstrap(%q) err = %v, want an error without the address", address, err)
		}
	}
}

// The userinfo of the address goes to the secret, and the queries authenticate with it.
func TestTheUserInformationOfTheAddressBecomesTheSecret(t *testing.T) {
	var user, password string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ = r.BasicAuth()
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1,"1"]}}`))
	}))
	t.Cleanup(srv.Close)
	address := strings.Replace(srv.URL, "://", "://reader:pa55word@", 1)
	b, err := prometheus.Bootstrap(address)
	if err != nil {
		t.Fatal(err)
	}
	if config := string(b.Config.JSON()); strings.Contains(config, "pa55word") || strings.Contains(config, "reader") {
		t.Fatalf("config = %s, want no user information", config)
	}
	if err := configure(t, prometheus.Options{}, address).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if user != "reader" || password != "pa55word" {
		t.Fatalf("basic authentication = %q, %q", user, password)
	}
}

func TestTheRegistryChecksTheConfigAndTheSecret(t *testing.T) {
	registry := datasourceplugin.NewRegistry()
	if err := datasourceplugin.Register(registry, newProvider(t, prometheus.Options{})); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		config, secret string
		ok             bool
	}{
		"an address":                                      {`{"query_url":"http://prometheus:9090"}`, `{"username":"u","password":"p"}`, true},
		"no address":                                      {`{}`, ``, false},
		"not an http address":                             {`{"query_url":"prometheus:9090"}`, ``, false},
		"user information in it":                          {`{"query_url":"http://u:p@prometheus:9090"}`, ``, false},
		"an unknown config field":                         {`{"query_url":"http://p:9090","x":1}`, ``, false},
		"an unknown secret field":                         {`{"query_url":"http://p:9090"}`, `{"token":"t"}`, false},
		"a remote write address":                          {`{"query_url":"http://p:9090","remote_write_url":"https://p:9090/api/v1/write"}`, ``, true},
		"user information in the remote write address":    {`{"query_url":"http://p:9090","remote_write_url":"http://u:p@p:9090"}`, ``, false},
		"a remote write address of another scheme":        {`{"query_url":"http://p:9090","remote_write_url":"ftp://p"}`, ``, false},
		"a remote write query string that does not parse": {`{"query_url":"http://p:9090","remote_write_url":"http://p:9090/w?a=%zz"}`, ``, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var secret []byte
			if c.secret != "" {
				secret = []byte(c.secret)
			}
			_, err := registry.Validate(errcode.Create, entityext.Name(prometheus.Name), []byte(c.config), secret)
			if (err == nil) != c.ok {
				t.Fatalf("Validate error = %v, want ok %v", err, c.ok)
			}
		})
	}
}

func TestPrometheusQuerySendsTheConditions(t *testing.T) {
	var seen http.Request
	src := serve(t, http.StatusOK, `{"status":"success","data":{"resultType":"vector","result":[]}}`, &seen)
	_, err := src.Query(t.Context(), metric.Query{Expr: `up{a="b"}`, At: time.Unix(1, 0), Timeout: 2 * time.Second, Conditions: []metric.Condition{
		{Label: "backendai_project_id", Operator: metric.Equal, Value: "p"},
		{Label: "backendai_session_id", Operator: metric.Regexp, Value: "s1|s2"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"query":           `up{a="b"}`,
		"time":            "1.000",
		"timeout":         "2000ms",
		"extra_filters[]": `{backendai_project_id="p",backendai_session_id=~"s1|s2"}`,
	}
	for k, v := range want {
		if got := seen.PostForm.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

// The errors of a query do not show the message of the store, which may name its addresses.
func TestPrometheusQueryErrors(t *testing.T) {
	const body = `{"status":"error","errorType":"bad_data","error":"dial vmselect.internal:8481 failed"}`
	tests := []struct {
		status int
		kind   errcode.Kind
	}{
		{http.StatusBadRequest, errcode.InvalidInput},
		{http.StatusUnprocessableEntity, errcode.InvalidInput},
		{http.StatusInternalServerError, errcode.BadGateway},
		{http.StatusUnauthorized, errcode.BadGateway},
	}
	for _, tt := range tests {
		_, err := serve(t, tt.status, body, nil).Query(t.Context(), metric.Query{Expr: `up`})
		wantKind(t, err, tt.kind)
		var coded *errcode.Error
		if !errors.As(err, &coded) || strings.Contains(coded.Msg, "vmselect") {
			t.Errorf("%d: err = %v", tt.status, err)
		}
	}
	over := serve(t, http.StatusOK, strings.Repeat(" ", 200), nil)
	_, err := over.Query(t.Context(), metric.Query{Expr: `up`, MaxResponseBytes: 100})
	wantKind(t, err, errcode.InvalidInput)
}

func TestPrometheusLabelValuesSendsTheConditionsAsTheMatch(t *testing.T) {
	var seen http.Request
	src := serve(t, http.StatusOK, `{"status":"success","data":["a","b","c"]}`, &seen)
	at := time.Unix(100, 0)
	got, err := src.LabelValues(t.Context(), metric.ValuesQuery{
		Label: metric.NameLabel, Start: at, End: at.Add(time.Minute), Limit: 2,
		Conditions: []metric.Condition{{Label: metric.LabelAgent, Operator: metric.Equal, Value: "x"}, {Label: metric.LabelSession, Operator: metric.Equal}},
	})
	if err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("values = %v, %v", got, err)
	}
	if seen.Method != http.MethodGet || seen.URL.Path != "/api/v1/label/__name__/values" {
		t.Fatalf("request = %s %s", seen.Method, seen.URL.Path)
	}
	q := seen.URL.Query()
	if want := `{backendai_agent_id="x",backendai_session_id=""}`; q.Get("match[]") != want || q.Get("start") != "100.000" || q.Get("end") != "160.000" || q.Get("limit") != "2" {
		t.Errorf("query = %v", q)
	}
	failing := serve(t, http.StatusInternalServerError, `{"status":"error","error":"at http://inner"}`, &seen)
	_, err = failing.LabelValues(t.Context(), metric.ValuesQuery{Label: "gpu", Start: at, End: at, Limit: 1})
	wantKind(t, err, errcode.BadGateway)
	if e, ok := errors.AsType[*errcode.Error](err); !ok || strings.Contains(e.Msg, "inner") {
		t.Errorf("the message holds the text of the store: %v", err)
	}
}

// The query of the address, where a store takes restrictions, stays on a GET and comes first.
func TestPrometheusLabelValuesKeepsTheQueryOfTheAddress(t *testing.T) {
	var seen http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = *r
		_, _ = w.Write([]byte(`{"status":"success","data":["a"]}`))
	}))
	t.Cleanup(srv.Close)
	at := time.Unix(100, 0)
	ask := metric.ValuesQuery{
		Label: "gpu", Start: at, End: at, Limit: 5, Timeout: time.Minute,
		Conditions: []metric.Condition{{Label: metric.LabelAgent, Operator: metric.Equal, Value: "x"}},
	}
	src := configure(t, prometheus.Options{}, srv.URL+"/?extra_label=tenant%3Da&extra_filters%5B%5D=%7Bb%3D%22c%22%7D&timeout=1s")
	if _, err := src.LabelValues(t.Context(), ask); err != nil {
		t.Fatal(err)
	}
	got := seen.URL.Query()
	if got.Get("extra_label") != "tenant=a" || got.Get("extra_filters[]") != `{b="c"}` || got.Get("timeout") != "1s" || !slices.Equal(got["match[]"], []string{`{backendai_agent_id="x"}`}) {
		t.Errorf("query = %v", got)
	}
	for _, query := range []string{"/?match%5B%5D=up", "/?match=up"} {
		seen = http.Request{}
		widened := configure(t, prometheus.Options{}, srv.URL+query)
		_, err := widened.LabelValues(t.Context(), ask)
		wantKind(t, err, errcode.BadGateway)
		if seen.URL != nil {
			t.Errorf("%s: the store was asked: %v", query, seen.URL)
		}
	}
}

// A store ORs several extra_filters[], so a query adds none to those of the address.
func TestPrometheusQueryAddsNoExtraFiltersToThoseOfTheAddress(t *testing.T) {
	tests := []struct {
		address string
		body    bool
	}{
		{"", true},
		{"/?extra_label=tenant%3Da", true},
		{"/?extra_filters%5B%5D=%7Bb%3D%22c%22%7D", false},
		{"/?extra_filters=%7Bb%3D%22c%22%7D", false},
	}
	for _, tt := range tests {
		var seen http.Request
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			seen = *r
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		}))
		t.Cleanup(srv.Close)
		_, err := configure(t, prometheus.Options{}, srv.URL+tt.address).Query(t.Context(), metric.Query{
			Expr: "up", At: time.Unix(1, 0),
			Conditions: []metric.Condition{{Label: metric.LabelAgent, Operator: metric.Equal, Value: "x"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := seen.PostForm.Has("extra_filters[]"); got != tt.body {
			t.Errorf("%q: extra_filters[] in the body = %v, want %v", tt.address, got, tt.body)
		}
	}
}

// A pair that does not parse would be dropped from a GET, so the address is rejected, and the
// error does not show the query.
func TestAnAddressWhoseQueryDoesNotParseIsRejected(t *testing.T) {
	registry := datasourceplugin.NewRegistry()
	if err := datasourceplugin.Register(registry, newProvider(t, prometheus.Options{})); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"?extra_label=team=a;token=s3cret", "?extra_label=s3cret%zz"} {
		address := "http://prometheus:9090/" + query
		config := []byte(`{"query_url":"` + address + `"}`)
		if _, err := registry.Validate(errcode.Create, entityext.Name(prometheus.Name), config, nil); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Validate(%q) err = %v", query, err)
		}
		stored, err := entityext.EncodeSettings(prometheus.Settings{QueryURL: address})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := newProvider(t, prometheus.Options{}).Configure(datasourceplugin.Config{Settings: stored}); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Configure(%q) err = %v", query, err)
		}
		if _, err := prometheus.Bootstrap(address); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Bootstrap(%q) err = %v", query, err)
		}
	}
}
