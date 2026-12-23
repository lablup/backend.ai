package revisionportsjob

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// fakeFiles answers the files by `<folder>/<path>`; a volume of down does not answer.
type fakeFiles struct {
	files map[string]string
	down  map[string]bool
	// hung holds the keys whose read times out.
	hung map[string]bool
	// gone holds the keys whose folder cannot be opened.
	gone map[string]bool
	// states holds the keys the Storage Proxy answers with no content.
	states map[string]vfolder.FileState
	reads  []string
}

func (f *fakeFiles) Serves(volume string) bool { return volume != "unknown" }

func (f *fakeFiles) ReadFile(_ context.Context, folder vfolder.Folder, path string) (vfolder.FileContent, error) {
	key := folder.RelativePath + "/" + path
	f.reads = append(f.reads, key)
	if f.down[folder.VolumeName] {
		return vfolder.FileContent{}, errors.New("no answer")
	}
	if f.hung[key] {
		return vfolder.FileContent{State: vfolder.FileTimedOut}, nil
	}
	if f.gone[key] {
		return vfolder.FileContent{State: vfolder.FileUnavailable}, nil
	}
	if state, ok := f.states[key]; ok {
		return vfolder.FileContent{State: state}, nil
	}
	data, ok := f.files[key]
	if !ok {
		return vfolder.FileContent{State: vfolder.FileMissing}, nil
	}
	return vfolder.FileContent{State: vfolder.FileRead, Data: []byte(data)}, nil
}

type stoppedClock struct{ now time.Time }

func (c *stoppedClock) Now() time.Time                     { return c.now }
func (*stoppedClock) After(time.Duration) <-chan time.Time { return nil }

func fileRevision(n byte, volume, folder, path string) deployment.PortlessRevision {
	return deployment.PortlessRevision{
		ID: entity.NewFieldID[deployment.RevisionKind](uuid.UUID{15: n}), ReadsFiles: true,
		Folder: deployment.ModelFolder{VolumeName: volume, RelativePath: folder, DefinitionPath: path},
	}
}

const yamlPort = "models: [{service: {port: 8000}}]"

// A revision is filled from the file it names or from the default names; one with a bad or no file
// is left, is read less often and does not stop the others, and a volume that does not answer is
// tried again by the next pass.
func TestOnceFillsFromFiles(t *testing.T) {
	store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{
		fileRevision(1, "a", "missing", ""), fileRevision(2, "a", "bad", ""), fileRevision(3, "a", "yml", ""),
		fileRevision(4, "a", "named", "conf/m.toml"), fileRevision(5, "b", "b1", ""), fileRevision(6, "b", "b2", ""),
		fileRevision(7, "", "not-ready", ""), fileRevision(8, "unknown", "x", ""),
	}}
	files := &fakeFiles{down: map[string]bool{"b": true}, files: map[string]string{
		"bad/model-definition.yaml": "models: [", "yml/model-definition.yml": yamlPort,
		"named/conf/m.toml":        "[[models]]\n[models.service]\nport = 8001\n",
		"b1/model-definition.yaml": yamlPort, "b2/model-definition.yaml": yamlPort,
	}}
	clock := &stoppedClock{now: time.Unix(1000, 0)}
	j, err := New(store, files, Options{Interval: time.Minute}, clock)
	if err != nil {
		t.Fatal(err)
	}
	pass := func() []string {
		t.Helper()
		files.reads = nil
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		return files.reads
	}
	pass()
	filled := func(i int) bool { _, ok := store.filled[store.rows[i].ID]; return ok }
	if len(store.filled) != 2 || !filled(2) || store.filled[store.rows[3].ID].Ports[0].Port != 8001 {
		t.Fatalf("filled = %v", store.filled)
	}
	// The filled ones are not listed again.
	store.rows = slices.DeleteFunc(store.rows, func(r deployment.PortlessRevision) bool { _, ok := store.filled[r.ID]; return ok })
	files.down = nil
	if got := pass(); !slices.Equal(got, []string{"b1/model-definition.yaml", "b2/model-definition.yaml"}) {
		t.Errorf("second pass read %v", got)
	}
	store.rows = slices.DeleteFunc(store.rows, func(r deployment.PortlessRevision) bool { _, ok := store.filled[r.ID]; return ok })
	// After the interval the failed ones are read again, then after twice the interval.
	for _, step := range []struct {
		wait  time.Duration
		reads int
	}{{time.Minute, 3}, {time.Minute, 0}, {time.Minute, 3}} {
		clock.now = clock.now.Add(step.wait)
		if got := pass(); len(got) != step.reads {
			t.Errorf("read %v, want %d reads", got, step.reads)
		}
	}
}

