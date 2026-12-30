package session_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// Of one name the built-in app wins over a preopen port, and a preopen port over the image.
func TestAppsKeepTheFirstOfAName(t *testing.T) {
	got := session.Apps([]int32{8080, 8080}, []session.App{
		session.ImageApp("ttyd", "tcp", 9000),
		session.ImageApp("8080", "tcp", 9001),
		session.ImageApp("desk", "rdp", 3389),
		session.ImageApp("web", "preopen", 8081),
		session.ImageApp("desk", "http", 3390),
	})
	want := []session.App{
		{Name: "ttyd", Protocol: session.AppHTTP, Port: 7681},
		{Name: "8080", Protocol: session.AppHTTP, Port: 8080},
		{Name: "desk", Protocol: session.AppTCP, Port: 3389},
		{Name: "web", Protocol: session.AppHTTP, Port: 8081},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Apps = %+v, want %+v", got, want)
	}
}
