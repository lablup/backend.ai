package volume

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

const (
	scopeDirMode  = os.FileMode(0o755)
	folderMode    = os.ModeSetgid | 0o775
	userDirMode   = os.FileMode(0o700)
	groupRW       = os.FileMode(0o060)
	groupRWX      = os.FileMode(0o070)
	usersSuffix   = ".users"
	partialSuffix = ".partial"
	usageFile     = "usage.json"
	pathParts     = 3
)

// VFSOptions are the settings of a vfs volume.
type VFSOptions struct {
	// Name is the name of the volume.
	Name string
	// Root is the path of the volume root.
	Root string
	// DataGID is the group of every vfolder directory. A negative value leaves the group the
	// process creates the directory with.
	DataGID int
	// Now is the clock of the usage file. Nil means time.Now.
	Now func() time.Time
}

// VFS is the Backend of a plain directory tree, with no quota. A vfolder is the directory
// `<kind>/<scope id>/<vfolder id>`: the owner is the process, the group is the data gid, and the
// mode is 2775. The parent of a vfolder is 0755, and the directory of a user is
// `<vfolder path>.users/<user id>`, owned by the user, 0700.
type VFS struct {
	name string
	root *os.Root
	gid  int
	now  func() time.Time
}

// NewVFS opens the volume root.
func NewVFS(o VFSOptions) (*VFS, error) {
	if o.Name == "" {
		return nil, fmt.Errorf("vfs volume has no name")
	}
	r, err := os.OpenRoot(o.Root)
	if err != nil {
		return nil, fmt.Errorf("open the root of volume %q: %w", o.Name, err)
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &VFS{name: o.Name, root: r, gid: o.DataGID, now: now}, nil
}

// Close releases the volume root.
func (v *VFS) Close() error { return v.root.Close() }

func folderPath(scope storageproxy.QuotaScope, vf fmt.Stringer) string {
	return scope.Kind + "/" + scope.ID.String() + "/" + vf.String()
}

// checkFolderPath checks that p is the path of the vfolder: `<kind>/<scope id>/<vfolder id>`.
func checkFolderPath(p string, vf fmt.Stringer) error {
	parts := strings.Split(p, "/")
	if len(parts) != pathParts || parts[2] != vf.String() {
		return Fail(CodeInvalidPath, fmt.Sprintf("path %q is not <kind>/<scope id>/%s", p, vf), nil)
	}
	if _, err := storageproxy.ParseQuotaScopeID(parts[0] + ":" + parts[1]); err != nil {
		return Fail(CodeInvalidPath, fmt.Sprintf("path %q has no quota scope", p), err)
	}
	return nil
}

func internalFailure(op string, err error) error {
	if os.IsPermission(err) {
		return Fail(CodePermissionDenied, op, err)
	}
	return Fail(CodeInternal, op, err)
}

// ensureScope makes the parents of the vfolder path, 0755.
func (v *VFS) ensureScope(folder string) error {
	kind, rest, _ := strings.Cut(folder, "/")
	scope := kind + "/" + strings.SplitN(rest, "/", 2)[0]
	for _, dir := range []string{kind, scope} {
		err := v.root.Mkdir(dir, 0o700)
		if err == nil {
			if err := v.root.Chmod(dir, scopeDirMode); err != nil {
				return internalFailure("set the mode of "+dir, err)
			}
			continue
		}
		if !os.IsExist(err) {
			return internalFailure("make "+dir, err)
		}
		info, err := v.root.Lstat(dir)
		if err != nil {
			return internalFailure("read "+dir, err)
		}
		if !info.IsDir() {
			return Fail(CodePathConflict, dir+" is not a directory", nil)
		}
	}
	return nil
}

// setFolder sets the group and the mode of the directory name.
func (v *VFS) setFolder(name string, mode os.FileMode) error {
	if v.gid >= 0 {
		if err := v.root.Lchown(name, -1, v.gid); err != nil {
			return internalFailure("set the group of "+name, err)
		}
	}
	if err := v.root.Chmod(name, mode); err != nil {
		return internalFailure("set the mode of "+name, err)
	}
	return nil
}

// makeFolder makes the directory name, or checks the one that exists, and sets its group and mode.
func (v *VFS) makeFolder(name string) error {
	if err := v.root.Mkdir(name, 0o700); err != nil {
		if !os.IsExist(err) {
			return internalFailure("make "+name, err)
		}
		info, err := v.root.Lstat(name)
		if err != nil {
			return internalFailure("read "+name, err)
		}
		if !info.IsDir() {
			return Fail(CodePathConflict, name+" is not a directory", nil)
		}
	}
	return v.setFolder(name, folderMode)
}

// CreateFolder makes `<kind>/<scope id>/<vfolder id>`. A directory that exists is kept and its
// group and mode are set again.
func (v *VFS) CreateFolder(ctx context.Context, in Folder) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	folder := folderPath(in.Scope, in.VFolder)
	if err := v.ensureScope(folder); err != nil {
		return "", err
	}
	if err := v.makeFolder(folder); err != nil {
		return "", err
	}
	return folder, nil
}

