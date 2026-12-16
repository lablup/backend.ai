package metricpresetservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// The defaults of PrometheusOptions.
const (
	DefaultTimeout          = 30 * time.Second
	DefaultMaxResponseBytes = 32 << 20
)

// The result types of the Prometheus query API the answer is read for.
const (
	resultVector = "vector"
	resultMatrix = "matrix"
	resultScalar = "scalar"
	resultString = "string"
)

// PrometheusOptions are the settings of Prometheus.
type PrometheusOptions struct {
	// BaseURL is the address of the query API, such as `http://prometheus:9090`.
	BaseURL string
	// Timeout limits one call. Zero means DefaultTimeout.
	Timeout time.Duration
	// MaxResponseBytes limits what one answer holds. Zero means DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// Client is the HTTP client. Nil builds one with Timeout.
	Client *http.Client
}

// Prometheus is the MetricStore of a system with the Prometheus query API (`/api/v1/query` and
// `/api/v1/query_range`). A failure, a timeout and an answer it cannot read are errors of the
// metric store; a query the store refuses is InvalidInput.
type Prometheus struct {
	base   *url.URL
	client *http.Client
	max    int64
}

// NewPrometheus returns the Prometheus of o.
func NewPrometheus(o PrometheusOptions) (*Prometheus, error) {
	base, err := url.Parse(o.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("metric store: %q is not an http or https address", redact(o.BaseURL))
	}
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	if o.MaxResponseBytes == 0 {
		o.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: o.Timeout}
	}
	return &Prometheus{base: base, client: o.Client, max: o.MaxResponseBytes}, nil
}

// Instant runs the query at one time.
func (p *Prometheus) Instant(ctx context.Context, expr string, at time.Time) (metricpreset.Result, error) {
	form := url.Values{"query": {expr}, "time": {unixTime(at)}}
	return p.call(ctx, "/api/v1/query", form)
}

// Range runs the query over a range.
func (p *Prometheus) Range(ctx context.Context, expr string, r metricpreset.TimeRange) (metricpreset.Result, error) {
	form := url.Values{"query": {expr}, "start": {unixTime(r.Start)}, "end": {unixTime(r.End)}, "step": {r.Step}}
	return p.call(ctx, "/api/v1/query_range", form)
}

func unixTime(t time.Time) string {
	return strconv.FormatFloat(float64(t.Unix())+float64(t.Nanosecond())/float64(time.Second), 'f', 3, 64)
}

// answer is the body of an answer of the query API.
type answer struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	Data      struct {
		ResultType string          `json:"resultType"`
		Result     json.RawMessage `json:"result"`
	} `json:"data"`
}

func (p *Prometheus) call(ctx context.Context, path string, form url.Values) (metricpreset.Result, error) {
	target := p.base.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return metricpreset.Result{}, storeDown("the metric store request cannot be made", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.client.Do(req)
	if err != nil {
		return metricpreset.Result{}, storeDown("the metric store did not answer", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, p.max+1))
	if err != nil {
		return metricpreset.Result{}, upstream("the metric store answer cannot be read", err)
	}
	if int64(len(body)) > p.max {
		return metricpreset.Result{}, upstream("the metric store answer is too large", nil)
	}
	var a answer
	decodeErr := json.Unmarshal(body, &a)
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return metricpreset.Result{}, invalid("the metric store refused the query: " + a.Error)
	case resp.StatusCode != http.StatusOK:
		if resp.StatusCode > http.StatusServiceUnavailable || resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusBadGateway {
			return metricpreset.Result{}, storeDown("the metric store answered "+resp.Status, nil)
		}
		return metricpreset.Result{}, upstream("the metric store answered "+resp.Status, nil)
	case decodeErr != nil:
		return metricpreset.Result{}, upstream("the metric store answer is not JSON", decodeErr)
	case a.Status != "success":
		return metricpreset.Result{}, upstream("the metric store failed: "+a.ErrorType+": "+a.Error, nil)
	}
	series, err := readSeries(a.Data.ResultType, a.Data.Result)
	if err != nil {
		return metricpreset.Result{}, upstream("the metric store answer cannot be read", err)
	}
	return metricpreset.Result{Status: a.Status, ResultType: a.Data.ResultType, Result: series}, nil
}

// pair is a point of the answer: `[unix time, "value"]`.
type pair [2]json.RawMessage

func (p pair) point() (metricpreset.Point, error) {
	ts, err := strconv.ParseFloat(string(p[0]), 64)
	if err != nil {
		return metricpreset.Point{}, fmt.Errorf("the time of a point: %w", err)
	}
	var v string
	if err := json.Unmarshal(p[1], &v); err != nil {
		return metricpreset.Point{}, fmt.Errorf("the value of a point: %w", err)
	}
	return metricpreset.Point{Timestamp: ts, Value: v}, nil
}

// sample is a series of a vector (one point) or of a matrix (a list of points).
type sample struct {
	Metric map[string]string `json:"metric"`
	Value  *pair             `json:"value"`
	Values []pair            `json:"values"`
}

func readSeries(resultType string, raw json.RawMessage) ([]metricpreset.Series, error) {
	switch resultType {
	case resultVector, resultMatrix:
		var samples []sample
		if err := json.Unmarshal(raw, &samples); err != nil {
			return nil, err
		}
		out := make([]metricpreset.Series, 0, len(samples))
		for _, s := range samples {
			series, err := s.series()
			if err != nil {
				return nil, err
			}
			out = append(out, series)
		}
		return out, nil
	case resultScalar, resultString:
		var one pair
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, err
		}
		pt, err := one.point()
		if err != nil {
			return nil, err
		}
		return []metricpreset.Series{{Metric: []metricpreset.LabelFilter{}, Values: []metricpreset.Point{pt}}}, nil
	}
	return nil, errors.New("the result type " + strconv.Quote(resultType) + " is not read")
}

func (s sample) series() (metricpreset.Series, error) {
	out := metricpreset.Series{Metric: make([]metricpreset.LabelFilter, 0, len(s.Metric)), Values: []metricpreset.Point{}}
	keys := make([]string, 0, len(s.Metric))
	for k := range s.Metric {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out.Metric = append(out.Metric, metricpreset.LabelFilter{Key: k, Value: s.Metric[k]})
	}
	pairs := s.Values
	if s.Value != nil {
		pairs = []pair{*s.Value}
	}
	for _, p := range pairs {
		pt, err := p.point()
		if err != nil {
			return metricpreset.Series{}, err
		}
		out.Values = append(out.Values, pt)
	}
	return out, nil
}

// redact hides the password of the userinfo of an address.
func redact(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "(unparsable)"
	}
	return u.Redacted()
}
