//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// entrypointImage has a shell and neither Python nor useradd.
const entrypointImage = "busybox:stable"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", args[0], err, out)
	}
	return string(out)
}

// buildEntrypoint builds the static binary into a directory with the scripts of the test.
func buildEntrypoint(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(dir, "entrypoint"), "../../cmd/kernel-entrypoint")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// startKernel runs the entrypoint in a container and returns its name. image is the directory
// of the script of the image. args are options of docker run, then from "--" the command of the
// image.
func startKernel(t *testing.T, dir, image string, args ...string) string {
	t.Helper()
	name := "bai-entrypoint-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() { docker(t, "rm", "-f", name) })
	run := []string{"run", "-d", "--name", name,
		"-v", dir + "/entrypoint:/entrypoint:ro",
		"-v", dir + "/" + image + ":/opt/container:ro",
		"-v", dir + "/user:/etc/backend.ai/bootstrap:ro",
		"--entrypoint", "/entrypoint",
	}
	at := slices.Index(args, "--")
	if at < 0 {
		at = len(args)
	}
	docker(t, slices.Concat(run, args[:at], []string{entrypointImage}, args[at:])...)
	return name
}

// stopped stops the container and expects the entrypoint to end on the signal, before it is
// killed.
func stopped(t *testing.T, name string) {
	t.Helper()
	docker(t, "stop", "-t", "20", name)
	if code := strings.TrimSpace(docker(t, "inspect", "-f", "{{.State.ExitCode}}", name)); code != "143" {
		t.Errorf("exit code = %s: %s", code, docker(t, "logs", name))
	}
}

// waitLog waits until the container printed the text.
func waitLog(t *testing.T, name, text string) string {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if log := docker(t, "logs", name); strings.Contains(log, text) {
			return log
		}
	}
	t.Fatalf("no %q in the log: %s", text, docker(t, "logs", name))
	return ""
}

func TestKernelEntrypointInContainer(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not on the PATH")
	}
	dir := buildEntrypoint(t, map[string]string{
		"image/bootstrap.sh": "export FROM_IMAGE=$LOCAL_USER_ID:$LOCAL_GROUP_ID MINE=image\n",
		"user/bootstrap.sh": "echo \"env=$FROM_IMAGE mine=$MINE umask=$(umask)\"\n" +
			"(sleep 1 &)\n" +
			"trap 'echo got-term; exit 0' TERM\n" +
			"sleep 2; echo waiting; sleep 60 & wait\n",
		"custom/onlyinpath":   "#!/bin/sh\necho from-the-path\n",
		"path/bootstrap.sh":   "onlyinpath\n",
		"daemon/bootstrap.sh": "sleep 300 &\n",
		"deaf/bootstrap.sh":   "trap '' TERM\necho deaf\nsleep 300\n",
	})
	name := startKernel(t, dir, "image",
		"-e", "BACKENDAI_USER_ENVIRON_NAMES=MINE", "-e", "MINE=user",
		"-e", "BACKENDAI_UID=1234", "-e", "BACKENDAI_GID=2345",
		"-e", "BACKENDAI_DATA_GID=3456", "-e", "BACKENDAI_ADDITIONAL_GIDS=4567")
	log := waitLog(t, name, "waiting")
	if !strings.Contains(log, "env=1234:3456 mine=user umask=0002") {
		t.Errorf("log = %s", log)
	}
	status := docker(t, "exec", name, "cat", "/proc/1/status")
	for _, want := range []string{
		"Uid:\t1234\t1234\t1234\t1234", "Gid:\t3456\t3456\t3456\t3456",
		"Groups:\t2345 4567 \n", "CapEff:\t0000000000000000",
	} {
		if !strings.Contains(status, want) {
			t.Errorf("no %q in %s", want, status)
		}
	}
	if states := docker(t, "exec", name, "sh", "-c", "cat /proc/[0-9]*/status | grep ^State"); strings.Contains(states, "Z (") {
		t.Errorf("a zombie is left: %s", states)
	}
	docker(t, "stop", name)
	if log := docker(t, "logs", name); !strings.Contains(log, "got-term") {
		t.Errorf("the child got no SIGTERM: %s", log)
	}
	if code := strings.TrimSpace(docker(t, "inspect", "-f", "{{.State.ExitCode}}", name)); code != "143" {
		t.Errorf("exit code = %s", code)
	}

	// A command only the PATH of the image has, and the ids without variables.
	plain := startKernel(t, dir, "image", "-e", "BACKENDAI_USER_ENVIRON_NAMES=",
		"-v", dir+"/custom:/custom:ro", "-v", dir+"/path:/etc/custom:ro",
		"-e", "PATH=/custom:/usr/bin:/bin", "-e", "BACKENDAI_BOOTSTRAP_DIR=/etc/custom")
	waitLog(t, plain, "the kernel is ready")
	if log := docker(t, "logs", plain); !strings.Contains(log, "from-the-path") {
		t.Errorf("the command of PATH did not run: %s", log)
	}
	ids := docker(t, "exec", plain, "cat", "/proc/1/status")
	for _, want := range []string{"Uid:\t1000\t1000\t1000\t1000", "Gid:\t1000\t1000\t1000\t1000"} {
		if !strings.Contains(ids, want) {
			t.Errorf("no %q in %s", want, ids)
		}
	}

	// A daemon of the script of the image is one of root: the user cannot signal it.
	daemon := startKernel(t, dir, "daemon", "-e", "BACKENDAI_USER_ENVIRON_NAMES=",
		"-e", "BACKENDAI_BOOTSTRAP_DIR=/none")
	waitLog(t, daemon, "the kernel is ready")
	stopped(t, daemon)

	// A script of the image that ignores the signal.
	deaf := startKernel(t, dir, "deaf", "-e", "BACKENDAI_USER_ENVIRON_NAMES=",
		"-e", "BACKENDAI_STOP_TIMEOUT=1")
	waitLog(t, deaf, "deaf")
	stopped(t, deaf)

	// Without the right to set the uid it ends rather than going on as root.
	stuck := startKernel(t, dir, "image", "-e", "BACKENDAI_USER_ENVIRON_NAMES=", "--cap-drop", "SETUID")
	if code := strings.TrimSpace(docker(t, "wait", stuck)); code != "1" {
		t.Errorf("exit code without SETUID = %s", code)
	}
	if log := docker(t, "logs", stuck); strings.Contains(log, "env=") {
		t.Errorf("the script of the user ran: %s", log)
	}
}