// A pass reads at most Options.FileReads files and the next one goes on after it.
func TestOnceReadsFilesInTurn(t *testing.T) {
	store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}}
	for n := range byte(3) {
		store.rows = append(store.rows, fileRevision(n+1, "a", string(rune('a'+n)), "m.yaml"))
	}
	files := &fakeFiles{down: map[string]bool{}}
	j, err := New(store, files, Options{FileReads: 2}, &stoppedClock{now: time.Unix(1000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"a/m.yaml", "b/m.yaml"}, {"c/m.yaml"}} {
		files.reads = nil
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(files.reads, want) {
			t.Errorf("read %v, want %v", files.reads, want)
		}
	}
}

// A read that times out does not hold the revisions of its volume after it.
func TestOnceReadsPastAHungFolder(t *testing.T) {
	store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{
		fileRevision(1, "a", "hung", "m.yaml"), fileRevision(2, "a", "ok", "m.yaml"),
	}}
	files := &fakeFiles{hung: map[string]bool{"hung/m.yaml": true}, files: map[string]string{"ok/m.yaml": yamlPort}}
	clock := &stoppedClock{now: time.Unix(1000, 0)}
	j, err := New(store, files, Options{Interval: time.Minute}, clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"hung/m.yaml"}, {"ok/m.yaml", "hung/m.yaml"}} {
		files.reads = nil
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(files.reads, want) {
			t.Errorf("read %v, want %v", files.reads, want)
		}
		clock.now = clock.now.Add(time.Minute)
	}
	if _, ok := store.filled[store.rows[1].ID]; !ok {
		t.Errorf("filled = %v", store.filled)
	}
}

// The reads of a pass stop at the first revision that does not fit, which the next pass starts with.
func TestOnceStartsWithTheRevisionThatDidNotFit(t *testing.T) {
	store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{
		fileRevision(1, "a", "a", "m.yaml"), fileRevision(2, "a", "b", ""), fileRevision(3, "a", "c", "m.yaml"),
	}}
	files := &fakeFiles{}
	j, err := New(store, files, Options{FileReads: 2}, &stoppedClock{now: time.Unix(1000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"a/m.yaml"}, {"b/model-definition.yaml", "b/model-definition.yml"}} {
		files.reads = nil
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(files.reads, want) {
			t.Errorf("read %v, want %v", files.reads, want)
		}
	}
}

// Folders that are gone are put off, so a revision whose read timed out gets its turn.
func TestOnceReadsASlowRevisionAmongGoneFolders(t *testing.T) {
	store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{
		fileRevision(1, "a", "hung", "m.yaml"), fileRevision(2, "b", "gone1", "m.yaml"), fileRevision(3, "b", "gone2", "m.yaml"),
	}}
	files := &fakeFiles{
		hung: map[string]bool{"hung/m.yaml": true},
		gone: map[string]bool{"gone1/m.yaml": true, "gone2/m.yaml": true},
	}
	clock := &stoppedClock{now: time.Unix(1000, 0)}
	j, err := New(store, files, Options{Interval: time.Minute, FileReads: 2}, clock)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for range 4 {
		files.reads = nil
		if err := j.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		reads = append(reads, files.reads...)
		clock.now = clock.now.Add(time.Minute)
	}
	hung := 0
	for _, r := range reads {
		if r == "hung/m.yaml" {
			hung++
		}
	}
	if hung < 2 {
		t.Errorf("read %v, want the hung one again", reads)
	}
}

