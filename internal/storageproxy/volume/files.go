package volume

import (
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// The names of the management directory of a volume and of what it holds.
const (
	ManagementDir = ".bai"
	RequestsDir   = "requests"
	StateDir      = "state"
	UsageDir      = "usage"
	HeartbeatFile = "heartbeat"
	// LockFile is the file of `.bai` the worker of the volume holds a lock on.
	LockFile = "worker.lock"
	// TempPrefix starts the name of a file that is being written. It is not a request or a state file.
	TempPrefix = ".tmp-"
)

const (
	managementMode = os.FileMode(0o755)
	requestsMode   = os.ModeSticky | 0o770
	publishedMode  = os.FileMode(0o644)
)

// Location is a volume the Storage Proxy serves: its name and the path of its root.
type Location struct {
	Name string
	Root string
}

// OpenDir opens the directory dir of the management directory of the volume at root, for
// example RequestsDir. Close the result.
func OpenDir(root, dir string) (*os.Root, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return r.OpenRoot(ManagementDir + "/" + dir)
}

// OpenManagement opens the management directory `.bai` of the volume at root. Close the result.
func OpenManagement(root string) (*os.Root, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return r.OpenRoot(ManagementDir)
}

// InitManagement creates the management directory of the volume at root with the owner the
// Storage Proxy worker has: `.bai`, `state` and `usage` are 0755, and `requests` is 1770 with the
// group apiGID, so the Storage Proxy api creates a request file and the worker deletes it. A
// negative apiGID leaves the group as it is. It does nothing for what exists, except that it
// sets the mode again.
func InitManagement(root string, apiGID int) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	if err := ensureDir(r, ManagementDir, managementMode, -1); err != nil {
		return err
	}
	if err := ensureDir(r, ManagementDir+"/"+RequestsDir, requestsMode, apiGID); err != nil {
		return err
	}
	for _, d := range []string{StateDir, UsageDir} {
		if err := ensureDir(r, ManagementDir+"/"+d, managementMode, -1); err != nil {
			return err
		}
	}
	return nil
}

// LockWorker takes the exclusive lock of the volume at root, which makes the worker the only one
// that runs its operations. It fails when another process holds the lock. The lock is held until
// the returned file is closed or the process ends.
func LockWorker(root string) (*os.File, error) {
	m, err := OpenManagement(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = m.Close() }()
	f, err := m.OpenFile(LockFile, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	locked := false
	defer func() {
		if !locked {
			_ = f.Close()
		}
	}()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if isWouldBlock(err) {
			return nil, fmt.Errorf("another worker holds the lock of the volume at %s", root)
		}
		return nil, err
	}
	locked = true
	return f, nil
}

// ensureDir creates the directory name if it is missing, then sets the group (when gid is not
// negative) and the mode, which the umask does not change.
func ensureDir(r *os.Root, name string, mode os.FileMode, gid int) error {
	if err := r.Mkdir(name, 0o700); err != nil && !isExist(err) {
		return fmt.Errorf("make %s: %w", name, err)
	}
	info, err := r.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", name)
	}
	if gid >= 0 {
		if err := r.Chown(name, -1, gid); err != nil {
			return fmt.Errorf("set the group of %s: %w", name, err)
		}
	}
	if err := r.Chmod(name, mode); err != nil {
		return fmt.Errorf("set the mode of %s: %w", name, err)
	}
	return nil
}

// stage writes data to a temporary file of dir and returns its name.
func stage(dir *os.Root, data []byte) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	tmp := TempPrefix + id.String()
	if err := dir.WriteFile(tmp, data, publishedMode); err != nil {
		return "", err
	}
	if err := dir.Chmod(tmp, publishedMode); err != nil {
		_ = dir.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// PublishExclusive makes the file name of dir with the content data, and only if the file does
// not exist: it reports false for a file that exists, and the file is never seen with a part of
// its content.
func PublishExclusive(dir *os.Root, name string, data []byte) (bool, error) {
	tmp, err := stage(dir, data)
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Remove(tmp) }()
	if err := dir.Link(tmp, name); err != nil {
		if isExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Replace makes the file name of dir with the content data, replacing the file that exists, and
// the file is never seen with a part of its content.
func Replace(dir *os.Root, name string, data []byte) error {
	tmp, err := stage(dir, data)
	if err != nil {
		return err
	}
	if err := dir.Rename(tmp, name); err != nil {
		_ = dir.Remove(tmp)
		return err
	}
	return nil
}

// File is what ReadFile reads: the bytes, the owner and the modification time.
type File struct {
	Data    []byte
	UID     uint32
	ModTime time.Time
}

// ReadFile reads the regular file name of dir, at most limit+1 bytes: a longer file is cut, so
// the caller sees a size over limit without reading the whole file. It rejects a link, and a
// file that is not a regular file.
func ReadFile(dir *os.Root, name string, limit int) (File, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := dir.Open(name)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return File{}, err
	}
	if !os.SameFile(info, opened) {
		return File{}, fmt.Errorf("%s changed while it was opened", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return File{}, err
	}
	uid, _ := Owner(opened)
	return File{Data: data, UID: uid, ModTime: opened.ModTime()}, nil
}

// Owner returns the uid and the gid of a file.
func Owner(info os.FileInfo) (uid, gid uint32) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0
	}
	return st.Uid, st.Gid
}
