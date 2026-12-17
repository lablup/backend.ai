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
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

const (
	scopeDirMode = os.FileMode(0o755)
	folderMode   = os.ModeSetgid | 0o775
	userDirMode  = os.FileMode(0o700)
	groupRW      = os.FileMode(0o060)
	groupRWX     = os.FileMode(0o070)
	usersSuffix  = ".users"
	partialInfix = ".partial-"
	usageFile    = "usage.json"
	pathParts    = 3
	copyChunk    = 32 << 10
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
	// BeforeCopy is called by CloneFolder with the path of an entry of the source, relative to the
	// source, after the entry was read with lstat and before it is opened. It is for tests that
	// change the entry at that point.
	BeforeCopy func(path string)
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
	hook func(path string)

	locks keyedLock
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
	return &VFS{name: o.Name, root: r, gid: o.DataGID, now: now, hook: o.BeforeCopy}, nil
}

// Close releases the volume root.
func (v *VFS) Close() error { return v.root.Close() }

func folderPath(scope storageproxy.QuotaScope, vf fmt.Stringer) string {
	return scope.Kind + "/" + scope.ID.String() + "/" + vf.String()
}

// checkShape checks that p is the path of a vfolder: `<kind>/<scope id>/<vfolder id>`.
func checkShape(p string) error {
	parts := strings.Split(p, "/")
	if len(parts) != pathParts {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not <kind>/<scope id>/<vfolder id>", p), nil)
	}
	if _, err := storageproxy.ParseQuotaScopeID(parts[0] + ":" + parts[1]); err != nil {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q has no quota scope", p), err)
	}
	if u, err := uuid.Parse(parts[2]); err != nil || u.String() != parts[2] {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q has no vfolder id", p), err)
	}
	return nil
}

// checkFolderPath checks that p is the path of the vfolder vf.
func checkFolderPath(p string, vf fmt.Stringer) error {
	if err := checkShape(p); err != nil {
		return err
	}
	if !strings.HasSuffix(p, "/"+vf.String()) {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not of vfolder %s", p, vf), nil)
	}
	return nil
}

func internalFailure(op string, err error) error {
	if os.IsPermission(err) {
		return Fail(storageproxy.CodePermissionDenied, op, err)
	}
	return Fail(storageproxy.CodeInternal, op, err)
}

// ensureScope makes the parents of the vfolder path, 0755, and sets the mode of the ones that exist.
func (v *VFS) ensureScope(folder string) error {
	kind, rest, _ := strings.Cut(folder, "/")
	scope := kind + "/" + strings.SplitN(rest, "/", 2)[0]
	for _, dir := range []string{kind, scope} {
		if err := v.root.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
			return internalFailure("make "+dir, err)
		}
		info, err := v.root.Lstat(dir)
		if err != nil {
			return internalFailure("read "+dir, err)
		}
		if !info.IsDir() {
			return Fail(storageproxy.CodePathConflict, dir+" is not a directory", nil)
		}
		if info.Mode().Perm() != scopeDirMode || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			if err := v.root.Chmod(dir, scopeDirMode); err != nil {
				return internalFailure("set the mode of "+dir, err)
			}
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
			return Fail(storageproxy.CodePathConflict, name+" is not a directory", nil)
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
	err := v.locks.do(folder, func() error {
		if err := v.ensureScope(folder); err != nil {
			return err
		}
		return v.makeFolder(folder)
	})
	if err != nil {
		return "", err
	}
	return folder, nil
}

// CloneFolder copies the source vfolder to a directory next to the new vfolder, one for each
// attempt, and renames it, so the new vfolder is either complete or absent. A new vfolder that
// exists is the result of an earlier attempt. The copy never follows a link: it opens the source
// and every directory below it relative to its parent, checks with os.SameFile that what it opened
// is what lstat read, and copies a symbolic link as a link.
func (v *VFS) CloneFolder(ctx context.Context, in Clone) (string, error) {
	if err := checkShape(in.Source); err != nil {
		return "", err
	}
	folder := folderPath(in.Scope, in.VFolder)
	err := v.locks.do(folder, func() error { return v.clone(ctx, in, folder) })
	if err != nil {
		return "", err
	}
	return folder, nil
}

func (v *VFS) clone(ctx context.Context, in Clone, folder string) error {
	if _, err := v.root.Lstat(folder); err == nil {
		return nil
	}
	src, err := v.root.Lstat(in.Source)
	if err != nil {
		if os.IsNotExist(err) {
			return Fail(storageproxy.CodeSourceNotFound, "the source "+in.Source+" does not exist", err)
		}
		return internalFailure("read the source", err)
	}
	if !src.IsDir() {
		return Fail(storageproxy.CodeSourceNotFound, "the source "+in.Source+" is not a directory", nil)
	}
	if err := v.ensureScope(folder); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s%s%d", folder, partialInfix, in.Attempt)
	if err := v.root.RemoveAll(tmp); err != nil {
		return internalFailure("remove "+tmp, err)
	}
	if err := v.copyInto(ctx, in.Source, src, tmp); err != nil {
		_ = v.root.RemoveAll(tmp)
		return err
	}
	if err := v.setFolder(tmp, folderMode); err != nil {
		_ = v.root.RemoveAll(tmp)
		return err
	}
	if err := v.root.Rename(tmp, folder); err != nil {
		_ = v.root.RemoveAll(tmp)
		return internalFailure("rename "+tmp, err)
	}
	return nil
}

