package resolver

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

func TestVFolderNodeCarriesTheQuotaScopeUsage(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	got := vfolderNode(vfolder.VFolder{QuotaScopeUsage: &vfolder.QuotaScopeUsage{UsedBytes: 0, ComputedAt: at}})
	if u := got.QuotaScopeUsage; u == nil || u.UsedBytes != 0 || !u.ComputedAt.Equal(at) {
		t.Errorf("usage = %+v, want 0 bytes computed at %s", u, at)
	}
	if none := vfolderNode(vfolder.VFolder{}); none.QuotaScopeUsage != nil {
		t.Errorf("an unfilled vfolder = %+v, want null", none.QuotaScopeUsage)
	}
}
