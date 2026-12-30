package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// refuseMountedSocketDir fails when the socket directory, or a directory above it, is a mounted
// folder: the root stage changes the owner and the mode of the directory, which other kernels
// may share. A tmpfs that is no folder of the contract is one of the runtime, and a mount below
// those directories changes nothing of them.
//
// The answer holds until the change: the runtime mounts before the container starts, the
// container cannot mount, and no script of the image has run yet.
func refuseMountedSocketDir(root string, folders []kernelentrypoint.Mount) error {
	// The paths of mountinfo are absolute and have no link in them.
	data, err := os.ReadFile(filepath.Join(root, "proc/self/mountinfo"))
	if err != nil {
		return fmt.Errorf("read the mounts: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		before, after, ok := strings.Cut(line, " - ")
		fields := strings.Fields(before)
		if !ok || len(fields) < 5 {
			continue
		}
		point := fields[4]
		if point == "/" || !holds(point, kernelentrypoint.SocketDir) {
			continue
		}
		folder := slices.ContainsFunc(folders, func(m kernelentrypoint.Mount) bool { return path.Clean(m.Path) == point })
		if fstype, _, _ := strings.Cut(after, " "); folder || fstype != "tmpfs" {
			return fmt.Errorf("a folder is mounted at %s, where the entrypoint keeps its app socket: mount it elsewhere", point)
		}
	}
	return nil
}

// holds reports whether below is dir or under it.
func holds(dir, below string) bool {
	return below == dir || strings.HasPrefix(below, dir+"/")
}