func (v *VFS) copyInto(ctx context.Context, source string, info fs.FileInfo, tmp string) error {
	src, err := v.root.OpenRoot(source)
	if err != nil {
		return internalFailure("open the source", err)
	}
	defer func() { _ = src.Close() }()
	if err := sameDir(src, info); err != nil {
		return err
	}
	if err := v.root.Mkdir(tmp, 0o700); err != nil {
		return internalFailure("make "+tmp, err)
	}
	dst, err := v.root.OpenRoot(tmp)
	if err != nil {
		return internalFailure("open "+tmp, err)
	}
	defer func() { _ = dst.Close() }()
	return v.copyDir(ctx, pair{src: src, dst: dst}, "")
}

// pair is a directory of the source and the directory of the copy it is copied into.
type pair struct{ src, dst *os.Root }

// sameDir checks that the directory root is the directory that info describes.
func sameDir(r *os.Root, info fs.FileInfo) error {
	opened, err := r.Stat(".")
	if err != nil {
		return internalFailure("read an opened directory", err)
	}
	if !os.SameFile(info, opened) {
		return Fail(storageproxy.CodeChanged, "a directory changed while it was copied", nil)
	}
	return nil
}

// copyDir copies the entries of the directory src into the directory dst. rel is the path of src
// below the source.
func (v *VFS) copyDir(ctx context.Context, p pair, rel string) error {
	d, err := p.src.Open(".")
	if err != nil {
		return internalFailure("read "+rel, err)
	}
	entries, err := readAndClose(d)
	if err != nil {
		return internalFailure("read "+rel, err)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.copyEntry(ctx, p, path.Join(rel, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// copyEntry copies the entry rel, named by the last element in src.
func (v *VFS) copyEntry(ctx context.Context, p pair, rel string) error {
	name := path.Base(rel)
	info, err := p.src.Lstat(name)
	if err != nil {
		return internalFailure("read "+rel, err)
	}
	if v.hook != nil {
		v.hook(rel)
	}
	switch {
	case info.IsDir():
		return v.copySubdir(ctx, p, rel, info)
	case info.Mode().IsRegular():
		return v.copyFile(ctx, p, name, info)
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := p.src.Readlink(name)
		if err != nil {
			return internalFailure("read the link "+rel, err)
		}
		if err := p.dst.Symlink(target, name); err != nil {
			return internalFailure("make the link "+rel, err)
		}
		return nil
	default:
		return Fail(storageproxy.CodeUnsupportedFile, rel+" is not a file, a directory or a link", nil)
	}
}

func (v *VFS) copySubdir(ctx context.Context, p pair, rel string, info fs.FileInfo) error {
	name := path.Base(rel)
	s, err := p.src.OpenRoot(name)
	if err != nil {
		return internalFailure("open "+rel, err)
	}
	defer func() { _ = s.Close() }()
	if err := sameDir(s, info); err != nil {
		return err
	}
	if err := p.dst.Mkdir(name, 0o700); err != nil {
		return internalFailure("make "+rel, err)
	}
	d, err := p.dst.OpenRoot(name)
	if err != nil {
		return internalFailure("open "+rel, err)
	}
	defer func() { _ = d.Close() }()
	if err := v.copyDir(ctx, pair{src: s, dst: d}, rel); err != nil {
		return err
	}
	if v.gid >= 0 {
		if err := p.dst.Lchown(name, -1, v.gid); err != nil {
			return internalFailure("set the group of "+rel, err)
		}
	}
	if err := p.dst.Chmod(name, os.ModeSetgid|info.Mode().Perm()|groupRWX); err != nil {
		return internalFailure("set the mode of "+rel, err)
	}
	return nil
}

func (v *VFS) copyFile(ctx context.Context, p pair, name string, info fs.FileInfo) error {
	in, err := p.src.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return internalFailure("open "+name, err)
	}
	defer func() { _ = in.Close() }()
	opened, err := in.Stat()
	if err != nil {
		return internalFailure("read "+name, err)
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return Fail(storageproxy.CodeChanged, name+" changed while it was copied", nil)
	}
	out, err := p.dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return internalFailure("make "+name, err)
	}
	defer func() { _ = out.Close() }()
	buf := make([]byte, copyChunk)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return internalFailure("copy "+name, werr)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return internalFailure("copy "+name, rerr)
		}
	}
	if v.gid >= 0 {
		if err := out.Chown(-1, v.gid); err != nil {
			return internalFailure("set the group of "+name, err)
		}
	}
	if err := out.Chmod(info.Mode().Perm() | groupRW); err != nil {
		return internalFailure("set the mode of "+name, err)
	}
	return nil
}

