package prometheus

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

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// Name is the kind of the plugin.
const Name entityext.Name = "prometheus"

// DefaultName is the name of the data source Bootstrap makes.
const DefaultName = "default-metric"

// checkQuery is the query of Check.
const checkQuery = "1"

// The defaults of Options.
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

// errorTypeTimeout is the errorType of a query over the time limit of the store.
const errorTypeTimeout = "timeout"

// Options are the settings of every data source of the kind.
type Options struct {
	// Timeout limits one call. Zero means DefaultTimeout.
	Timeout time.Duration
	// MaxResponseBytes limits what one answer holds. Zero means DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// Client is the HTTP client. Nil builds one with Timeout. The data sources share it.
	Client *http.Client
}

// Settings is the `config` of a data source.
type Settings struct {
	QueryURL string `json:"query_url" description:"The address of the Prometheus query API"`
	// RemoteWriteURL is where the Collectors send the metrics.
	RemoteWriteURL string `json:"remote_write_url,omitempty" description:"The address of the Prometheus remote write API the Collectors send to"`
}

// Secret is the `secret` of a data source.
type Secret struct {
	Username string `json:"username,omitempty" description:"The user of the basic authentication"`
	Password string `json:"password,omitempty" description:"The password of the basic authentication"`
}

// Provider is the plugin. Build it with NewProvider.
type Provider struct {
	descriptor datasourceplugin.Descriptor
	client     *http.Client
	max        int64
}

// NewProvider returns the Provider of o.
func NewProvider(o Options) (*Provider, error) {
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	if o.MaxResponseBytes == 0 {
		o.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: o.Timeout}
	}
	settings, err := entityext.NewShape[Settings](checkSettings)
	if err != nil {
		return nil, err
	}
	secret, err := entityext.NewShape[Secret](nil)
	if err != nil {
		return nil, err
	}
	return &Provider{
		descriptor: datasourceplugin.Descriptor{Name: Name, Signal: datasource.SignalMetric, Settings: settings, Secret: secret},
		client:     o.Client,
		max:        o.MaxResponseBytes,
	}, nil
}

// Descriptor declares the kind.
func (p *Provider) Descriptor() datasourceplugin.Descriptor { return p.descriptor }

// Configure returns the Source of cfg, a datasourceplugin.MetricSource.
func (p *Provider) Configure(cfg datasourceplugin.Config) (datasourceplugin.Source, error) {
	settings, err := entityext.DecodeSettings[Settings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	base, err := parseAddress(settings.QueryURL)
	if err != nil {
		return nil, err
	}
	if base.User != nil {
		return nil, errors.New("prometheus: query_url holds user information; put it in the secret")
	}
	var secret Secret
	if cfg.Secret != nil {
		if err := json.Unmarshal(cfg.Secret, &secret); err != nil {
			return nil, errors.New("prometheus: the secret does not decode")
		}
	}
	if settings.RemoteWriteURL != "" {
		if u, err := parseAddress(settings.RemoteWriteURL); err != nil || u.User != nil {
			return nil, errors.New("prometheus: remote_write_url is not an address with no user information")
		}
	}
	return &source{base: base, remoteWrite: settings.RemoteWriteURL, secret: secret, client: p.client, max: p.max}, nil
}

// Bootstrap returns the default metric data source of the address of a query API. The user
// information of the address goes to the secret.
func Bootstrap(address string) (datasource.Bootstrap, error) {
	u, err := parseAddress(address)
	if err != nil {
		return datasource.Bootstrap{}, err
	}
	var secret json.RawMessage
	if u.User != nil {
		password, _ := u.User.Password()
		if secret, err = json.Marshal(Secret{Username: u.User.Username(), Password: password}); err != nil {
			return datasource.Bootstrap{}, fmt.Errorf("prometheus: encode the secret: %w", err)
		}
		u.User = nil
	}
	config, err := entityext.EncodeSettings(Settings{QueryURL: u.String()})
	if err != nil {
		return datasource.Bootstrap{}, err
	}
	return datasource.Bootstrap{Name: DefaultName, Signal: datasource.SignalMetric, Kind: string(Name), Config: config, Secret: secret}, nil
}

func parseAddress(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("metric store: the address is not an http or https address")
	}
	// A GET encodes the query again and would drop a pair that does not parse, a restriction with
	// it. The error holds no part of the query, which may hold a token.
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return nil, errors.New("metric store: the query string of the address does not parse")
	}
	return u, nil
}

