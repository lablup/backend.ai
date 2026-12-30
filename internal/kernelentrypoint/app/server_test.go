package app

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/routine"
)

// socketPath is a short path: the path of a unix socket is limited.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ke")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir + "/apps.sock"
}

// serve serves the apps on a socket for the test.
func serve(t *testing.T, m *apps) string {
	t.Helper()
	path := socketPath(t)
	ln, err := listenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := routine.NewGroup(context.Background())
	g.Go(newAppServer(ln, m))
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	})
	return path
}

type answerOf struct {
	out  string
	code int
}

func ask(t *testing.T, socket, input string, args ...string) answerOf {
	t.Helper()
	var out bytes.Buffer
	code := appCommand{socket: socket, in: strings.NewReader(input), out: &out}.run(t.Context(), args)
	return answerOf{strings.TrimSpace(out.String()), code}
}

func TestAppCommands(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("the command drops root to the user of the environment")
	}
	a := newAppTest(t, "exec sleep 100")
	a.open(t)
	path := serve(t, a.apps)
	// A client that sends nothing holds up no other.
	idle, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idle.Close() })
	running := `{"success":true,"apps":[{"name":"web","ports":[` + strconv.Itoa(a.port) + `]}]}`
	for _, step := range []struct {
		input string
		args  []string
		want  answerOf
	}{
		{"", []string{"start", "web"}, answerOf{`{"success":true}`, 0}},
		{`{"environ":{"TOKEN":"secret"}}`, []string{"start", "web"}, answerOf{`{"success":true}`, 0}},
		{"", []string{"list"}, answerOf{running, 0}},
		{"", []string{"stop", "web"}, answerOf{`{"success":true}`, 0}},
		{"", []string{"list"}, answerOf{`{"success":true}`, 0}},
		{"", []string{"start", "../x y"}, answerOf{`{"success":false,"reason":"the kernel has no app of this name"}`, 1}},
		{"secret", []string{"start", "web"}, answerOf{`{"success":false,"reason":"the request is too large or is not a request to start an app"}`, 1}},
		{strings.Repeat(" ", kernelentrypoint.MaxAppRequestBytes+1), []string{"start", "web"}, answerOf{`{"success":false,"reason":"the request is too large"}`, 1}},
	} {
		if got := ask(t, path, step.input, step.args...); got != step.want {
			t.Errorf("%v: %v, want %v", step.args, got, step.want)
		}
	}
}

func TestAppServerRefusesALargeBody(t *testing.T) {
	path := serve(t, newAppTest(t, "exit 1").apps)
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	size := kernelentrypoint.MaxAppRequestBytes + 2
	head := "POST /v1/apps/web/start HTTP/1.1\r\nHost: x\r\nConnection: close\r\nContent-Length: " + strconv.Itoa(size) + "\r\n\r\n"
	// The server answers before it read all of it, so the rest of the write may fail.
	_, _ = io.WriteString(conn, head+`{"environ":{"A":"`+strings.Repeat("a", size-17))
	got, _ := io.ReadAll(conn)
	if !strings.Contains(string(got), "the request is too large") {
		t.Errorf("answer = %.200s", got)
	}
}

func TestUsageOfTheAppCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"start"}, {"start", ""}, {"list", "web"}, {"restart", "web"}} {
		if got := ask(t, "/no/socket", "", args...); got.code != kernelentrypoint.ExitUsage {
			t.Errorf("%v: %v", args, got)
		}
	}
}

func TestSocketThatIsNotOfTheUser(t *testing.T) {
	path := serve(t, newAppTest(t, "exit 1").apps)
	link := socketPath(t)
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := checkSocket(link); err == nil {
		t.Error("a link is taken")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, error = %v", info.Mode(), err)
	}
}

func TestListenSocketReplacesALink(t *testing.T) {
	path := socketPath(t)
	target := socketPath(t)
	writeFile(t, target, "kept", 0o644)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	ln, err := listenSocket(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	if data, err := os.ReadFile(target); err != nil || string(data) != "kept" || checkSocket(path) != nil {
		t.Errorf("target = %q, %v", data, err)
	}
}
