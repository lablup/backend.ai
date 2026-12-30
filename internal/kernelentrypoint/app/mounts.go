package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// refuseMountedSocketDir fails when a folder of the contract is mounted at the socket directory
// or above it: the root stage changes the owner and the mode of the directory, which other
// kernels may share. The folders are the ones the user mounted. The path of each is followed
// through the links of the image, as the runtime followed it when it mounted the folder.
//
// Another mount there is one of the image or of the runtime, such as a VOLUME /run, and is kept.
func refuseMountedSocketDir(root string, folders []kernelentrypoint.Mount) error {
	top, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("find %s: %w", root, err)
	}
	for _, folder := range folders {
		path, err := filepath.EvalSymlinks(filepath.Join(top, folder.Path))
		// What is not there holds no mount.
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("find the mounted folder %s: %w", folder.Path, err)
		}
		point, err := filepath.Rel(top, path)
		if err != nil {
			return fmt.Errorf("find the mounted folder %s: %w", folder.Path, err)
		}
		if point = filepath.Join("/", point); holds(point, kernelentrypoint.SocketDir) {
			return fmt.Errorf("a folder is mounted at %s, where the entrypoint keeps its app socket: mount it elsewhere", folder.Path)
		}
	}
	return nil
}

// holds reports whether below is dir or under it.
func holds(dir, below string) bool {
	return below == dir || strings.HasPrefix(below, strings.TrimSuffix(dir, "/")+"/")
}
