package storagevolume_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

func TestUpdateInputValidate(t *testing.T) {
	for _, c := range []struct {
		name string
		in   storagevolume.UpdateInput
		ok   bool
	}{
		{"empty", storagevolume.UpdateInput{}, true},
		{"stale after", storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(60)}, true},
		{"stale after zero", storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Set(0)}, false},
		{"stale after null", storagevolume.UpdateInput{StatusStaleAfterSeconds: patch.Null[int]()}, false},
		{"exposure", storagevolume.UpdateInput{UsageExposure: patch.Set([]storagevolume.UsageField{storagevolume.UsageUsedBytes})}, true},
		{"exposure null", storagevolume.UpdateInput{UsageExposure: patch.Null[[]storagevolume.UsageField]()}, false},
		{"exposure twice", storagevolume.UpdateInput{UsageExposure: patch.Set([]storagevolume.UsageField{storagevolume.UsageUsedBytes, storagevolume.UsageUsedBytes})}, false},
		{"exposure unknown", storagevolume.UpdateInput{UsageExposure: patch.Set([]storagevolume.UsageField{"inodes"})}, false},
	} {
		if err := c.in.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestPermissionName(t *testing.T) {
	want := map[storagevolume.Permission]string{
		storagevolume.PermissionCreate:         "create",
		storagevolume.PermissionModify:         "modify",
		storagevolume.PermissionDelete:         "delete",
		storagevolume.PermissionMountInSession: "mount_in_session",
		storagevolume.PermissionUploadFile:     "upload_file",
		storagevolume.PermissionDownloadFile:   "download_file",
		storagevolume.PermissionInviteOthers:   "invite_others",
		storagevolume.PermissionSetUserPerm:    "set_user_perm",
	}
	for p, name := range want {
		if got := p.Name(); got != name {
			t.Errorf("Permission(%q).Name() = %q, want %q", p, got, name)
		}
	}
}

func TestFilterHasState(t *testing.T) {
	if (storagevolume.Filter{}).HasState() {
		t.Error("the zero filter names no state")
	}
	state := &query.EnumFilter[lifecycle.State]{}
	if !(storagevolume.Filter{Or: []storagevolume.Filter{{State: state}}}).HasState() {
		t.Error("a state in a nested filter counts")
	}
}
