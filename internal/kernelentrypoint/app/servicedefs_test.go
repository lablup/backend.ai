package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
	"github.com/lablup/backend.ai/internal/routine"
)

// imageAppTest is the app `web` of a test, started by a definition of the image.
type imageAppTest struct {
	appTest
	dir string // the home and the directory of the definition
}

// newImageAppTest reads @DIR@ of the definition as the directory of the test.
func newImageAppTest(t *testing.T, definition string) imageAppTest {
	t.Helper()
	a := newAppTest(t, "")
	dir := t.TempDir()
	writeFile(t, dir+"/web.json", strings.ReplaceAll(definition, "@DIR@", dir), 0o644)
	a.apps.commands = imageApps{builtin: builtinApps{home: dir}, dir: dir}
	a.home = dir
	g, _ := routine.NewGroup(context.Background())
	g.Go(a.outputs)
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	})
	return imageAppTest{appTest: a, dir: dir}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// written blocks until the file holds a line, and returns it.
func written(t *testing.T, path string) string {
	t.Helper()
	for {
		if data, err := os.ReadFile(path); err == nil && strings.HasSuffix(string(data), "\n") {
			return strings.TrimSpace(string(data))
		}
		runtime.Gosched()
	}
}

// ended blocks until the process is gone.
func ended(t *testing.T, pid string) {
	t.Helper()
	n, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatal(err)
	}
	for syscall.Kill(n, 0) == nil {
		runtime.Gosched()
	}
}

func TestStartAnAppOfTheImage(t *testing.T) {
	t.Setenv("LD_LIBRARY_PATH", "/opt/backend.ai/lib:/usr/lib")
	a := newImageAppTest(t, `{
		"prestart": [
			{"action": "mkdir", "args": {"path": "made"}},
			{"action": "write_file", "args": {"filename": "made/conf", "body": ["port {ports[0]}"], "mode": "600"}},
			{"action": "write_tempfile", "args": {"body": ["from tempfile"]}, "ref": "temp"},
			{"action": "run_command", "args": {"command": ["sh", "-c", "printf printed; exit 3"]}, "ref": "ran"},
			{"action": "log", "args": {"message": "prepared"}}
		],
		"command": "cat {temp} > temp; echo \"$0 $1 $GIVEN $FIXED $LD_LIBRARY_PATH\" > run; exec sleep 100",
		"env": {"FIXED": "{ran[out]}"},
		"allowed_envs": ["GIVEN"],
		"allowed_arguments": ["--flag"]
	}`)
	a.open(t)
	req := kernelentrypoint.StartAppRequest{
		Arguments: []kernelentrypoint.AppArgument{{Name: "--flag", Values: []string{"{ports}"}}},
		Environ:   map[string]string{"GIVEN": "given"},
	}
	if err := a.start("web", req); err != nil {
		t.Fatal(err)
	}
	if got := written(t, a.dir+"/run"); got != "--flag {ports} given printed /usr/lib" {
		t.Errorf("run = %q", got)
	}
	if got := readText(t, a.dir+"/temp"); got != "from tempfile" {
		t.Errorf("temp = %q", got)
	}
	info, err := os.Stat(a.dir + "/made/conf")
	if err != nil || info.Mode().Perm() != 0o600 || readText(t, a.dir+"/made/conf") != "port "+strconv.Itoa(a.port)+"\n" {
		t.Errorf("conf: %v, %v", info, err)
	}
}