// CloneFolder copies the source vfolder to a temporary directory next to the new vfolder and
// renames it, so the new vfolder is either complete or absent. A new vfolder that exists is the
// result of an earlier attempt.
func (v *VFS) CloneFolder(ctx context.Context, in Clone) (string, error) {
	folder := folderPath(in.Scope, in.VFolder)
	if _, err := v.root.Lstat(folder); err == nil {
		return folder, nil
	}
	src, err := v.root.Lstat(in.Source)
	if err != nil {
		if os.IsNotExist(err) {
			return "", Fail(CodeSourceNotFound, "the source "+in.Source+" does not exist", err)
		}
		return "", internalFailure("read the source", err)
	}
	if !src.IsDir() {
		return "", Fail(CodeSourceNotFound, "the source "+in.Source+" is not a directory", nil)
	}
	if err := v.ensureScope(folder); err != nil {
		return "", err
	}
	tmp := folder + partialSuffix
	if err := v.root.RemoveAll(tmp); err != nil {
		return "", internalFailure("remove "+tmp, err)
	}
	if err := v.copyDir(ctx, in.Source, tmp, src); err != nil {
		_ = v.root.RemoveAll(tmp)
		return "", err
	}
	if err := v.setFolder(tmp, folderMode); err != nil {
		return "", err
	}
	if err := v.root.Rename(tmp, folder); err != nil {
		return "", internalFailure("rename "+tmp, err)
	}
	return folder, nil
}

func (v *VFS) copyDir(ctx context.Context, src, dst string, info fs.FileInfo) error {
	if err := v.root.Mkdir(dst, 0o700); err != nil {
		return internalFailure("make "+dst, err)
	}
	entries, err := v.readDir(src)
	if err != nil {
		return internalFailure("read "+src, err)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.copyEntry(ctx, path.Join(src, e.Name()), path.Join(dst, e.Name()), e); err != nil {
			return err
		}
	}
	return v.setFolder(dst, os.ModeSetgid|info.Mode().Perm()|groupRWX)
}

func (v *VFS) readDir(name string) ([]fs.DirEntry, error) {
	d, err := v.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	return d.ReadDir(-1)
}

func (v *VFS) copyEntry(ctx context.Context, src, dst string, e fs.DirEntry) error {
	info, err := e.Info()
	if err != nil {
		return internalFailure("read "+src, err)
	}
	switch {
	case info.IsDir():
		return v.copyDir(ctx, src, dst, info)
	case info.Mode().IsRegular():
		return v.copyFile(src, dst, info)
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := v.root.Readlink(src)
		if err != nil {
			return internalFailure("read the link "+src, err)
		}
		if err := v.root.Symlink(target, dst); err != nil {
			return internalFailure("make the link "+dst, err)
		}
		return nil
	default:
		return Fail(CodeUnsupportedFile, src+" is not a file, a directory or a link", nil)
	}
}

func (v *VFS) copyFile(src, dst string, info fs.FileInfo) error {
	in, err := v.root.Open(src)
	if err != nil {
		return internalFailure("open "+src, err)
	}
	defer func() { _ = in.Close() }()
	out, err := v.root.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return internalFailure("make "+dst, err)
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		return internalFailure("copy "+src, err)
	}
	if v.gid >= 0 {
		if err := out.Chown(-1, v.gid); err != nil {
			return internalFailure("set the group of "+dst, err)
		}
	}
	if err := out.Chmod(info.Mode().Perm() | groupRW); err != nil {
		return internalFailure("set the mode of "+dst, err)
	}
	return nil
}

// PurgeFolder removes the vfolder, its user directories and what is left of a copy. A vfolder
// that is gone is not an error. A path that is not `<kind>/<scope id>/<vfolder id>` is refused,
// so no other directory of the volume is deleted.
func (v *VFS) PurgeFolder(ctx context.Context, in Purge) error {
	if err := checkFolderPath(in.Path, in.VFolder); err != nil {
		return err
	}
	for _, p := range []string{in.Path, in.Path + usersSuffix, in.Path + partialSuffix} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.root.RemoveAll(p); err != nil {
			return internalFailure("remove "+p, err)
		}
	}
	return nil
}