// kernelCase is a kernel that runs a command to its end.
type kernelCase struct {
	sessionType string
	startup     string
	image       []string
	code        string
	log         []string
}

// commandKernel starts a kernel of the session type with a variable of the user.
func commandKernel(t *testing.T, dir string, tc kernelCase, options ...string) string {
	t.Helper()
	args := []string{
		"-e", "BACKENDAI_USER_ENVIRON_NAMES=SECRET", "-e", "SECRET=s3cret-value",
		"-e", "BACKENDAI_SESSION_TYPE=" + tc.sessionType, "-e", "BACKENDAI_STARTUP_COMMAND=" + tc.startup,
	}
	args = append(args, options...)
	if tc.image != nil {
		args = append(append(args, "--"), tc.image...)
	}
	return startKernel(t, dir, "image", args...)
}

func TestKernelEntrypointCommandInContainer(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not on the PATH")
	}
	dir := buildEntrypoint(t, map[string]string{"image/none": "", "user/none": ""})
	user := `id; grep -E "^Cap(Prm|Eff)" /proc/self/status; echo fds; ls /proc/$$/fd; echo fds-end`
	output := "echo to-stdout; echo to-stderr >&2; yes line | head -n 100000; echo the-end"
	for name, tc := range map[string]kernelCase{
		"exit 0":            {sessionType: "batch", startup: "true # hidden-command", code: "0"},
		"exit 3":            {sessionType: "batch", startup: "exit 3", code: "3"},
		"SIGKILL":           {sessionType: "batch", startup: "kill -KILL $$", code: "137"},
		"replica":           {sessionType: "inference", image: []string{"sh", "-c", "exit 5"}, code: "5"},
		"replica without":   {sessionType: "inference", code: "1", log: []string{"no command to run"}},
		"not found":         {sessionType: "batch", image: []string{"hidden-command"}, code: "127"},
		"not executable":    {sessionType: "batch", image: []string{"/etc/passwd"}, code: "126"},
		"startup not found": {sessionType: "batch", startup: "no-such-command", code: "127"},
		"the user": {sessionType: "batch", image: []string{"sh", "-c", user}, code: "0", log: []string{
			"uid=1000(work) gid=1000(work)", "CapPrm:\t0000000000000000", "CapEff:\t0000000000000000", "fds\n0\n1\n2\nfds-end",
		}},
		"output": {sessionType: "batch", startup: output, code: "0", log: []string{"to-stdout", "to-stderr", "the-end"}},
	} {
		t.Run(name, func(t *testing.T) {
			kernel := commandKernel(t, dir, tc)
			code := strings.TrimSpace(docker(t, "wait", kernel))
			log := docker(t, "logs", kernel)
			if code != tc.code {
				t.Errorf("exit code = %s, want %s: %s", code, tc.code, log)
			}
			for _, want := range tc.log {
				if !strings.Contains(log, want) {
					t.Errorf("no %q in the log: %s", want, log)
				}
			}
			if lines := strings.Count(log, "line\n"); name == "output" && lines != 100000 {
				t.Errorf("%d lines of output", lines)
			}
			if strings.Contains(log, "s3cret-value") || strings.Contains(log, "hidden-command") {
				t.Errorf("a value or a command is in the log: %s", log)
			}
		})
	}

	// An interactive kernel outlives its command and reaps what the command left.
	interactive := commandKernel(t, dir, kernelCase{sessionType: "interactive", startup: "(sleep 1 &); exit 3"})
	waitLog(t, interactive, "the command ended")
	docker(t, "exec", interactive, "sleep", "2")
	if states := docker(t, "exec", interactive, "sh", "-c", "cat /proc/[0-9]*/status | grep ^State"); strings.Contains(states, "Z (") {
		t.Errorf("a zombie is left: %s", states)
	}
	stopped(t, interactive)

	// The end signal reaches the command and its children.
	trapped := commandKernel(t, dir, kernelCase{sessionType: "batch", startup: "(trap 'echo child-term; exit' TERM; echo child-up; sleep 60 & wait) & " +
		"trap 'echo command-term; exit 0' TERM; wait"})
	waitLog(t, trapped, "child-up")
	stopped(t, trapped)
	for _, want := range []string{"command-term", "child-term"} {
		if log := docker(t, "logs", trapped); !strings.Contains(log, want) {
			t.Errorf("no %q in the log: %s", want, log)
		}
	}

	// A command that ignores the signal ends at the timeout.
	deaf := commandKernel(t, dir, kernelCase{sessionType: "batch", startup: "trap '' TERM; echo deaf; sleep 300"},
		"-e", "BACKENDAI_STOP_TIMEOUT=1")
	waitLog(t, deaf, "deaf\n")
	stopped(t, deaf)
}

