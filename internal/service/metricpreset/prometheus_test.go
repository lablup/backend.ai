package metricpresetservice_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
)

func serve(t *testing.T, status int, body string, seen *http.Request) *metricpresetservice.Prometheus {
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
	p, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return p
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
	r := metricpreset.TimeRange{Start: time.Unix(1, 0), End: time.Unix(2, 0), Step: "60s"}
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
	p, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: srv.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Instant(t.Context(), `up`, time.Now())
	wantKind(t, err, errcode.BadGateway)
}

func TestPrometheusAnswerOverTheLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[` + strings.Repeat(" ", 200) + `]}}`))
	}))
	t.Cleanup(srv.Close)
	p, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: srv.URL, MaxResponseBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Instant(t.Context(), `up`, time.Now())
	wantKind(t, err, errcode.BadGateway)
}

func TestNewPrometheusChecksTheAddress(t *testing.T) {
	for _, base := range []string{"", "prometheus:9090", "ftp://x", "http://"} {
		if _, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: base}); err == nil {
			t.Errorf("%q was accepted", base)
		}
	}
}

// The error of an address does not show the password of its userinfo.
func TestNewPrometheusErrorHidesThePassword(t *testing.T) {
	_, err := metricpresetservice.NewPrometheus(metricpresetservice.PrometheusOptions{BaseURL: "ftp://user:secret@host"})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v", err)
	}
}
