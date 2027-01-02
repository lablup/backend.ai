package deployment_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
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

// The shared memory of a profile is stored as text, so the resource options read from a
// revision are taken by a request again. That of 0 is read by a replica only.
func TestCompleteRevisionStoresTheSharedMemoryAsText(t *testing.T) {
	for name, c := range map[string]struct {
		shmem     int64
		want      string
		requested bool
	}{
		"a size": {shmem: 1048576, want: `{"shmem":"1048576"}`, requested: true},
		"zero":   {shmem: 0, want: `{"shmem":"0"}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := deployment.CompleteRevision(deployment.RevisionDraft{ResourceOpts: []byte(`{}`)}, []sessionvalues.Profile{{Shmem: &c.shmem}})
			if err != nil {
				t.Fatal(err)
			}
			if string(got.ResourceOpts) != c.want {
				t.Fatalf("resource options = %s, want %s", got.ResourceOpts, c.want)
			}
			if stored, err := resourceopts.StoredShmem(got.ResourceOpts); err != nil || stored == nil || *stored != c.shmem {
				t.Errorf("stored shared memory = %v, %v", stored, err)
			}
			if err := deployment.CheckResourceOpts(errcode.Create, got.ResourceOpts); (err == nil) != c.requested {
				t.Errorf("a request with the options: %v", err)
			}
		})
	}
}

// A value a replica cannot read is refused, also when no profile sets it.
func TestCompleteRevisionRefusesValuesAReplicaCannotRead(t *testing.T) {
	for name, d := range map[string]deployment.RevisionDraft{
		"an environment that is no object":     {Environ: []byte(`[1]`)},
		"an environment value that is no text": {Environ: []byte(`{"A":1}`)},
		"resource options that are no object":  {ResourceOpts: []byte(`"x"`)},
		"a resource option that is not known":  {ResourceOpts: []byte(`{"other":1}`)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := deployment.CompleteRevision(d, nil); err == nil {
				t.Error("err = nil, want a refusal")
			}
		})
	}
}
