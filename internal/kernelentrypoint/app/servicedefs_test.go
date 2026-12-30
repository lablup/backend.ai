package app

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/servicedef"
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