// CreateUserDirectory makes `<vfolder path>.users` (owned by the process, 0755) and the user
// directory in it, owned by the user, 0700. A user directory that exists with the user as owner
// is kept and its mode is set again; one with another owner is a failure.
func (v *VFS) CreateUserDirectory(ctx context.Context, in UserDirectory) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := path.Dir(in.Path)
	folder, ok := strings.CutSuffix(parent, usersSuffix)
	if !ok {
		return Fail(CodeInvalidPath, fmt.Sprintf("path %q is not <vfolder path>%s/<user id>", in.Path, usersSuffix), nil)
	}
	if err := checkFolderPath(folder, in.VFolder); err != nil {
		return err
	}
	info, err := v.root.Lstat(folder)
	if err != nil || !info.IsDir() {
		return Fail(CodeVFolderNotFound, "the vfolder "+folder+" does not exist", err)
	}
	if err := v.makeParent(parent); err != nil {
		return err
	}
	return v.makeUserDirectory(in)
}

func (v *VFS) makeParent(name string) error {
	err := v.root.Mkdir(name, 0o700)
	if err != nil && !os.IsExist(err) {
		return internalFailure("make "+name, err)
	}
	if err := v.root.Chmod(name, scopeDirMode); err != nil {
		return internalFailure("set the mode of "+name, err)
	}
	return nil
}

func (v *VFS) makeUserDirectory(in UserDirectory) error {
	err := v.root.Mkdir(in.Path, userDirMode)
	if err == nil {
		gid := -1
		if v.gid >= 0 {
			gid = v.gid
		}
		if err := v.root.Lchown(in.Path, int(in.UID), gid); err != nil {
			_ = v.root.Remove(in.Path)
			return internalFailure("set the owner of "+in.Path, err)
		}
		if err := v.root.Chmod(in.Path, userDirMode); err != nil {
			return internalFailure("set the mode of "+in.Path, err)
		}
		return nil
	}
	if !os.IsExist(err) {
		return internalFailure("make "+in.Path, err)
	}
	info, err := v.root.Lstat(in.Path)
	if err != nil {
		return internalFailure("read "+in.Path, err)
	}
	if !info.IsDir() {
		return Fail(CodePathConflict, in.Path+" is not a directory", nil)
	}
	if uid, _ := Owner(info); uid != in.UID {
		return Fail(CodeOwnerMismatch, fmt.Sprintf("%s is owned by uid %d, not %d", in.Path, uid, in.UID), nil)
	}
	if info.Mode().Perm() != userDirMode || info.Mode()&(os.ModeSetgid|os.ModeSetuid|os.ModeSticky) != 0 {
		if err := v.root.Chmod(in.Path, userDirMode); err != nil {
			return internalFailure("set the mode of "+in.Path, err)
		}
	}
	return nil
}

// RefreshUsage sums the size of the files of each quota scope directory and writes the usage
// file `.bai/usage/usage.json`, replacing the one before. A directory that cannot be read counts
// for what could be read.
func (v *VFS) RefreshUsage(ctx context.Context) error {
	usage := Usage{Volume: v.name, UpdatedAt: v.now().UTC(), Scopes: map[string]int64{}}
	for _, kind := range []string{storageproxy.QuotaScopeUser, storageproxy.QuotaScopeProject} {
		scopes, err := v.readDir(kind)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return internalFailure("read "+kind, err)
		}
		for _, s := range scopes {
			if !s.IsDir() {
				continue
			}
			size, err := v.size(ctx, kind+"/"+s.Name())
			if err != nil {
				return err
			}
			usage.Scopes[kind+":"+s.Name()] = size
		}
	}
	data, err := json.Marshal(usage)
	if err != nil {
		return internalFailure("encode the usage", err)
	}
	dir, err := v.root.OpenRoot(ManagementDir + "/" + UsageDir)
	if err != nil {
		return internalFailure("open the usage directory", err)
	}
	defer func() { _ = dir.Close() }()
	if err := Replace(dir, usageFile, data); err != nil {
		return internalFailure("write the usage file", err)
	}
	return nil
}

func (v *VFS) size(ctx context.Context, dir string) (int64, error) {
	var total int64
	err := fs.WalkDir(v.root.FS(), dir, func(_ string, e fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return nil
		}
		if e.Type().IsRegular() {
			if info, err := e.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}
