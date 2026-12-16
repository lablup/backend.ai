package sessiontemplate

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// mountBase is the directory the agent bind-mounts the scratch directory at; a relative
// destination is resolved under it.
const mountBase = "/home/work"

// reservedNames are the names under mountBase the agent mounts its own files at.
func reservedNames() []string {
	return []string{".terminfo", ".jupyter", ".tmux.conf", ".ssh"}
}

// reservedDirs are the container directories a mount does not cover, lie under or above.
func reservedDirs() []string {
	return []string{
		mountBase, "/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc",
		"/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var", "/home",
	}
}

// shellFile reports whether name is a shell file of mountBase (.bashrc, .zsh_profile).
func shellFile(name string) bool {
	return regexp.MustCompile(`^\.[a-z0-9]+(rc|_profile)$`).MatchString(name)
}

// ReservedMountDestination reports whether a mount destination is a reserved path, under one,
// or above one: the rule of verify_mount_destination of the Python manager. A relative
// destination is resolved under /home/work and ".." is normalized first.
func ReservedMountDestination(destination string) bool {
	p := path.Join(mountBase, destination)
	if strings.HasPrefix(destination, "/") {
		p = path.Clean(destination)
	}
	if rest, ok := strings.CutPrefix(p, mountBase+"/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		return slices.Contains(reservedNames(), name) || shellFile(name)
	}
	for _, r := range reservedDirs() {
		if under(p, r) || under(r, p) {
			return true
		}
	}
	return false
}

// under reports whether p is dir or lies under it.
func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/") || dir == "/"
}