func checkSettings(s Settings) entityext.FieldErrors {
	var out entityext.FieldErrors
	check := func(path, address string) {
		if u, err := parseAddress(address); err != nil || u.User != nil {
			out = append(out, entityext.FieldError{Path: path, Rule: "invalid", Msg: "must be an http or https address with no user information and a query string that parses"})
		}
	}
	check("query_url", s.QueryURL)
	if s.RemoteWriteURL != "" {
		check("remote_write_url", s.RemoteWriteURL)
	}
	return out
}

// source is a configured data source.
type source struct {
	base *url.URL
	// remoteWrite is remote_write_url, empty for none.
	remoteWrite string
	secret      Secret
	client      *http.Client
	max         int64
}

// RemoteWrite returns remote_write_url with the basic authentication of the secret.
func (p *source) RemoteWrite() (datasource.RemoteWrite, bool) {
	if p.remoteWrite == "" {
		return datasource.RemoteWrite{}, false
	}
	return datasource.RemoteWrite{URL: p.remoteWrite, Username: p.secret.Username, Password: p.secret.Password}, true
}

// Check runs a constant query.
func (p *source) Check(ctx context.Context) error {
	_, err := p.Instant(ctx, checkQuery, time.Now())
	return err
}

// Instant runs the query at one time.
func (p *source) Instant(ctx context.Context, expr string, at time.Time) (metric.Result, error) {
	form := url.Values{"query": {expr}, "time": {unixTime(at)}}
	return p.call(ctx, "/api/v1/query", form)
}

// Range runs the query over a range.
func (p *source) Range(ctx context.Context, expr string, r metric.TimeRange) (metric.Result, error) {
	form := url.Values{"query": {expr}, "start": {unixTime(r.Start)}, "end": {unixTime(r.End)}, "step": {r.Step}}
	return p.call(ctx, "/api/v1/query_range", form)
}

// Query runs q. The conditions of q go in `extra_filters[]` too, one selector with every
// condition, which VictoriaMetrics applies and Prometheus ignores. They are left out when the
// address holds `extra_filters` or `extra_filters[]`: a store ORs several, which would weaken the
// restriction of the address. The selectors of q.Expr hold the conditions either way.
func (p *source) Query(ctx context.Context, q metric.Query) (metric.Result, error) {
	path, form := "/api/v1/query", url.Values{"query": {q.Expr}, "time": {unixTime(q.At)}}
	if r := q.Range; r != nil {
		path, form = "/api/v1/query_range", url.Values{"query": {q.Expr}, "start": {unixTime(r.Start)}, "end": {unixTime(r.End)}, "step": {r.Step}}
	}
	restricted := p.base.Query().Has("extra_filters") || p.base.Query().Has("extra_filters[]")
	if len(q.Conditions) > 0 && !restricted {
		form.Set("extra_filters[]", selector(q.Conditions))
	}
	if q.Timeout > 0 {
		form.Set("timeout", strconv.FormatInt(q.Timeout.Milliseconds(), 10)+"ms")
	}
	limit := p.max
	if q.MaxResponseBytes > 0 && q.MaxResponseBytes < limit {
		limit = q.MaxResponseBytes
	}
	got, failed := p.send(ctx, path, form, limit)
	if failed != nil {
		return metric.Result{}, metric.Failed(failed)
	}
	if err := got.queryError(); err != nil {
		return metric.Result{}, err
	}
	res, err := got.result()
	if err != nil {
		return metric.Result{}, metric.Failed(err)
	}
	return res, nil
}

// LabelValues lists the values of the label of q over the series that meet its conditions, at
// most q.Limit. It is a GET, the only method Prometheus takes for it.
func (p *source) LabelValues(ctx context.Context, q metric.ValuesQuery) ([]string, error) {
	form := url.Values{"start": {unixTime(q.Start)}, "end": {unixTime(q.End)}, "limit": {strconv.Itoa(q.Limit)}}
	if len(q.Conditions) > 0 {
		form.Set("match[]", selector(q.Conditions))
	}
	if q.Timeout > 0 {
		form.Set("timeout", strconv.FormatInt(q.Timeout.Milliseconds(), 10)+"ms")
	}
	// The store answers the union of its match[] and match values, so one of the address beside
	// the one of the conditions would widen both.
	if query := p.base.Query(); form.Has("match[]") && (query.Has("match[]") || query.Has("match")) {
		return nil, metric.Failed(errors.New("the address of the data source holds match[] or match"))
	}
	limit := p.max
	if q.MaxResponseBytes > 0 && q.MaxResponseBytes < limit {
		limit = q.MaxResponseBytes
	}
	got, failed := p.do(ctx, request{method: http.MethodGet, path: "/api/v1/label/" + url.PathEscape(q.Label) + "/values", form: form, limit: limit})
	if failed != nil {
		return nil, metric.Failed(failed)
	}
	if err := got.queryError(); err != nil {
		return nil, err
	}
	var values []string
	switch {
	case got.decodeErr != nil:
		return nil, metric.Failed(fmt.Errorf("the answer is not JSON: %w", got.decodeErr))
	case got.answer.Status != "success":
		return nil, metric.Failed(fmt.Errorf("%s: %s", got.answer.ErrorType, got.answer.Error))
	}
	if err := json.Unmarshal(got.answer.Data, &values); err != nil {
		return nil, metric.Failed(fmt.Errorf("the values cannot be read: %w", err))
	}
	// A store that does not take `limit` returns every value.
	return values[:min(len(values), q.Limit)], nil
}

