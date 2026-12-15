package errorlogsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/errorlogs/gen"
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
