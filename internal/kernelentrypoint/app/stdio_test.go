package app

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

func ownerOf(t *testing.T, file *os.File) int {
	t.Helper()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("no owner")
	}
	return int(stat.Uid)
}

func stdioPipe(t *testing.T) (read, write *os.File) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = read.Close()
		_ = write.Close()
	})
	return read, write
}

func openNull(t *testing.T) *os.File {
	t.Helper()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = null.Close() })
	return null
}

// A user that is not root may not give a file away; the refusal leaves the file.
func TestOwnStdioLeavesWhatItCannotChange(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root changes the owner")
	}
	_, write := stdioPipe(t)
	null := openNull(t)
	if err := ownStdio(os.Getuid()+1, null, write); err != nil {
		t.Fatalf("ownStdio = %v", err)
	}
	if got := ownerOf(t, write); got != os.Getuid() {
		t.Errorf("the owner of the pipe is %d, want %d", got, os.Getuid())
	}
}

func TestOwnStdioLetsTheUserOpenTheStream(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	const uid = 1234
	read, write := stdioPipe(t)
	null := openNull(t)
	nullOwner := ownerOf(t, null)
	reopen := func() error {
		cmd := exec.Command("/bin/sh", "-c", "echo x > /dev/stderr")
		cmd.Stderr = write
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}}
		return cmd.Run()
	}
	if err := reopen(); err == nil {
		t.Fatal("the user opens a pipe of root")
	}
	if err := ownStdio(uid, null, write); err != nil {
		t.Fatalf("ownStdio = %v", err)
	}
	if got := ownerOf(t, write); got != uid {
		t.Errorf("the owner of the pipe is %d, want %d", got, uid)
	}
	if got := ownerOf(t, null); got != nullOwner {
		t.Errorf("the owner of %s is %d, want %d", os.DevNull, got, nullOwner)
	}
	if err := reopen(); err != nil {
		t.Fatalf("open /dev/stderr as the user: %v", err)
	}
	// The pipe holds the message of the refused open before the x.
	out := make([]byte, 4096)
	n, err := read.Read(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out[:n]); !strings.HasSuffix(got, "x\n") {
		t.Errorf("the pipe holds %q", got)
	}
}