// The mounted directories are checked before a script runs.
func TestKernelEntrypointChecksMountsInContainer(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not on the PATH")
	}
	dir := buildEntrypoint(t, map[string]string{"image/bootstrap.sh": "echo script-of-the-image\n", "user/none": ""})
	mounts := []string{
		"-e", "BACKENDAI_USER_ENVIRON_NAMES=", "-e", "BACKENDAI_UID=1234", "-e", "BACKENDAI_DATA_GID=3456",
		"-e", `BACKENDAI_MOUNTS=[{"path":"/mnt/shared","kind":"vfolder"},{"path":"/mnt/own","kind":"user-directory"}]`,
		"--tmpfs", "/mnt/shared:uid=0,gid=3456,mode=2775",
	}
	good := startKernel(t, dir, "image", slices.Concat(mounts, []string{"--tmpfs", "/mnt/own:uid=1234,gid=3456,mode=0700"})...)
	waitLog(t, good, "the kernel is ready")

	// kubelet mounts the file of the termination message.
	message := filepath.Join(dir, "termination-log")
	if err := os.WriteFile(message, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	rooted := startKernel(t, dir, "image", slices.Concat(mounts, []string{
		"--tmpfs", "/mnt/own:uid=0,gid=0,mode=0755", "-v", message + ":/dev/termination-log",
	})...)
	if code := strings.TrimSpace(docker(t, "wait", rooted)); code != "1" {
		t.Errorf("exit code = %s", code)
	}
	if log := docker(t, "logs", rooted); strings.Contains(log, "script-of-the-image") {
		t.Errorf("a script ran: %s", log)
	}
	text, err := os.ReadFile(message)
	if err != nil {
		t.Fatal(err)
	}
	if want := "mount-mismatch user-directory /mnt/own: "; !strings.HasPrefix(string(text), want) {
		t.Errorf("termination message = %q, want it to begin with %q", text, want)
	}
}