// selector is the series selector of the conditions.
func selector(conditions []metric.Condition) string {
	parts := make([]string, len(conditions))
	for i, c := range conditions {
		parts[i] = c.Label + string(c.Operator) + strconv.Quote(c.Value)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func unixTime(t time.Time) string {
	return strconv.FormatFloat(float64(t.Unix())+float64(t.Nanosecond())/float64(time.Second), 'f', 3, 64)
}

// answer is the body of an answer of the query API.
type answer struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	// Data is the series of a query (queryData) or the list of values of a label.
	Data json.RawMessage `json:"data"`
}

// queryData is the data of the answer of a query.
type queryData struct {
	ResultType string          `json:"resultType"`
	Result     json.RawMessage `json:"result"`
}

// response is what the store answered to one request.
type response struct {
	status    int
	line      string
	answer    answer
	decodeErr error
	tooLarge  bool
}

// refused reports that the store does not run the query as it is: a query it cannot read or
// evaluate, one over its limits (its timeout included) and one too large to take.
func (r response) refused() bool {
	switch r.status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge, http.StatusRequestURITooLong:
		return true
	}
	return r.answer.ErrorType == errorTypeTimeout
}

// queryError is the error of a Query or LabelValues of an answer that is not a success.
func (r response) queryError() error {
	switch {
	case r.tooLarge:
		return metric.Refused("the answer of the query is too large", nil)
	case r.refused():
		return metric.Refused("the metric store refused the query", errors.New(r.answer.Error))
	case r.status != http.StatusOK:
		return metric.Failed(fmt.Errorf("the metric store answered %d: %s", r.status, r.answer.Error))
	}
	return nil
}

// series reads the series of the data of an answer.
func (r response) series() (matrix, error) {
	var data queryData
	if err := json.Unmarshal(r.answer.Data, &data); err != nil {
		return matrix{}, err
	}
	series, err := readSeries(data.ResultType, data.Result)
	return matrix{resultType: data.ResultType, series: series}, err
}

// matrix are the series of an answer and their type.
type matrix struct {
	resultType string
	series     []metric.Series
}

// result reads the series of an answer of status 200.
func (r response) result() (metric.Result, error) {
	switch {
	case r.decodeErr != nil:
		return metric.Result{}, fmt.Errorf("the answer is not JSON: %w", r.decodeErr)
	case r.answer.Status != "success":
		return metric.Result{}, fmt.Errorf("%s: %s", r.answer.ErrorType, r.answer.Error)
	}
	read, err := r.series()
	if err != nil {
		return metric.Result{}, err
	}
	return metric.Result{Status: r.answer.Status, ResultType: read.resultType, Result: read.series}, nil
}

// send posts form to path and reads an answer of up to limit bytes. Its error is that of a
// request that got no readable answer.
func (p *source) send(ctx context.Context, path string, form url.Values, limit int64) (response, *sendError) {
	return p.do(ctx, request{method: http.MethodPost, path: path, form: form, limit: limit})
}

// request is one call of the API: a POST sends form as the body, a GET adds it to the query of
// the address. A name in both keeps the value of the address first, which the store reads.
type request struct {
	method, path string
	form         url.Values
	limit        int64
}