// A revision whose files are all missing is filled from the database: the default of the runtime
// variant under the override.
func TestOnceFillsWithoutAFile(t *testing.T) {
	const (
		def      = `{"models": [{"service": {"port": 8080}}]}`
		override = `{"models": [{"service": {"port": 9001, "health_check": {"enable": true, "path": "/health"}}}]}`
	)
	for name, c := range map[string]struct {
		def, override, path string
		files               map[string]string
		port                int32
		check               bool
	}{
		"override":               {override: override, port: 9001, check: true},
		"default":                {def: def, port: 8080},
		"override over default":  {def: def, override: override, port: 9001, check: true},
		"named file is missing":  {def: def, path: "conf/m.yaml", port: 8080},
		"file with no document":  {def: def, files: map[string]string{"a/model-definition.yaml": ""}, port: 8080},
		"file over the default":  {def: def, files: map[string]string{"a/model-definition.yml": yamlPort}, port: 8000},
		"override over the file": {override: override, files: map[string]string{"a/model-definition.yaml": yamlPort}, port: 9001, check: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := fileRevision(1, "a", "a", c.path)
			r.Default, r.Override = []byte(c.def), []byte(c.override)
			store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{r}}
			j, err := New(store, &fakeFiles{files: c.files}, Options{}, &stoppedClock{now: time.Unix(1000, 0)})
			if err != nil {
				t.Fatal(err)
			}
			if err := j.Once(t.Context()); err != nil {
				t.Fatal(err)
			}
			got := store.filled[r.ID]
			if len(got.Ports) != 1 || got.Ports[0].Port != c.port || (got.HealthCheck != nil) != c.check {
				t.Errorf("filled = %+v, want port %d, health check %t", got, c.port, c.check)
			}
		})
	}
}

// A revision whose file may be there but was not read, and one no source gives a port, stays empty
// and is read again.
func TestOnceLeavesARevisionToReadAgain(t *testing.T) {
	const (
		first  = "a/model-definition.yaml"
		second = "a/model-definition.yml"
		def    = `{"models": [{"service": {"port": 8080}}]}`
	)
	state := func(key string, s vfolder.FileState) *fakeFiles {
		return &fakeFiles{states: map[string]vfolder.FileState{key: s}}
	}
	for name, c := range map[string]struct {
		def   string
		files *fakeFiles
	}{
		"refused":           {def: def, files: state(first, vfolder.FileRefused)},
		"too large":         {def: def, files: state(second, vfolder.FileTooLarge)},
		"not valid":         {def: def, files: &fakeFiles{files: map[string]string{first: "models: ["}}},
		"timed out":         {def: def, files: state(second, vfolder.FileTimedOut)},
		"unavailable":       {def: def, files: state(first, vfolder.FileUnavailable)},
		"no answer":         {def: def, files: &fakeFiles{down: map[string]bool{"a": true}}},
		"no port":           {files: &fakeFiles{}},
		"no port in a file": {files: &fakeFiles{files: map[string]string{first: "models: [{}]"}}},
	} {
		t.Run(name, func(t *testing.T) {
			r := fileRevision(1, "a", "a", "")
			r.Default = []byte(c.def)
			store := &fakeStore{filled: map[deployment.RevisionID]deployment.Serving{}, rows: []deployment.PortlessRevision{r}}
			clock := &stoppedClock{now: time.Unix(1000, 0)}
			j, err := New(store, c.files, Options{}, clock)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				c.files.reads = nil
				if err := j.Once(t.Context()); err != nil {
					t.Fatal(err)
				}
				if len(store.filled) != 0 || len(c.files.reads) == 0 {
					t.Fatalf("filled = %v, read %v", store.filled, c.files.reads)
				}
				clock.now = clock.now.Add(maxInterval)
			}
		})
	}
}
