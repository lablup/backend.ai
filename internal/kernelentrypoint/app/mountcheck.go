package app

import (
	"fmt"
	"os"
	"syscall"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// The modes of the mounted directories, as the Storage Proxy makes them (BEP-1099).
const (
	vfolderMode       = os.ModeSetgid | 0o775
	userDirectoryMode = os.FileMode(0o700)
	modeBits          = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
)

// mountCheck checks the mounted directories of the kernel: kubelet makes a missing subPath as
// root.
type mountCheck struct {
	cfg kernelentrypoint.Config
	// message is the file of the termination message.
	message string
}

// run checks each mount. At the first one that is not as expected it writes the termination
// message and returns the error.
func (c mountCheck) run() error {
	for _, m := range c.cfg.Mounts {
		if why := c.refusal(m); why != "" {
			text := kernelentrypoint.MismatchMessage(m, why)
			if err := os.WriteFile(c.message, []byte(text), 0o644); err != nil {
				return fmt.Errorf("%s: write the termination message: %w", text, err)
			}
			return fmt.Errorf("%s", text)
		}
	}
	return nil
}

// refusal is why the directory of the mount is refused, empty when it is as expected. A link at
// the path is not followed. A vfolder of a kernel with no data gid is checked for its mode only.
func (c mountCheck) refusal(m kernelentrypoint.Mount) string {
	info, err := os.Lstat(m.Path)
	if err != nil {
		return err.Error()
	}
	if !info.IsDir() {
		return "it is not a directory"
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "its owner cannot be read"
	}
	want := vfolderMode
	switch m.Kind {
	case kernelentrypoint.MountUserDirectory:
		want = userDirectoryMode
		if st.Uid != c.cfg.UID {
			return fmt.Sprintf("it is owned by uid %d, not %d", st.Uid, c.cfg.UID)
		}
	case kernelentrypoint.MountVFolder:
		if c.cfg.DataGID != 0 && st.Gid != c.cfg.DataGID {
			return fmt.Sprintf("its group is %d, not %d", st.Gid, c.cfg.DataGID)
		}
	default:
		return "its kind is not known"
	}
	if got := info.Mode() & modeBits; got != want {
		return fmt.Sprintf("its mode is %v, not %v", got, want)
	}
	return ""
}
