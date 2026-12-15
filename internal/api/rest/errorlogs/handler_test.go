package errorlogsrest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/api/rest/errorlogs/gen"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
)

func TestRequestStatusOutOfInt32RangeIsRejected(t *testing.T) {
	big := 1<<32 + 500
	if _, err := adminFilter(gen.AdminErrorLogFilter{RequestStatus: &gen.IntFilter{Equals: &big}}); err == nil {
		t.Fatal("a requestStatus filter outside the int32 range was accepted")
	}
	ok := 500
	f, err := adminFilter(gen.AdminErrorLogFilter{RequestStatus: &gen.IntFilter{Equals: &ok}})
	if err != nil || f.RequestStatus == nil || *f.RequestStatus.Equals != 500 {
		t.Fatalf("filter = %+v, %v", f.RequestStatus, err)
	}
}

type captureOps struct {
	errorlogapi.Ops
	got errorlog.CreateInput
}

func (c *captureOps) Create(_ context.Context, in errorlog.CreateInput) (errorlog.ErrorLog, error) {
	c.got = in
	return errorlog.ErrorLog{}, nil
}

func TestCreateKeepsTheTraceback(t *testing.T) {
	ops := &captureOps{}
	tb := "Traceback: boom"
	env := gen.JSON(json.RawMessage(`{}`))
	_, err := (&Handler{ops: ops}).CreateErrorLog(t.Context(), gen.CreateErrorLogRequestObject{Body: &gen.CreateErrorLogInput{
		Severity: "error", Source: "webui", Message: "m", ContextLang: "en", ContextEnv: env, Traceback: &tb,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ops.got.Traceback == nil || *ops.got.Traceback != tb {
		t.Fatalf("traceback = %v, want %q", ops.got.Traceback, tb)
	}
}

func TestSeverityFilterRejectsAValueOutsideTheEnum(t *testing.T) {
	bad := gen.ErrorLogSeverity("loud")
	if _, err := adminFilter(gen.AdminErrorLogFilter{Severity: &gen.ErrorLogSeverityEnumFilter{Equals: &bad}}); err == nil {
		t.Fatal("a severity outside the enum was accepted")
	}
}
