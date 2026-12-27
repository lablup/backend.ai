package kernelsrest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	kernelsrest "github.com/lablup/backend.ai/internal/api/rest/kernels"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// devicesOps answers the devices of every kernel asked with list.
type devicesOps struct {
	sessionapi.Ops
	list []session.ReceivedDevice
}

func (f devicesOps) KernelDevicesOf(_ context.Context, ids []entity.KernelID) (query.Partial[entity.KernelID, session.KernelDeviceList], error) {
	return query.Partial[entity.KernelID, session.KernelDeviceList]{Successes: []session.KernelDeviceList{{KernelID: ids[0], Devices: f.list}}}, nil
}

func TestGetKernelDevices(t *testing.T) {
	get := func(list []session.ReceivedDevice) string {
		t.Helper()
		mux := http.NewServeMux()
		kernelsrest.Mount(mux, "/api", kernelsrest.Stores{Sessions: devicesOps{list: list}}, validate.New())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v2/kernels/"+uuid.Must(uuid.NewV7()).String()+"/devices", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if body := get(nil); !strings.Contains(body, `"devices":null`) {
		t.Errorf("unknown = %s", body)
	}
	if body := get([]session.ReceivedDevice{}); !strings.Contains(body, `"devices":[]`) {
		t.Errorf("none = %s", body)
	}
	body := get([]session.ReceivedDevice{{Memory: "1024"}})
	for _, want := range []string{`"memory":"1024"`, `"agent_device_id":null`, `"device_uuid":null`, `"driver":null`} {
		if !strings.Contains(body, want) {
			t.Errorf("hidden location: %s is not in %s", want, body)
		}
	}
	if strings.Contains(body, "attributes") {
		t.Errorf("hidden attributes are in %s", body)
	}
	body = get([]session.ReceivedDevice{{Memory: "1024", Node: &session.ReceivedDeviceNode{Driver: "gpu.nvidia.com", Attributes: []byte(`{"a":1}`)}}})
	for _, want := range []string{`"driver":"gpu.nvidia.com"`, `"attributes":{"a":1}`} {
		if !strings.Contains(body, want) {
			t.Errorf("location: %s is not in %s", want, body)
		}
	}
}
