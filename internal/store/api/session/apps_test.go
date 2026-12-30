package sessionstore_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// appsOfNew makes a session of the image of the world with the preopen ports and returns its id
// and the apps of its detail.
func (e *env) appsOfNew(t *testing.T, name string, preopen []int32) (entity.SessionID, []session.App) {
	t.Helper()
	image := entity.NewID[entity.ImageKind](e.Image)
	out, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup: session.KernelGroupInput{
			ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}, PreopenPorts: preopen,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.ID, e.appsOf(t, out.ID)
}

func (e *env) appsOf(t *testing.T, id entity.SessionID) []session.App {
	t.Helper()
	got, err := e.store.Details(e.admin, []entity.SessionID{id})
	if err != nil || len(got.Successes) != 1 {
		t.Fatalf("details = %+v, %v", got, err)
	}
	return got.Successes[0].Apps
}

func (e *env) imageLabels(t *testing.T, labels, overrides string) {
	t.Helper()
	e.Exec(t, `UPDATE images SET labels = @labels::json, label_overrides = @overrides::jsonb WHERE id = @id`,
		pgx.NamedArgs{"labels": labels, "overrides": overrides, "id": e.Image})
}

// A session keeps the apps its image and preopen ports give at the create, and a later change of
// the label changes none of them.
func TestCreateKeepsTheAppsOfTheImage(t *testing.T) {
	e := newEnv(t)
	e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:8888,sshd:tcp:2222,console:pty:3000"}`, `{}`)
	id, got := e.appsOfNew(t, "labels", []int32{8080, 8080})
	want := []session.App{
		{Name: "sshd", Protocol: session.AppTCP, Port: 2222},
		{Name: "ttyd", Protocol: session.AppHTTP, Port: 7681},
		{Name: "8080", Protocol: session.AppHTTP, Port: 8080},
		{Name: "jupyter", Protocol: session.AppHTTP, Port: 8888},
	}
	slices.SortFunc(want, func(a, b session.App) int { return int(a.Port - b.Port) })
	if !slices.Equal(got, want) {
		t.Errorf("apps = %+v, want %+v", got, want)
	}
	e.imageLabels(t, `{"ai.backend.service-ports":"jupyter:http:9999"}`, `{}`)
	if after := e.appsOf(t, id); !slices.Equal(after, want) {
		t.Errorf("apps after the label changed = %+v, want %+v", after, want)
	}
}

// The label an administrator set replaces the scanned one, a removed one leaves the image with no
// app, and a wrong entry does not fail the create.
func TestCreateReadsTheSetLabelOfTheImage(t *testing.T) {
	e := newEnv(t)
	scanned := `{"ai.backend.service-ports":"jupyter:http:8888"}`
	for _, c := range []struct {
		name, overrides string
		want            []string
	}{
		{"set", `{"ai.backend.service-ports":"jupyter:http:9090"}`, []string{"ttyd:7681", "jupyter:9090"}},
		{"removed", `{"ai.backend.service-ports":null}`, []string{"ttyd:7681"}},
		{"wrong", `{"ai.backend.service-ports":"bad:ftp:5000,low:http:80,tb:http:[6006,6007]"}`, []string{"tb:6006", "ttyd:7681"}},
	} {
		e.imageLabels(t, scanned, c.overrides)
		_, apps := e.appsOfNew(t, c.name, nil)
		got := make([]string, len(apps))
		for i, a := range apps {
			got[i] = a.Name + ":" + strconv.Itoa(int(a.Port))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: apps = %v, want %v", c.name, got, c.want)
		}
	}
}
