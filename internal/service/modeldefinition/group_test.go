package modeldefinitionservice_test

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
)

// groupStore asks for the folder of the volume named by each component and keeps the files the
// write was given.
type groupStore struct {
	volumes map[string]string
	files   map[string]deployment.ModelFile
}

func (s *groupStore) DeploymentGroupFileRequests(context.Context, deployment.CreateDeploymentGroupInput) (map[string]deployment.ModelFileRequest, error) {
	out := map[string]deployment.ModelFileRequest{}
	for name, volume := range s.volumes {
		out[name] = deployment.ModelFileRequest{Needed: true, Folder: deployment.ModelFolder{VolumeName: volume, DefinitionPath: "m.yaml"}}
	}
	return out, nil
}

func (s *groupStore) DeploymentGroupComponentFileRequest(context.Context, deployment.AddDeploymentGroupComponentInput) (deployment.ModelFileRequest, error) {
	return deployment.ModelFileRequest{}, nil
}

func (s *groupStore) CreateDeploymentGroup(_ context.Context, _ deployment.CreateDeploymentGroupInput, files map[string]deployment.ModelFile) (deployment.DeploymentGroup, error) {
	s.files = files
	return deployment.DeploymentGroup{}, nil
}

func (s *groupStore) AddDeploymentGroupComponent(context.Context, deployment.AddDeploymentGroupComponentInput, deployment.ModelFile) (deployment.DeploymentGroup, error) {
	return deployment.DeploymentGroup{}, nil
}

// proxy counts the reads of each volume. It does not answer for the volume hung until the
// context ends, and cannot serve the volume down.
type proxy struct{ reads map[string]int }

func (p *proxy) ReadFile(ctx context.Context, folder vfolder.Folder, _ string) (vfolder.FileContent, error) {
	p.reads[folder.VolumeName]++
	switch folder.VolumeName {
	case "hung":
		<-ctx.Done()
		return vfolder.FileContent{}, ctx.Err()
	case "down":
		return vfolder.FileContent{State: vfolder.FileUnavailable, Reason: "down"}, nil
	}
	return read("models: []"), nil
}

func TestGroupWriterReadsTheFiles(t *testing.T) {
	create := deployment.CreateInput{Name: "m", Revision: deployment.RevisionInput{ModelMount: &deployment.ModelMountInput{}}}
	for name, c := range map[string]struct {
		volumes []string
		reads   map[string]int
		failed  []bool
	}{
		"each folder once":                  {[]string{"a", "a", "b"}, map[string]int{"a": 1, "b": 1}, []bool{false, false, false}},
		"stops at the first unavailable":    {[]string{"a", "down", "b", "a"}, map[string]int{"a": 1, "down": 1}, []bool{false, true, true, false}},
		"the deadline is of the whole list": {[]string{"hung", "b", "c"}, map[string]int{"hung": 1}, []bool{true, true, true}},
	} {
		t.Run(name, func(t *testing.T) {
			p := &proxy{reads: map[string]int{}}
			reader, err := modeldefinitionservice.NewReader(p)
			if err != nil {
				t.Fatal(err)
			}
			store := &groupStore{volumes: map[string]string{}}
			w, err := modeldefinitionservice.NewGroupWriter(store, reader, modeldefinitionservice.GroupOptions{ReadTimeout: time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			in := deployment.CreateDeploymentGroupInput{Name: "svc"}
			names := []string{"c0", "c1", "c2", "c3"}[:len(c.volumes)]
			for i, n := range names {
				store.volumes[n] = c.volumes[i]
				in.Components = append(in.Components, deployment.DeploymentGroupComponentInput{Name: n, Kind: deployment.ComponentModelDeployment, Create: create})
			}
			if _, err := w.CreateDeploymentGroup(t.Context(), in); err != nil {
				t.Fatal(err)
			}
			for i, n := range names {
				err := store.files[n].Err
				if kind, _ := errcode.KindOf(err); (err != nil) != c.failed[i] || (err != nil && kind != errcode.Unavailable) {
					t.Errorf("%s: err = %v, want failed %v", n, err, c.failed[i])
				}
			}
			for v, n := range p.reads {
				if c.reads[v] != n {
					t.Errorf("reads = %v, want %v", p.reads, c.reads)
					break
				}
			}
		})
	}
}
