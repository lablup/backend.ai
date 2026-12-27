package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// kernelDevices answers every kernel asked, with the devices list, and counts the device reads.
type kernelDevices struct {
	sessionapi.Ops
	list  []session.ReceivedDevice
	reads *int
}

func (kernelDevices) BulkGetKernels(_ context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.Kernel], error) {
	var out query.Partial[entity.KernelID, session.Kernel]
	for _, id := range ids {
		out.Successes = append(out.Successes, session.Kernel{ID: id})
	}
	return out, nil
}

func (f kernelDevices) KernelDevicesOf(_ context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.KernelDeviceList], error) {
	*f.reads++
	var out query.Partial[entity.KernelID, session.KernelDeviceList]
	for _, id := range ids {
		out.Successes = append(out.Successes, session.KernelDeviceList{KernelID: id, Devices: f.list})
	}
	return out, nil
}

func TestKernelDevicesField(t *testing.T) {
	for want, list := range map[string][]session.ReceivedDevice{
		`"devices":null`: nil,
		`"devices":[]`:   {},
		`"devices":[{"memory":"1024","deviceUuid":null,"agentDevice":null}]`: {{Memory: "1024"}},
	} {
		reads := 0
		// NewHandler takes root to make the loaders of a request; the long wait keeps the two
		// kernels in one batch on a slow machine.
		root := &resolver.Resolver{Options: resolver.Options{NodeWait: 200 * time.Millisecond}}
		root.UseSessions(kernelDevices{list: list, reads: &reads})
		h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
		body, err := json.Marshal(map[string]any{"query": `{ a: kernel(id: "` + uuid.Must(uuid.NewV7()).String() + `") { devices { memory deviceUuid agentDevice { pool } } } b: kernel(id: "` +
			uuid.Must(uuid.NewV7()).String() + `") { devices { memory deviceUuid agentDevice { pool } } } }`})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Body.String(); strings.Count(got, want) != 2 || reads != 1 {
			t.Errorf("want %s twice, got %s (%d reads)", want, got, reads)
		}
	}
}
