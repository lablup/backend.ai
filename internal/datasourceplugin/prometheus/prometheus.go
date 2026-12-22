// Package prometheus is the data source plugin of a store with the Prometheus query API
// (`/api/v1/query` and `/api/v1/query_range`), such as Prometheus and VictoriaMetrics. Its kind is
// `prometheus` and its signal `metric`.
//
// The `config` holds `query_url`, an http or https address with no user information, and the
// `secret` the basic authentication (`username`, `password`).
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
	return &source{base: base, secret: secret, client: p.client, max: p.max}, nil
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
		return nil, fmt.Errorf("metric store: %q is not an http or https address", redact(address))
	}
	return u, nil
}

func checkSettings(s Settings) entityext.FieldErrors {
	u, err := parseAddress(s.QueryURL)
	if err != nil || u.User != nil {
		return entityext.FieldErrors{{Path: "query_url", Rule: "invalid", Msg: "must be an http or https address with no user information"}}
	}
	return nil
}

// source is a configured data source.
type source struct {
	base   *url.URL
	secret Secret
	client *http.Client
	max    int64
}

// Check runs a constant query.
func (p *source) Check(ctx context.Context) error {
	_, err := p.Instant(ctx, checkQuery, time.Now())
	return err
}

// Instant runs the query at one time.
func (p *source) Instant(ctx context.Context, expr string, at time.Time) (metricpreset.Result, error) {
	form := url.Values{"query": {expr}, "time": {unixTime(at)}}
	return p.call(ctx, "/api/v1/query", form)
}

// Range runs the query over a range.
func (p *source) Range(ctx context.Context, expr string, r metricpreset.TimeRange) (metricpreset.Result, error) {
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

func (p *source) call(ctx context.Context, path string, form url.Values) (metricpreset.Result, error) {
	target := p.base.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return metricpreset.Result{}, metricpreset.StoreDown("the metric store request cannot be made", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if p.secret != (Secret{}) {
		req.SetBasicAuth(p.secret.Username, p.secret.Password)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return metricpreset.Result{}, metricpreset.StoreDown("the metric store did not answer", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, p.max+1))
	if err != nil {
		return metricpreset.Result{}, metricpreset.Upstream("the metric store answer cannot be read", err)
	}
	if int64(len(body)) > p.max {
		return metricpreset.Result{}, metricpreset.Upstream("the metric store answer is too large", nil)
	}
	var a answer
	decodeErr := json.Unmarshal(body, &a)
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return metricpreset.Result{}, metricpreset.QueryRefused("the metric store refused the query: " + a.Error)
	case resp.StatusCode != http.StatusOK:
		if resp.StatusCode >= http.StatusInternalServerError && resp.StatusCode != http.StatusServiceUnavailable {
			return metricpreset.Result{}, metricpreset.StoreDown("the metric store answered "+resp.Status, nil)
		}
		return metricpreset.Result{}, metricpreset.Upstream("the metric store answered "+resp.Status, nil)
	case decodeErr != nil:
		return metricpreset.Result{}, metricpreset.Upstream("the metric store answer is not JSON", decodeErr)
	case a.Status != "success":
		return metricpreset.Result{}, metricpreset.Upstream("the metric store failed: "+a.ErrorType+": "+a.Error, nil)
	}
	series, err := readSeries(a.Data.ResultType, a.Data.Result)
	if err != nil {
		return metricpreset.Result{}, metricpreset.Upstream("the metric store answer cannot be read", err)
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
