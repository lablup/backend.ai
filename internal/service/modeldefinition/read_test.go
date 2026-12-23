package modeldefinitionservice_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
)

// files answers each path with its content; a path it does not have is missing.
type files struct {
	content map[string]vfolder.FileContent
	err     error
	asked   []string
}

func (f *files) ReadFile(_ context.Context, _ vfolder.Folder, path string) (vfolder.FileContent, error) {
	f.asked = append(f.asked, path)
	if c, ok := f.content[path]; ok {
		return c, f.err
	}
	return vfolder.FileContent{State: vfolder.FileMissing}, f.err
}

func read(data string) vfolder.FileContent {
	return vfolder.FileContent{State: vfolder.FileRead, Data: []byte(data)}
}

func readFile(t *testing.T, f *files, folder deployment.ModelFolder) deployment.ModelFile {
	t.Helper()
	r, err := modeldefinitionservice.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	return r.Read(t.Context(), errcode.Create, folder)
}

func TestReadTakesTheNamedFileOrTheDefaultNames(t *testing.T) {
	folder := deployment.ModelFolder{VolumeName: "v"}
	yaml := "models: [{service: {port: 8000}}]"
	f := &files{content: map[string]vfolder.FileContent{"model-definition.yml": read(yaml)}}
	got := readFile(t, f, folder)
	if got.Err != nil || !got.Asked || !strings.Contains(string(got.Definition), "8000") {
		t.Fatalf("file = %+v", got)
	}
	if !slices.Equal(f.asked, []string{"model-definition.yaml", "model-definition.yml"}) {
		t.Errorf("asked = %v", f.asked)
	}
	folder.DefinitionPath = "./conf/m.toml"
	f = &files{content: map[string]vfolder.FileContent{"conf/m.toml": read("[[models]]\n[models.service]\nport = 9000\n")}}
	got = readFile(t, f, folder)
	if got.Err != nil || !strings.Contains(string(got.Definition), "9000") {
		t.Fatalf("file = %+v", got)
	}
}

func TestReadOfAFolderWithNoFileIsNoErrorUnlessThePathIsNamed(t *testing.T) {
	got := readFile(t, &files{}, deployment.ModelFolder{VolumeName: "v"})
	if got.Err != nil || got.Definition != nil || !got.Asked {
		t.Fatalf("file = %+v", got)
	}
	for _, folder := range []deployment.ModelFolder{{VolumeName: "v", DefinitionPath: "m.yaml"}, {DefinitionPath: "m.yaml"}} {
		got = readFile(t, &files{}, folder)
		if kind, _ := errcode.KindOf(got.Err); kind != errcode.InvalidInput || !strings.Contains(got.Err.Error(), "model definition file") {
			t.Errorf("err = %v", got.Err)
		}
	}
	f := &files{}
	const why = "the model folder is unmanaged"
	if got = readFile(t, f, deployment.ModelFolder{Unreadable: why}); got.Err != nil || len(f.asked) != 0 || got.Unreadable != why {
		t.Errorf("a folder on no volume: %+v, asked %v", got, f.asked)
	}
	if got = readFile(t, f, deployment.ModelFolder{Unreadable: why, DefinitionPath: "m.yaml"}); got.Err == nil || !strings.Contains(got.Err.Error(), why) {
		t.Errorf("a named file of a folder that cannot be read: %v", got.Err)
	}
}

func TestReadFailures(t *testing.T) {
	long := "models: [{service: {port: " + strings.Repeat("x", 2000) + "}}]\n\t: bad"
	for _, c := range []struct {
		name  string
		files files
		kind  errcode.Kind
	}{
		{"not valid", files{content: map[string]vfolder.FileContent{"model-definition.yaml": read(long)}}, errcode.InvalidInput},
		{"too large", files{content: map[string]vfolder.FileContent{"model-definition.yaml": {State: vfolder.FileTooLarge, Reason: "over"}}}, errcode.InvalidInput},
		{"refused", files{content: map[string]vfolder.FileContent{"model-definition.yaml": {State: vfolder.FileRefused, Reason: "a link"}}}, errcode.InvalidInput},
		{"unavailable", files{content: map[string]vfolder.FileContent{"model-definition.yaml": {State: vfolder.FileUnavailable}}}, errcode.Unavailable},
		{"no proxy", files{err: errors.New("no storage proxy serves the volume")}, errcode.Unavailable},
	} {
		got := readFile(t, &c.files, deployment.ModelFolder{VolumeName: "v"})
		if kind, _ := errcode.KindOf(got.Err); kind != c.kind || got.Definition != nil || len(got.Err.Error()) > 400 {
			t.Errorf("%s: err = %v, want %s", c.name, got.Err, c.kind)
		}
	}
}

// creatorStore records the order of the calls.
type creatorStore struct {
	request deployment.ModelFileRequest
	err     error
	files   *files
	calls   []string
	got     deployment.ModelFile
}

func (s *creatorStore) ModelFileRequest(context.Context, deployment.CreateInput) (deployment.ModelFileRequest, error) {
	s.calls = append(s.calls, "request")
	return s.request, s.err
}