// do sends r and reads the answer, as send.
func (p *source) do(ctx context.Context, r request) (response, *sendError) {
	target := p.base.JoinPath(r.path)
	var body io.Reader
	if r.method == http.MethodGet {
		query := target.Query()
		for name, values := range r.form {
			query[name] = append(query[name], values...)
		}
		target.RawQuery = query.Encode()
	} else {
		body = strings.NewReader(r.form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, r.method, target.String(), body)
	if err != nil {
		return response{}, &sendError{msg: "the metric store request cannot be made", err: err}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if p.secret != (Secret{}) {
		req.SetBasicAuth(p.secret.Username, p.secret.Password)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return response{}, &sendError{msg: "the metric store did not answer", err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	read, err := io.ReadAll(io.LimitReader(resp.Body, r.limit+1))
	if err != nil {
		return response{}, &sendError{msg: "the metric store answer cannot be read", err: err, answered: true}
	}
	out := response{status: resp.StatusCode, line: resp.Status}
	if int64(len(read)) > r.limit {
		out.tooLarge = true
		return out, nil
	}
	out.decodeErr = json.Unmarshal(read, &out.answer)
	return out, nil
}

// sendError is the failure of a request with no readable answer. answered says the store
// started to answer.
type sendError struct {
	msg      string
	err      error
	answered bool
}

func (e *sendError) Error() string { return e.msg + ": " + e.err.Error() }

// call runs one query and answers in the errors of domain/metricpreset.
func (p *source) call(ctx context.Context, path string, form url.Values) (metric.Result, error) {
	got, failed := p.send(ctx, path, form, p.max)
	switch {
	case failed != nil && failed.answered:
		return metric.Result{}, metricpreset.Upstream(failed.msg, failed.err)
	case failed != nil:
		return metric.Result{}, metricpreset.StoreDown(failed.msg, failed.err)
	}
	switch {
	case got.tooLarge:
		return metric.Result{}, metricpreset.Upstream("the metric store answer is too large", nil)
	case got.status == http.StatusBadRequest || got.status == http.StatusUnprocessableEntity:
		return metric.Result{}, metricpreset.QueryRefused("the metric store refused the query: " + got.answer.Error)
	case got.status != http.StatusOK:
		if got.status >= http.StatusInternalServerError && got.status != http.StatusServiceUnavailable {
			return metric.Result{}, metricpreset.StoreDown("the metric store answered "+got.line, nil)
		}
		return metric.Result{}, metricpreset.Upstream("the metric store answered "+got.line, nil)
	case got.decodeErr != nil:
		return metric.Result{}, metricpreset.Upstream("the metric store answer is not JSON", got.decodeErr)
	case got.answer.Status != "success":
		return metric.Result{}, metricpreset.Upstream("the metric store failed: "+got.answer.ErrorType+": "+got.answer.Error, nil)
	}
	read, err := got.series()
	if err != nil {
		return metric.Result{}, metricpreset.Upstream("the metric store answer cannot be read", err)
	}
	return metric.Result{Status: got.answer.Status, ResultType: read.resultType, Result: read.series}, nil
}

// pair is a point of the answer: `[unix time, "value"]`.
type pair [2]json.RawMessage

func (p pair) point() (metric.Point, error) {
	ts, err := strconv.ParseFloat(string(p[0]), 64)
	if err != nil {
		return metric.Point{}, fmt.Errorf("the time of a point: %w", err)
	}
	var v string
	if err := json.Unmarshal(p[1], &v); err != nil {
		return metric.Point{}, fmt.Errorf("the value of a point: %w", err)
	}
	return metric.Point{Timestamp: ts, Value: v}, nil
}

// sample is a series of a vector (one point) or of a matrix (a list of points).
type sample struct {
	Metric map[string]string `json:"metric"`
	Value  *pair             `json:"value"`
	Values []pair            `json:"values"`
}

func readSeries(resultType string, raw json.RawMessage) ([]metric.Series, error) {
	switch resultType {
	case resultVector, resultMatrix:
		var samples []sample
		if err := json.Unmarshal(raw, &samples); err != nil {
			return nil, err
		}
		out := make([]metric.Series, 0, len(samples))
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
		return []metric.Series{{Metric: []metric.LabelFilter{}, Values: []metric.Point{pt}}}, nil
	}
	return nil, errors.New("the result type " + strconv.Quote(resultType) + " is not read")
}

func (s sample) series() (metric.Series, error) {
	out := metric.Series{Metric: make([]metric.LabelFilter, 0, len(s.Metric)), Values: []metric.Point{}}
	keys := make([]string, 0, len(s.Metric))
	for k := range s.Metric {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out.Metric = append(out.Metric, metric.LabelFilter{Key: k, Value: s.Metric[k]})
	}
	pairs := s.Values
	if s.Value != nil {
		pairs = []pair{*s.Value}
	}
	for _, p := range pairs {
		pt, err := p.point()
		if err != nil {
			return metric.Series{}, err
		}
		out.Values = append(out.Values, pt)
	}
	return out, nil
}
