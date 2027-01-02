package deployment_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

// Each value of a completion is that of the first profile that sets it, as a replica took it.
func TestCompleteRevisionTakesTheProfilesInOrder(t *testing.T) {
	uid, gid, later := int32(1), int32(2), int32(3)
	yes := true
	script, start := "script", "start"
	got, err := deployment.CompleteRevision(deployment.RevisionDraft{
		Environ: []byte(`{}`), ResourceOpts: []byte(`{}`), Entrypoint: []string{"/run"},
	}, []sessionvalues.Profile{
		{SupplementaryGIDs: []int32{10}, StartupCommand: &start},
		{UID: &uid, MainGID: &gid, SupplementaryGIDs: []int32{10, 11}, Environ: []sessionvalues.EnvironInput{{Key: "A", Value: "1"}}},
		{UID: &later, UseSudo: &yes, BootstrapScript: &script, Environ: []sessionvalues.EnvironInput{{Key: "B", Value: "2"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := got.Content
	if c.UID == nil || *c.UID != 1 || c.MainGID == nil || *c.MainGID != 2 || !slices.Equal(c.SupplementaryGIDs, []int32{10, 11}) || !c.UseSudo {
		t.Errorf("content = %+v", c)
	}
	if string(got.Environ) != `{"A":"1"}` || got.BootstrapScript == nil || *got.BootstrapScript != script {
		t.Errorf("environ %s, bootstrap %v", got.Environ, got.BootstrapScript)
	}
	// An image whose CMD is not saved has no known command.
	if c.ImageCommand != nil {
		t.Errorf("command = %v, want unknown", c.ImageCommand)
	}
}
