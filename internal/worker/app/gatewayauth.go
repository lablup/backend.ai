package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/reconcile"
	workergatewayauth "github.com/lablup/backend.ai/internal/store/worker/gatewayauth"
	"github.com/lablup/backend.ai/internal/worker/environment"
	gatewayauthjob "github.com/lablup/backend.ai/internal/worker/periodic/gatewayauth"
)

// GatewayAuthAPI is the Service of the Manager api in the kernel namespace.
type GatewayAuthAPI struct {
	Service string `json:"service"`
	Port    int32  `json:"port"`
}

// GatewayAuthConfig is the gateway auth section of the config of the worker: what the settings of
// the authenticated Gateways name (BEP-1092). The zero value is none, and then no settings are
// written.
type GatewayAuthConfig struct {
	// API takes the ext_authz requests.
	API GatewayAuthAPI `json:"api"`
	// WebUIOrigins are the origins of the WebUI, which call the apps from a browser. The settings
	// of the Gateway do not hold them; they are for the routes of the apps.
	WebUIOrigins []string `json:"webui_origins"`
}

// ReadGatewayAuthConfig reads the JSON file of the section. An unknown key or a second value is an
// error.
func ReadGatewayAuthConfig(file string) (GatewayAuthConfig, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return GatewayAuthConfig{}, fmt.Errorf("read the gateway auth config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c GatewayAuthConfig
	if err := dec.Decode(&c); err != nil {
		return GatewayAuthConfig{}, fmt.Errorf("parse the gateway auth config %s: %w", file, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return GatewayAuthConfig{}, fmt.Errorf("parse the gateway auth config %s: %w", file, errors.New("text after the JSON value"))
	}
	if c.API.Service == "" {
		return GatewayAuthConfig{}, fmt.Errorf("the gateway auth config %s has no api.service", file)
	}
	return c, c.validate()
}

// validate checks a section that is given.
func (c GatewayAuthConfig) validate() error {
	if c.API == (GatewayAuthAPI{}) && len(c.WebUIOrigins) == 0 {
		return nil
	}
	if !regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`).MatchString(c.API.Service) {
		return fmt.Errorf("gateway auth: api.service %q is not the name of a Service", c.API.Service)
	}
	if c.API.Port < 1 || c.API.Port > 65535 {
		return fmt.Errorf("gateway auth: api.port %d is not a port", c.API.Port)
	}
	for _, origin := range c.WebUIOrigins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || origin != u.Scheme+"://"+u.Host {
			return fmt.Errorf("gateway auth: webui_origins %q is not an origin of the form https://host[:port]", origin)
		}
	}
	return nil
}

// gatewayAuthDeps are what the job of the gateway auth is built from.
type gatewayAuthDeps struct {
	pool     *pgxpool.Pool
	leases   gatewayauthjob.Leases
	runtimes *environment.Registry
	config   GatewayAuthConfig
	opts     gatewayauthjob.Options
	holder   string
}

// registerGatewayAuth registers the job that keeps the settings of the authenticated Gateways.
func registerGatewayAuth(w *reconcile.Worker, d gatewayAuthDeps) error {
	store, err := workergatewayauth.New(d.pool)
	if err != nil {
		return err
	}
	job, err := gatewayauthjob.New(gatewayauthjob.Deps{
		Store: store, Runtimes: d.runtimes, Leases: d.leases, Clock: reconcile.SystemClock{}, Holder: d.holder,
		API: gatewayauthjob.API{Service: d.config.API.Service, Port: d.config.API.Port},
	}, d.opts)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(gatewayauthjob.Name, job)
}
