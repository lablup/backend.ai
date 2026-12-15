package errorlogapi_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestRequestStatusRange(t *testing.T) {
	if v, err := errorlogapi.RequestStatus(errcode.Create, 500); err != nil || v != 500 {
		t.Fatalf("RequestStatus(500) = %d, %v", v, err)
	}
	if _, err := errorlogapi.RequestStatus(errcode.Create, 1<<32+500); err == nil {
		t.Fatal("a value outside the int32 range was accepted")
	}
}
