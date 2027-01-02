package metrictargetsrest

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/metrictarget"
)

// The paths of the targets below the base URL.
const (
	agentTargetsPath   = "/v2/agent-metrics/targets"
	sessionTargetsPath = "/v2/session-metrics/targets"
)

const (
	bearerPrefix = "Bearer "
	errorDomain  = "metric_target"
	// undefined is the value of a label with no id (BEP-1097).
	undefined = "undefined"

	labelDataSourceID   = "__meta_backendai_data_source_id"
	labelDataSourceName = "__meta_backendai_data_source_name"
)

// Targets reads the targets.
type Targets interface {
	ListAgentTargets(ctx context.Context) ([]metrictarget.Agent, error)
	ListKernelTargets(ctx context.Context) ([]metrictarget.Kernel, error)
}

// Options are the values of the handler.
type Options struct {
	// Token is the component token a request has to carry. Empty refuses every request.
	Token string
	// MetricPort is the port the agents serve their metrics on.
	MetricPort int
}

// OpenPaths are the requests of Mount that skip the authentication of a user, each
// "<METHOD> <path>": the handler checks the component token itself.
func OpenPaths(baseURL string) []string {
	return []string{"GET " + baseURL + agentTargetsPath, "GET " + baseURL + sessionTargetsPath}
}

// Mount registers the targets on mux below baseURL.
func Mount(mux *http.ServeMux, baseURL string, targets Targets, o Options) {
	h := &handler{targets: targets, port: strconv.Itoa(o.MetricPort), enabled: o.Token != "", token: sha256.Sum256([]byte(o.Token))}
	mux.Handle("GET "+baseURL+agentTargetsPath, h.authenticate(h.agents))
	mux.Handle("GET "+baseURL+sessionTargetsPath, h.authenticate(h.sessions))
}

type handler struct {
	targets Targets
	port    string
	enabled bool
	// token is the hash of the component token.
	token [sha256.Size]byte
}

// targetGroup is a target group of the Prometheus HTTP service discovery.
type targetGroup struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels"`
}

// authenticate answers 401 to a request without the component token.
func (h *handler) authenticate(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), bearerPrefix)
		sum := sha256.Sum256([]byte(token))
		if !h.enabled || !ok || subtle.ConstantTimeCompare(sum[:], h.token[:]) != 1 {
			problem.Write(w, r, errcode.NewSystem(errorDomain, errcode.Read, errcode.Unauthorized).WithMsg("no valid component token"))
			return
		}
		next(w, r)
	})
}

func (h *handler) agents(w http.ResponseWriter, r *http.Request) {
	agents, err := h.targets.ListAgentTargets(r.Context())
	if err != nil {
		problem.Write(w, r, err)
		return
	}
	out := []targetGroup{}
	for _, a := range agents {
		labels := map[string]string{
			metric.LabelAgent:         a.ID.UUID().String(),
			metric.LabelResourceGroup: a.ResourceGroupID.UUID().String(),
		}
		if g, ok := h.group(r.Context(), a, labels); ok {
			out = append(out, g)
		}
	}
	write(w, r, out)
}

func (h *handler) sessions(w http.ResponseWriter, r *http.Request) {
	kernels, err := h.targets.ListKernelTargets(r.Context())
	if err != nil {
		problem.Write(w, r, err)
		return
	}
	out := []targetGroup{}
	for _, k := range kernels {
		user, deployment := undefined, undefined
		if k.UserID != nil {
			user = k.UserID.UUID().String()
		}
		if k.DeploymentID != nil {
			deployment = k.DeploymentID.UUID().String()
		}
		labels := map[string]string{
			metric.LabelDomain:        k.DomainID.UUID().String(),
			metric.LabelProject:       k.ProjectID.UUID().String(),
			metric.LabelResourceGroup: k.ResourceGroupID.UUID().String(),
			metric.LabelUser:          user,
			metric.LabelDeployment:    deployment,
			metric.LabelSession:       k.SessionID.UUID().String(),
			metric.LabelWorkload:      k.SessionID.UUID().String(),
			metric.LabelKernel:        k.KernelID.UUID().String(),
			metric.LabelAgent:         k.ID.UUID().String(),
		}
		if g, ok := h.group(r.Context(), k.Agent, labels); ok {
			out = append(out, g)
		}
	}
	write(w, r, out)
}

// group is the target of the agent with labels and the labels of its data source. It is not ok
// for an agent whose address has no host.
func (h *handler) group(ctx context.Context, a metrictarget.Agent, labels map[string]string) (targetGroup, bool) {
	u, err := url.Parse(a.Addr)
	if err != nil || u.Hostname() == "" {
		// The parse error repeats the address, so it is not logged.
		slog.WarnContext(ctx, "metric targets: an agent is left out, its address has no host", "agent_id", a.ID.UUID())
		return targetGroup{}, false
	}
	if a.DataSource != nil {
		labels[labelDataSourceID] = a.DataSource.ID.UUID().String()
		labels[labelDataSourceName] = a.DataSource.Name
	}
	return targetGroup{Targets: []string{net.JoinHostPort(u.Hostname(), h.port)}, Labels: labels}, true
}

func write(w http.ResponseWriter, r *http.Request, out []targetGroup) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.WarnContext(r.Context(), "metric targets: write the response", "error", err)
	}
}