func (s *creatorStore) CreateModel(_ context.Context, _ deployment.CreateInput, file deployment.ModelFile) (deployment.ModelDeployment, error) {
	if len(s.files.asked) > 0 {
		s.calls = append(s.calls, "read")
	}
	s.calls = append(s.calls, "create")
	s.got = file
	return deployment.ModelDeployment{}, nil
}

func (s *creatorStore) Create(ctx context.Context, in deployment.CreateInput, file deployment.ModelFile) (deployment.Deployment, error) {
	_, err := s.CreateModel(ctx, in, file)
	return deployment.Deployment{}, err
}

func (s *creatorStore) ModelRevisionFileRequest(ctx context.Context, _ deployment.AddModelRevisionInput) (deployment.ModelFileRequest, error) {
	return s.ModelFileRequest(ctx, deployment.CreateInput{})
}

func (s *creatorStore) RevisionFileRequest(ctx context.Context, _ deployment.AddRevisionInput) (deployment.ModelFileRequest, error) {
	return s.ModelFileRequest(ctx, deployment.CreateInput{})
}

func (s *creatorStore) AddModelRevision(ctx context.Context, _ deployment.AddModelRevisionInput, file deployment.ModelFile) (deployment.ModelRevision, error) {
	_, err := s.CreateModel(ctx, deployment.CreateInput{}, file)
	return deployment.ModelRevision{}, err
}

func (s *creatorStore) AddRevision(ctx context.Context, _ deployment.AddRevisionInput, file deployment.ModelFile) (deployment.Revision, error) {
	_, err := s.CreateModel(ctx, deployment.CreateInput{}, file)
	return deployment.Revision{}, err
}

func TestAddsReadBetweenTheRequestAndTheWrite(t *testing.T) {
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	model := deployment.RevisionInput{ModelMount: &deployment.ModelMountInput{VFolderID: folder}}
	for _, c := range []struct {
		name  string
		add   func(w *modeldefinitionservice.Writer) error
		calls []string
	}{
		{"deployment with a model", func(w *modeldefinitionservice.Writer) error {
			_, err := w.Create(t.Context(), deployment.CreateInput{Name: "m", Revision: model})
			return err
		}, []string{"request", "read", "create"}},
		{"deployment with no model", func(w *modeldefinitionservice.Writer) error {
			_, err := w.Create(t.Context(), deployment.CreateInput{})
			return err
		}, []string{"create"}},
		{"model revision", func(w *modeldefinitionservice.Writer) error {
			_, err := w.AddModelRevision(t.Context(), deployment.AddModelRevisionInput{Revision: model})
			return err
		}, []string{"request", "read", "create"}},
		{"revision with a model", func(w *modeldefinitionservice.Writer) error {
			_, err := w.AddRevision(t.Context(), deployment.AddRevisionInput{Revision: model})
			return err
		}, []string{"request", "read", "create"}},
		{"revision with no model", func(w *modeldefinitionservice.Writer) error {
			_, err := w.AddRevision(t.Context(), deployment.AddRevisionInput{})
			return err
		}, []string{"create"}},
	} {
		f := &files{}
		s := &creatorStore{request: deployment.ModelFileRequest{Needed: true, Folder: deployment.ModelFolder{VolumeName: "v"}}, files: f}
		reader, err := modeldefinitionservice.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		writer, err := modeldefinitionservice.NewWriter(s, reader)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.add(writer); err != nil || !slices.Equal(s.calls, c.calls) {
			t.Errorf("%s: calls = %v, %v", c.name, s.calls, err)
		}
	}
}

func TestCreateModelReadsBetweenTheRequestAndTheWrite(t *testing.T) {
	needed := deployment.ModelFileRequest{Needed: true, Folder: deployment.ModelFolder{VolumeName: "v"}}
	for _, c := range []struct {
		name    string
		request deployment.ModelFileRequest
		err     error
		calls   []string
	}{
		{"file needed", needed, nil, []string{"request", "read", "create"}},
		{"file not needed", deployment.ModelFileRequest{}, nil, []string{"request", "create"}},
		// A request whose first read failed reads nothing, and the write gets the error.
		{"request failed", needed, errcode.Unavailable, []string{"request", "create"}},
	} {
		f := &files{}
		s := &creatorStore{request: c.request, err: c.err, files: f}
		reader, err := modeldefinitionservice.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		writer, err := modeldefinitionservice.NewWriter(s, reader)
		if err != nil {
			t.Fatal(err)
		}
		in := deployment.CreateInput{Name: "m", Revision: deployment.RevisionInput{ModelMount: &deployment.ModelMountInput{}}}
		_, err = writer.CreateModel(t.Context(), in)
		if err != nil || !slices.Equal(s.calls, c.calls) || s.got.Asked != (c.request.Needed || c.err != nil) || !errors.Is(s.got.Err, c.err) {
			t.Errorf("%s: calls = %v, file = %+v, %v", c.name, s.calls, s.got, err)
		}
	}
}
