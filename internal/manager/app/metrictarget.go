package app

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	metrictargetsrest "github.com/lablup/backend.ai/internal/api/rest/metrictargets"
	"github.com/lablup/backend.ai/internal/api/validate"
	metrictargetstore "github.com/lablup/backend.ai/internal/store/api/metrictarget"
)

const (
	// defaultAgentMetricPort is the port of the internal address of the Python agent, which
	// serves its /metrics.
	defaultAgentMetricPort = 6003
	// minMetricTokenLen is the shortest component token of the metric targets.
	minMetricTokenLen = 16
)

// metricTargetSlot is the slot of the metric targets of a bare-metal installation (BEP-1097). It
// has no GraphQL field.
type metricTargetSlot struct {
	emptySlot

	store   *metrictargetstore.Store
	options metrictargetsrest.Options
}

func (s *metricTargetSlot) build(d storeDeps) error {
	store, err := metrictargetstore.New(metrictargetstore.Deps{Pipeline: d.env})
	if err != nil {
		return err
	}
	s.store, s.options = store, d.metricTargets
	return nil
}

func (s *metricTargetSlot) mount(mux *http.ServeMux, baseURL string, _ *validate.Validator) {
	metrictargetsrest.Mount(mux, baseURL, s.store, s.options)
}

func (s *metricTargetSlot) connect(*resolver.Resolver) error {
	if s.store == nil {
		return errors.New("the metric target store is not built")
	}
	return nil
}

// openPaths lists the targets: a metric collector calls them with the component token.
func (*metricTargetSlot) openPaths() []string { return metrictargetsrest.OpenPaths(apiPrefix) }

// readMetricTargetToken reads the component token of the metric targets. An empty path is no
// token. The errors do not repeat the content of the file.
func readMetricTargetToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read the metric target token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if len(token) < minMetricTokenLen {
		return "", fmt.Errorf("the metric target token of %s has less than %d characters", path, minMetricTokenLen)
	}
	return token, nil
}