// PurgeFolder removes the vfolder, its user directories and what is left of its copies. A vfolder
// that is gone is not an error. A path that is not `<kind>/<scope id>/<vfolder id>` of the vfolder
// is refused, so no other directory of the volume is deleted. A link inside the vfolder is removed,
// not followed.
func (v *VFS) PurgeFolder(ctx context.Context, in Purge) error {
	if err := checkFolderPath(in.Path, in.VFolder); err != nil {
		return err
	}
	return v.locks.do(in.Path, func() error { return v.purge(ctx, in.Path) })
}

func (v *VFS) purge(ctx context.Context, folder string) error {
	partials, err := v.partials(folder)
	if err != nil {
		return err
	}
	for _, p := range append([]string{folder, folder + usersSuffix}, partials...) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.root.RemoveAll(p); err != nil {
			return internalFailure("remove "+p, err)
		}
	}
	return nil
}

// partials lists the temporary copies of the vfolder.
func (v *VFS) partials(folder string) ([]string, error) {
	parent, base := path.Split(folder)
	entries, err := v.readDir(strings.TrimSuffix(parent, "/"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, internalFailure("read "+parent, err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+partialInfix) {
			out = append(out, parent+e.Name())
		}
	}
	return out, nil
}

func (v *VFS) readDir(name string) ([]fs.DirEntry, error) {
	d, err := v.root.Open(name)
	if err != nil {
		return nil, err
	}
	return readAndClose(d)
}

// readAndClose lists the directory d and closes it.
func readAndClose(d *os.File) ([]fs.DirEntry, error) {
	defer func() { _ = d.Close() }()
	return d.ReadDir(-1)
}

// CreateUserDirectory makes `<vfolder path>.users` (owned by the process, 0755) and the user
// directory in it, owned by the user, 0700. The vfolder path is the one of the quota scope and the
// vfolder of the request. A user directory that exists with the user as owner is kept and its mode
// is set again; one with another owner is a failure.
func (v *VFS) CreateUserDirectory(ctx context.Context, in UserDirectory) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := path.Dir(in.Path)
	folder, ok := strings.CutSuffix(parent, usersSuffix)
	if !ok || folder != folderPath(in.Scope, in.VFolder) {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not %s%s/<user id> of the vfolder and the quota scope", in.Path, folderPath(in.Scope, in.VFolder), usersSuffix), nil)
	}
	return v.locks.do(folder, func() error {
		info, err := v.root.Lstat(folder)
		if err != nil || !info.IsDir() {
			return Fail(storageproxy.CodeVFolderNotFound, "the vfolder "+folder+" does not exist", err)
		}
		if err := v.makeParent(parent); err != nil {
			return err
		}
		return v.makeUserDirectory(in)
	})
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
		return Fail(storageproxy.CodePathConflict, in.Path+" is not a directory", nil)
	}
	if uid, _ := Owner(info); uid != in.UID {
		return Fail(storageproxy.CodeOwnerMismatch, fmt.Sprintf("%s is owned by uid %d, not %d", in.Path, uid, in.UID), nil)
	}
	if info.Mode().Perm() != userDirMode || info.Mode()&(os.ModeSetgid|os.ModeSetuid|os.ModeSticky) != 0 {
		if err := v.root.Chmod(in.Path, userDirMode); err != nil {
			return internalFailure("set the mode of "+in.Path, err)
		}
	}
	return nil
}

// RefreshUsage sums the size of the files of each quota scope directory and writes the usage
// file `.bai/usage/usage.json`, replacing the one before. It walks with lstat and does not follow
// a link. A directory that cannot be read counts for what could be read.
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
			size, err := v.scopeSize(ctx, kind+"/"+s.Name())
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

func (v *VFS) scopeSize(ctx context.Context, dir string) (int64, error) {
	info, err := v.root.Lstat(dir)
	if err != nil || !info.IsDir() {
		return 0, nil
	}
	r, err := v.root.OpenRoot(dir)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = r.Close() }()
	return sizeOf(ctx, r, info)
}

// sizeOf sums the regular files below the directory r, that info describes.
func sizeOf(ctx context.Context, r *os.Root, info fs.FileInfo) (int64, error) {
	if opened, err := r.Stat("."); err != nil || !os.SameFile(info, opened) {
		return 0, nil
	}
	d, err := r.Open(".")
	if err != nil {
		return 0, nil
	}
	entries, err := readAndClose(d)
	if err != nil {
		return 0, nil
	}
	var total int64
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		fi, err := r.Lstat(e.Name())
		if err != nil {
			continue
		}
		switch {
		case fi.Mode().IsRegular():
			total += fi.Size()
		case fi.IsDir():
			sub, err := sizeOfDir(ctx, r, e.Name(), fi)
			if err != nil {
				return 0, err
			}
			total += sub
		}
	}
	return total, nil
}

func sizeOfDir(ctx context.Context, r *os.Root, name string, info fs.FileInfo) (int64, error) {
	sub, err := r.OpenRoot(name)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = sub.Close() }()
	return sizeOf(ctx, sub, info)
}
