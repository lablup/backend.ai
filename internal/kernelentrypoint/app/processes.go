package app

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// appProcesses are the processes of one app.
type appProcesses struct {
	name  string
	group int // the process group of the started process, 0 without one
}

// signal sends the signal to the group and to each process with the marker, also one that left
// the group, such as with setsid.
func (p appProcesses) signal(sig syscall.Signal) {
	// A group or a process that already ended is no error, and one of root takes no signal.
	if p.group != 0 {
		_ = syscall.Kill(-p.group, sig)
	}
	for _, pid := range p.marked() {
		_ = syscall.Kill(pid, sig)
	}
}

// left reports whether a process of the app is there.
func (p appProcesses) left() bool {
	return p.group != 0 && syscall.Kill(-p.group, 0) == nil || len(p.marked()) > 0
}

// marked returns the processes whose environment holds the marker of the app. The environment of
// a process of another user cannot be read.
func (p appProcesses) marked() []int {
	// The pattern is valid, so there is no error.
	files, _ := filepath.Glob("/proc/[0-9]*/environ")
	var pids []int
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil || !slices.Contains(strings.Split(string(data), "\x00"), appMarker+"="+p.name) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(file))); err == nil && pid != os.Getpid() {
			pids = append(pids, pid)
		}
	}
	return pids
}
