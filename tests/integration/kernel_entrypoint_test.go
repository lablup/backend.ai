//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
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
// of the script of the image.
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
	docker(t, append(append(run, args...), entrypointImage)...)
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
