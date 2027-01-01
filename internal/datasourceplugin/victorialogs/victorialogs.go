package victorialogs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// Name is the kind of the plugin.
const Name entityext.Name = "victorialogs"

// The defaults of Options.
const (
	DefaultTimeout          = 30 * time.Second
	DefaultMaxResponseBytes = 32 << 20
)

const queryPath = "/select/logsql/query"

// checkQuery is the query of Check, one that reads next to nothing.
const checkQuery = "_time:1ms | limit 1"

// causeBytes is the most text of a failed answer kept in the cause of an error.
const causeBytes = 512

// Options are the settings of every data source of the kind.
type Options struct {
	// Timeout limits a call whose query has none, Check included. Zero means DefaultTimeout.
	Timeout time.Duration
	// MaxResponseBytes limits what one answer holds. Zero means DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// Client is the HTTP client. Nil builds one with no timeout of its own, as every
	// request has the deadline of its context. The data sources share it.
	Client *http.Client
}

// Settings is the `config` of a data source.
type Settings struct {
	QueryURLs []string `json:"query_urls" description:"The addresses of the VictoriaLogs instances that keep the same lines"`
}

// Secret is the `secret` of a data source.
type Secret struct {
	Username string `json:"username,omitempty" description:"The user of the basic authentication"`
	Password string `json:"password,omitempty" description:"The password of the basic authentication"`
}

// Provider is the plugin. Build it with NewProvider.
type Provider struct {
	descriptor datasourceplugin.Descriptor
	options    Options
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
		o.Client = &http.Client{}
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
		descriptor: datasourceplugin.Descriptor{Name: Name, Signal: datasource.SignalLog, Settings: settings, Secret: secret},
		options:    o,
	}, nil
}

// Descriptor declares the kind.
func (p *Provider) Descriptor() datasourceplugin.Descriptor { return p.descriptor }

// Configure returns the Source of cfg, a datasourceplugin.LogSource.
func (p *Provider) Configure(cfg datasourceplugin.Config) (datasourceplugin.Source, error) {
	settings, err := entityext.DecodeSettings[Settings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	if len(checkSettings(settings)) > 0 {
		return nil, errors.New("victorialogs: query_urls is not a list of addresses")
	}
	var secret Secret
	if cfg.Secret != nil {
		if err := json.Unmarshal(cfg.Secret, &secret); err != nil {
			return nil, errors.New("victorialogs: the secret does not decode")
		}
	}
	return &source{addresses: settings.QueryURLs, secret: secret, options: p.options}, nil
}

func checkSettings(s Settings) entityext.FieldErrors {
	invalid := entityext.FieldErrors{{Path: "query_urls", Rule: "invalid", Msg: "must be one or more http or https addresses with no user information, query string or fragment"}}
	if len(s.QueryURLs) == 0 {
		return invalid
	}
	for _, address := range s.QueryURLs {
		u, err := url.Parse(address)
		// A query string could hold a filter that the parameters of a query would replace.
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return invalid
		}
	}
	return nil
}

// source is a configured data source.
type source struct {
	addresses []string
	secret    Secret
	options   Options
}

// Check runs a constant query on every address and reads the answer as that of a query, which
// another service does not give.
func (s *source) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	for _, address := range s.addresses {
		body, _, err := s.post(ctx, request{address: address, form: url.Values{"query": {checkQuery}}, limit: s.options.MaxResponseBytes})
		if err != nil {
			return err
		}
		if _, err := records(body); err != nil {
			return err
		}
	}
	return nil
}

// request is one query of one instance.
type request struct {
	address string
	form    url.Values
	limit   int64
}

// post sends r and returns the body of a successful answer. Its errors are those of
// domain/logquery, and the bool says the instance could not be read (logquery.Failed).
func (s *source) post(ctx context.Context, r request) ([]byte, bool, error) {
	base, err := url.Parse(r.address)
	if err != nil {
		return nil, true, logquery.Failed(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.JoinPath(queryPath).String(), strings.NewReader(r.form.Encode()))
	if err != nil {
		return nil, true, logquery.Failed(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if s.secret != (Secret{}) {
		req.SetBasicAuth(s.secret.Username, s.secret.Password)
	}
	resp, err := s.options.Client.Do(req)
	if err != nil {
		return nil, true, logquery.Failed(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, r.limit+1))
	if err != nil {
		return nil, true, logquery.Failed(err)
	}
	cause := errors.New(resp.Status + ": " + string(body[:min(len(body), causeBytes)]))
	switch {
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusUnprocessableEntity,
		resp.StatusCode == http.StatusRequestEntityTooLarge, resp.StatusCode == http.StatusRequestURITooLong:
		return nil, false, logquery.Refused("the log store refused the query", cause)
	case resp.StatusCode != http.StatusOK:
		return nil, true, logquery.Failed(cause)
	case int64(len(body)) > r.limit:
		return nil, false, logquery.Refused("the answer of the query is too large", nil)
	}
	return body, false, nil
}