func TestAnAppWhosePrepareFails(t *testing.T) {
	for name, action := range map[string]string{
		"a command that is not there": `{"action": "run_command", "args": {"command": ["no-such-command-3453"]}}`,
		"a directory under a file":    `{"action": "mkdir", "args": {"path": "web.json/made"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			a := newImageAppTest(t, `{"prestart": [`+action+`], "command": "echo > @DIR@/run"}`)
			a.open(t)
			err := a.start("web", kernelentrypoint.StartAppRequest{})
			if err == nil || strings.Contains(err.Error(), a.dir) || len(a.byName) != 0 {
				t.Errorf("start = %v, apps = %d", err, len(a.byName))
			}
			if _, err := os.Stat(a.dir + "/run"); !os.IsNotExist(err) {
				t.Errorf("the app ran: %v", err)
			}
		})
	}
}

const hangingPrepare = `{"prestart": [{"action": "run_command",
	"args": {"command": ["sh", "-c", "echo $$ > @DIR@/pid; exec sleep 100"]}}], "command": "true"}`

func TestAPrepareThatDoesNotEnd(t *testing.T) {
	for name, want := range map[string]error{"the wait passes": ErrAppTimeout, "the app is stopped": ErrAppStopped} {
		t.Run(name, func(t *testing.T) {
			a := newImageAppTest(t, hangingPrepare)
			deadline := make(chan time.Time)
			a.waits.launch = func() <-chan time.Time { return deadline }
			result := a.startLater()
			pid := written(t, a.dir+"/pid")
			if want == ErrAppTimeout {
				close(deadline)
			} else if err := a.stop("web"); err != nil {
				t.Fatal(err)
			}
			if err := <-result; err != want {
				t.Errorf("start = %v", err)
			}
			ended(t, pid)
		})
	}
}

func TestARefusedStartOfAnAppOfTheImage(t *testing.T) {
	a := newImageAppTest(t, `{"command": "true"}`)
	err := a.start("web", kernelentrypoint.StartAppRequest{Environ: map[string]string{"TOKEN": "s3cr3t"}})
	if !errors.Is(err, servicedef.ErrEnvNotAllowed) || strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("start = %v", err)
	}
}

func TestWhichAppsTheImageStarts(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/ttyd.json", `{"command": ["own-ttyd"]}`, 0o644)
	writeFile(t, dir+"/idle.json", `{"command": "true", "noop": true}`, 0o644)
	apps := imageApps{builtin: builtinApps{dir: "/entrypoint", home: dir}, dir: dir}
	c, err := apps.command(appSpec{name: ttydName, ports: []int{ttydPort}}, nil)
	if err != nil || !slices.Contains(c.argv, "/entrypoint/ttyd") {
		t.Errorf("ttyd = %v, %v", c.argv, err)
	}
	for _, name := range []string{"idle", "jupyter"} {
		if _, err := apps.command(appSpec{name: name, ports: []int{8080}}, nil); err != ErrUnsupported {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAppFoundInItsOwnPath(t *testing.T) {
	a := newImageAppTest(t, `{
		"prestart": [],
		"command": ["tool-3453"],
		"env": {"PATH": "bin:/usr/bin:/bin"}
	}`)
	if err := os.Mkdir(a.dir+"/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.dir+"/bin/tool-3453", "#!/bin/sh\necho found > run\nexec sleep 100\n", 0o755)
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := written(t, a.dir+"/run"); got != "found" {
		t.Errorf("run = %q", got)
	}
}

func TestWriteFileTargets(t *testing.T) {
	a := newImageAppTest(t, `{"prestart": [{"action": "write_file", "args": {"filename": "target", "body": ["new"]}}],
		"command": "exec sleep 100"}`)
	a.open(t)
	if err := syscall.Mkfifo(a.dir+"/target", 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err == nil {
		t.Error("a FIFO is written")
	}
	if err := os.Remove(a.dir + "/target"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.dir+"/linked", "old content", 0o644)
	if err := os.Symlink("linked", a.dir+"/target"); err != nil {
		t.Fatal(err)
	}
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, a.dir+"/linked"); got != "new\n" {
		t.Errorf("linked = %q", got)
	}
}

func TestTheOutputOfACommandIsLimited(t *testing.T) {
	a := newImageAppTest(t, `{"prestart": [
		{"action": "run_command", "args": {"command": ["sh", "-c", "head -c 3000000 /dev/zero | tr '\\0' a"]}, "ref": "ran"},
		{"action": "write_file", "args": {"filename": "kept", "body": ["{ran[out]}"]}}
	], "command": "exec sleep 100"}`)
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, a.dir+"/kept"); got != strings.Repeat("a", maxActionOutput)+"\n" {
		t.Errorf("kept %d bytes", len(got))
	}
}

// The process left behind writes after the start returned: it is neither blocked nor killed.
func TestAProcessACommandLeavesKeepsItsOutput(t *testing.T) {
	a := newImageAppTest(t, `{"prestart": [{"action": "run_command", "args": {"command": ["sh", "-c",
		"(while [ ! -e @DIR@/go ]; do sleep 0.01; done; head -c 3000000 /dev/zero; echo $? > @DIR@/after) & printf done"]}, "ref": "ran"},
		{"action": "write_file", "args": {"filename": "kept", "body": ["{ran[out]}"]}}
	], "command": "exec sleep 100"}`)
	t.Cleanup(func() { writeFile(t, a.dir+"/go", "", 0o644) })
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, a.dir+"/kept"); got != "done\n" {
		t.Errorf("kept = %q", got)
	}
	writeFile(t, a.dir+"/go", "", 0o644)
	if got := written(t, a.dir+"/after"); got != "0" {
		t.Errorf("the writer ended with %s", got)
	}
}

func TestLoadDefinitionsStaysInTheDirectory(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.json")
	writeFile(t, outside, `{"command": "a"}`, 0o600)
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "app.json")); err != nil {
		t.Fatal(err)
	}
	if definitions, err := loadDefinitions(dir); err == nil {
		t.Errorf("read through a link: %v", definitions)
	}
	missing, err := loadDefinitions(filepath.Join(dir, "none"))
	if err != nil || len(missing) != 0 {
		t.Errorf("a missing directory: %v, %v", missing, err)
	}
}

func TestSessionID(t *testing.T) {
	for text, want := range map[string]string{
		"01890000-0000-7000-8000-00000000000A": "01890000-0000-7000-8000-00000000000a",
		"":                                     noSessionID,
		"x --flag":                             noSessionID,
	} {
		if got := sessionID(text); got != want {
			t.Errorf("sessionID(%q) = %q", text, got)
		}
	}
}

func TestLookPathSkipsWhatTheUserCannotExecute(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root executes a file with any execute bit")
	}
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"others": 0o001, "mine": 0o700} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, name, "tool"), "", mode)
	}
	got, err := lookPath("tool", []string{"PATH=others:mine"}, dir)
	if err != nil || got != filepath.Join(dir, "mine", "tool") {
		t.Errorf("lookPath = %q, %v", got, err)
	}
}

// The process left behind keeps the output open: what the command wrote before is all taken.
func TestAllTheCommandWroteIsKept(t *testing.T) {
	a := newImageAppTest(t, `{"prestart": [
		{"action": "run_command", "args": {"command": ["sh", "-c", "head -c 900000 /dev/zero | tr '\\0' a; sleep 2 &"]}, "ref": "ran"},
		{"action": "write_file", "args": {"filename": "kept", "body": ["{ran[out]}"]}}
	], "command": "exec sleep 100"}`)
	a.open(t)
	if err := a.start("web", kernelentrypoint.StartAppRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, a.dir+"/kept"); got != strings.Repeat("a", 900000)+"\n" {
		t.Errorf("kept %d bytes", len(got))
	}
}
