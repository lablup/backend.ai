package volume

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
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
	groupR       = os.FileMode(0o040)
	groupRX      = os.FileMode(0o050)
	usersSuffix  = ".users"
	partialInfix = ".partial-"
	pathParts    = 3
	// mainPathParts is the number of names of a vfolder path of the layout of main.
	mainPathParts = 4
	copyChunk     = 16 << 20
	// defaultMaxDepth is the depth of directories a walk goes down when VFSOptions.MaxDepth is 0.
	defaultMaxDepth = 64
	// defaultMaxStallRounds is the number of rounds without progress a purge stands when
	// VFSOptions.MaxStallRounds is 0.
	defaultMaxStallRounds = 3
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
	// MaxDepth is how many directories deep below a vfolder a clone and the usage go. A deeper
	// vfolder fails a clone with CodeTooDeep, and the usage counts it up to the limit. A purge has no
	// limit. Zero means 64.
	MaxDepth int
	// MaxStallRounds is how many rounds in a row a purge may make no progress before it fails with
	// CodePurgeStalled. Zero means 3.
	MaxStallRounds int
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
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
	// maxDepth bounds the walks.
	maxDepth int
	// maxStall bounds the rounds of a purge that make no progress.
	maxStall int
	log      *slog.Logger
	// hook is called by a clone with the path of an entry of the source, after lstat and before the
	// entry is opened. Tests set it.
	hook func(path string)
	// beforeRead is called by a purge with the path of a directory, before each read of it. Tests set
	// it.
	beforeRead func(dir string)
	// beforeDetach is called by a purge with the path of a directory it found, before it moves it.
	// Tests set it.
	beforeDetach func(path string)
	// beforeSweepLock is called by a sweep with an expired upload, before it takes its lock. Tests
	// set it.
	beforeSweepLock func(upload string)
	// warnMu guards warned.
	warnMu sync.Mutex
	// warned holds the vfolders the usage logged as too deep, by directory name.
	warned map[string]struct{}

	locks keyedLock
}

// NewVFS opens the volume root.
func NewVFS(o VFSOptions) (*VFS, error) {
	if o.Name == "" {
		return nil, fmt.Errorf("vfs volume has no name")
	}
	if o.MaxDepth < 0 || o.MaxStallRounds < 0 {
		return nil, fmt.Errorf("vfs volume %q has a negative depth or stall limit", o.Name)
	}
	r, err := os.OpenRoot(o.Root)
	if err != nil {
		return nil, fmt.Errorf("open the root of volume %q: %w", o.Name, err)
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	depth := o.MaxDepth
	if depth == 0 {
		depth = defaultMaxDepth
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	stall := o.MaxStallRounds
	if stall == 0 {
		stall = defaultMaxStallRounds
	}
	return &VFS{name: o.Name, root: r, gid: o.DataGID, now: now, maxDepth: depth, maxStall: stall, log: log}, nil
}

// Close releases the volume root.
func (v *VFS) Close() error { return v.root.Close() }

func folderPath(scope storageproxy.QuotaScope, vf fmt.Stringer) string {
	return scope.Kind + "/" + scope.ID.String() + "/" + vf.String()
}

// mainFolderPath is the path of the vfolder vf in the layout of main:
// `<scope id in hex>/<2>/<2>/<rest>`, the last three being the hex of the vfolder id.
func mainFolderPath(scope storageproxy.QuotaScope, vf fmt.Stringer) string {
	h := hexID(vf)
	return path.Join(hexID(scope.ID), h[:2], h[2:4], h[4:])
}

// hexID is a uuid without dashes.
func hexID(id fmt.Stringer) string { return strings.ReplaceAll(id.String(), "-", "") }

// isHexID reports whether s is a uuid as 32 lower case hex digits.
func isHexID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && hexID(id) == s
}

// folderRef is a parsed path of a vfolder.
type folderRef struct {
	path string
	// scopeDir is the quota scope directory above the vfolder.
	scopeDir string
	// hex is the vfolder id as 32 hex digits.
	hex string
}

// parseFolderPath parses the path of a vfolder: `<kind>/<scope id>/<vfolder id>`, or the layout of
// main, `<scope id in hex>/<2>/<2>/<rest>`.
func parseFolderPath(p string) (folderRef, error) {
	parts := strings.Split(p, "/")
	switch len(parts) {
	case pathParts:
		if _, err := storageproxy.ParseQuotaScopeID(parts[0] + ":" + parts[1]); err != nil {
			return folderRef{}, Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q has no quota scope", p), err)
		}
		u, err := uuid.Parse(parts[2])
		if err != nil || u.String() != parts[2] {
			return folderRef{}, Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q has no vfolder id", p), err)
		}
		return folderRef{path: p, scopeDir: parts[0] + "/" + parts[1], hex: hexID(u)}, nil
	case mainPathParts:
		h := parts[1] + parts[2] + parts[3]
		if !isHexID(parts[0]) || len(parts[1]) != 2 || len(parts[2]) != 2 || !isHexID(h) {
			return folderRef{}, Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not <scope hex>/<2>/<2>/<rest>", p), nil)
		}
		return folderRef{path: p, scopeDir: parts[0], hex: h}, nil
	}
	return folderRef{}, Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not the path of a vfolder", p), nil)
}

// checkNoLink checks that neither p nor a directory above it is a symbolic link, which os.Root
// would follow to another directory of the volume. What does not exist is not a link.
func (v *VFS) checkNoLink(p string) error {
	var cur string
	for name := range strings.SplitSeq(p, "/") {
		cur = path.Join(cur, name)
		info, err := v.root.Lstat(cur)
		if err != nil {
			if isNotExist(err) {
				return nil
			}
			return internalFailure("read "+cur, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q goes through the link %q", p, cur), nil)
		}
	}
	return nil
}

// ensureStaging makes the staging directory of the uploads in the quota scope directory scope,
// writable by the data group, so the Storage Proxy api can use it. It sets the group and the mode
// of one that exists again.
func (v *VFS) ensureStaging(scope string) error {
	name := scope + "/" + StagingDir
	if err := v.root.Mkdir(name, 0o700); err != nil {
		if !isExist(err) {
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
	return v.setFolder(name, stagingMode)
}

// ensureScope makes the parents of the vfolder path, 0755, with the staging directory in the quota
// scope, and sets the mode of the ones that exist.
func (v *VFS) ensureScope(folder string) error {
	kind, rest, _ := strings.Cut(folder, "/")
	scope := kind + "/" + strings.SplitN(rest, "/", 2)[0]
	for _, dir := range []string{kind, scope} {
		if err := v.root.Mkdir(dir, 0o700); err != nil && !isExist(err) {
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
	return v.ensureStaging(scope)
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
		if !isExist(err) {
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
	err := v.locks.do(ctx, folder, func() error {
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
	if _, err := parseFolderPath(in.Source); err != nil {
		return "", err
	}
	folder := folderPath(in.Scope, in.VFolder)
	err := v.locks.do(ctx, folder, func() error { return v.clone(ctx, in, folder) })
	if err != nil {
		return "", err
	}
	return folder, nil
}

func (v *VFS) clone(ctx context.Context, in Clone, folder string) error {
	if err := v.removePartials(ctx, folder); err != nil {
		return err
	}
	if _, err := v.root.Lstat(folder); err == nil {
		return nil
	}
	if err := v.checkNoLink(in.Source); err != nil {
		return err
	}
	src, err := v.root.Lstat(in.Source)
	if err != nil {
		if isNotExist(err) {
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
	if err := v.copyInto(ctx, in.Source, src, tmp); err != nil {
		v.dropPartial(ctx, tmp)
		return err
	}
	if err := v.setFolder(tmp, folderMode); err != nil {
		v.dropPartial(ctx, tmp)
		return err
	}
	if err := v.root.Rename(tmp, folder); err != nil {
		v.dropPartial(ctx, tmp)
		return internalFailure("rename "+tmp, err)
	}
	// The copy is done: remove what is left, so a failure of this ends nothing.
	_ = v.removePartials(ctx, folder)
	return nil
}

// dropPartial removes the temporary copy tmp of a clone that failed. A clone that was cancelled
// leaves it to the next attempt or to the purge of the vfolder, which remove every copy.
func (v *VFS) dropPartial(ctx context.Context, tmp string) {
	if ctx.Err() == nil {
		_ = v.root.RemoveAll(tmp)
	}
}

// removePartials removes every temporary copy of the vfolder, whichever attempt made it.
func (v *VFS) removePartials(ctx context.Context, folder string) error {
	partials, err := v.partials(folder)
	if err != nil {
		return err
	}
	for _, p := range partials {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.root.RemoveAll(p); err != nil {
			return internalFailure("remove "+p, err)
		}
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
	made, err := v.root.Lstat(tmp)
	if err != nil {
		return internalFailure("read "+tmp, err)
	}
	dst, err := v.root.OpenRoot(tmp)
	if err != nil {
		return internalFailure("open "+tmp, err)
	}
	defer func() { _ = dst.Close() }()
	if err := sameDir(dst, made); err != nil {
		return err
	}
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
		if err := v.checkRead(rel, info, groupRX); err != nil {
			return err
		}
		return v.copySubdir(ctx, p, rel, info)
	case info.Mode().IsRegular():
		if err := v.checkRead(rel, info, groupR); err != nil {
			return err
		}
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

// checkRead fails with permission_denied for an entry the data group cannot read by its group
// permission. The worker may hold CAP_DAC_OVERRIDE, which would read it all the same, and a clone
// must not copy what the group of the vfolder cannot read.
func (v *VFS) checkRead(rel string, info fs.FileInfo, need os.FileMode) error {
	if info.Mode().Perm()&need != need {
		return Fail(storageproxy.CodePermissionDenied, rel+" cannot be read by its group", nil)
	}
	if v.gid >= 0 {
		if _, gid := Owner(info); int(gid) != v.gid {
			return Fail(storageproxy.CodePermissionDenied, rel+" is not of the group of the volume", nil)
		}
	}
	return nil
}

func (v *VFS) copySubdir(ctx context.Context, p pair, rel string, info fs.FileInfo) error {
	if depth := strings.Count(rel, "/") + 1; depth > v.maxDepth {
		return Fail(storageproxy.CodeTooDeep, fmt.Sprintf("%s is deeper than %d directories", rel, v.maxDepth), nil)
	}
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
	for done := false; !done; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(out, in, copyChunk)
		if n < copyChunk && err == io.EOF {
			done = true
		} else if err != nil {
			return internalFailure("copy "+name, err)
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

// PurgeFolder removes the vfolder, its user directories, what is left of its copies and its uploads
// in the staging directory. A vfolder that is gone is not an error. A path that is not the path of
// the vfolder, in either layout, or that goes through a link is refused, so no other directory of
// the volume is deleted. A link inside the vfolder is removed, not followed.
func (v *VFS) PurgeFolder(ctx context.Context, in Purge) error {
	ref, err := parseFolderPath(in.Path)
	if err != nil {
		return err
	}
	if ref.hex != hexID(in.VFolder) {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not of vfolder %s", in.Path, in.VFolder), nil)
	}
	err = v.locks.do(ctx, ref.path, func() error { return v.purge(ctx, ref, in.VFolder.String()) })
	if err == nil {
		v.forgetWarning(in.VFolder.String())
	}
	return err
}

func (v *VFS) purge(ctx context.Context, ref folderRef, vfolder string) error {
	if err := v.checkNoLink(ref.path); err != nil {
		return err
	}
	partials, err := v.partials(ref.path)
	if err != nil {
		return err
	}
	for _, p := range append([]string{ref.path, ref.path + usersSuffix}, partials...) {
		if err := v.removeTree(ctx, p); err != nil {
			return err
		}
	}
	// After the vfolder: once it is gone no upload of it can be created or published.
	return v.purgeUploads(ctx, ref.scopeDir, vfolder)
}

// partials lists the temporary copies of the vfolder.
func (v *VFS) partials(folder string) ([]string, error) {
	parent, base := path.Split(folder)
	entries, err := v.readDir(strings.TrimSuffix(parent, "/"))
	if err != nil {
		if isNotExist(err) {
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
// vfolder of the request, in either layout, and goes through no link. A user directory that exists with the user as owner is kept and its mode
// is set again; one owned by root is given to the user; one with another owner is a failure.
func (v *VFS) CreateUserDirectory(ctx context.Context, in UserDirectory) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := path.Dir(in.Path)
	folder, ok := strings.CutSuffix(parent, usersSuffix)
	if !ok || (folder != folderPath(in.Scope, in.VFolder) && folder != mainFolderPath(in.Scope, in.VFolder)) {
		return Fail(storageproxy.CodeInvalidPath, fmt.Sprintf("path %q is not <vfolder path>%s/<user id> of the vfolder and the quota scope", in.Path, usersSuffix), nil)
	}
	return v.locks.do(ctx, folder, func() error {
		// The user directories are next to the vfolder, not below it, so each path is checked.
		for _, p := range []string{folder, parent} {
			if err := v.checkNoLink(p); err != nil {
				return err
			}
		}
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
	if err != nil && !isExist(err) {
		return internalFailure("make "+name, err)
	}
	if err := v.root.Chmod(name, scopeDirMode); err != nil {
		return internalFailure("set the mode of "+name, err)
	}
	return nil
}

// userDirectoryGID is the group a user directory gets, -1 to leave it.
func (v *VFS) userDirectoryGID() int { return max(v.gid, -1) }

func (v *VFS) makeUserDirectory(in UserDirectory) error {
	err := v.root.Mkdir(in.Path, userDirMode)
	if err == nil {
		if err := v.root.Lchown(in.Path, int(in.UID), v.userDirectoryGID()); err != nil {
			_ = v.root.Remove(in.Path)
			return internalFailure("set the owner of "+in.Path, err)
		}
		if err := v.root.Chmod(in.Path, userDirMode); err != nil {
			return internalFailure("set the mode of "+in.Path, err)
		}
		return nil
	}
	if !isExist(err) {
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
		// kubelet makes a missing subPath as root: such a directory is given to the user. Its content
		// stays.
		if uid != 0 {
			return Fail(storageproxy.CodeOwnerMismatch, fmt.Sprintf("%s is owned by uid %d, not %d", in.Path, uid, in.UID), nil)
		}
		if err := v.root.Lchown(in.Path, int(in.UID), v.userDirectoryGID()); err != nil {
			return internalFailure("set the owner of "+in.Path, err)
		}
	}
	if info.Mode().Perm() != userDirMode || info.Mode()&(os.ModeSetgid|os.ModeSetuid|os.ModeSticky) != 0 {
		if err := v.root.Chmod(in.Path, userDirMode); err != nil {
			return internalFailure("set the mode of "+in.Path, err)
		}
	}
	return nil
}

// RefreshUsage sums the size of the files of each quota scope directory. It walks with lstat and does not follow
// a link. A directory that cannot be read counts for what could be read. It also makes the staging
// directory of every quota scope that has none.
func (v *VFS) RefreshUsage(ctx context.Context) (storageproxy.Usage, error) {
	usage := storageproxy.Usage{Volume: v.name, UpdatedAt: v.now().UTC(), Scopes: map[string]int64{}}
	none := storageproxy.Usage{}
	for _, kind := range []string{storageproxy.QuotaScopeUser, storageproxy.QuotaScopeProject} {
		scopes, err := v.readDir(kind)
		if err != nil {
			if isNotExist(err) {
				continue
			}
			return none, internalFailure("read "+kind, err)
		}
		for _, s := range scopes {
			if s.IsDir() {
				v.refreshStaging(kind + "/" + s.Name())
			}
			size, err := v.scopeSize(ctx, kind+"/"+s.Name())
			if err != nil {
				return none, err
			}
			usage.Scopes[kind+":"+s.Name()] = size
		}
	}
	if err := v.refreshMainStaging(); err != nil {
		return none, err
	}
	return usage, nil
}

// WriteUsage writes the usage file of the volume at root, replacing the one before.
func WriteUsage(root string, data []byte) error {
	dir, err := OpenDir(root, UsageDir)
	if err != nil {
		return internalFailure("open the usage directory", err)
	}
	defer func() { _ = dir.Close() }()
	if err := Replace(dir, storageproxy.UsageFileName, data); err != nil {
		return internalFailure("write the usage file", err)
	}
	return nil
}

// refreshMainStaging makes the staging directory of the quota scopes of the layout of main.
func (v *VFS) refreshMainStaging() error {
	scopes, err := v.mainScopes()
	if err != nil {
		return internalFailure("read the volume root", err)
	}
	for _, s := range scopes {
		v.refreshStaging(s)
	}
	return nil
}

// mainScopes lists the quota scope directories of the layout of main, the directories of the
// volume root named by a scope id in hex.
func (v *VFS) mainScopes() ([]string, error) {
	entries, err := v.readDir(".")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && isHexID(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// refreshStaging makes the staging directory of a quota scope and logs a failure, which must not
// fail the usage of the volume.
func (v *VFS) refreshStaging(scope string) {
	if err := v.ensureStaging(scope); err != nil {
		v.log.Warn("vfs usage: the staging directory of a quota scope could not be made", "volume", v.name, "scope", scope, "error", err)
	}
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
		size, err := v.entrySize(ctx, r, fi)
		if err != nil {
			return 0, err
		}
		total += size
	}
	return total, nil
}

// entrySize is the size of an entry of a quota scope directory: a file, or a vfolder with what is
// below it. A vfolder that is deeper than the limit counts for what was summed before the walk
// reached the limit, and is logged once, so it does not fail the usage of the volume.
func (v *VFS) entrySize(ctx context.Context, r *os.Root, fi fs.FileInfo) (int64, error) {
	if !fi.IsDir() {
		if fi.Mode().IsRegular() {
			return fi.Size(), nil
		}
		return 0, nil
	}
	sub, err := r.OpenRoot(fi.Name())
	if err != nil {
		return 0, nil
	}
	defer func() { _ = sub.Close() }()
	var total int64
	err = v.walk(ctx, level{root: sub, info: fi}, func(f fs.FileInfo) {
		if f.Mode().IsRegular() {
			total += f.Size()
		}
	})
	if isTooDeep(err) {
		v.warnTooDeep(fi.Name())
		return total, nil
	}
	return total, err
}

// warnTooDeep logs a vfolder that is deeper than the limit, once for each vfolder.
func (v *VFS) warnTooDeep(vfolder string) {
	if v.firstWarning(vfolder) {
		v.log.Warn("vfs usage: a vfolder is deeper than the limit and is counted up to it", "volume", v.name, "vfolder", vfolder, "max_depth", v.maxDepth)
	}
}

// forgetWarning drops the record of a vfolder, so a vfolder that is purged does not stay in the map.
func (v *VFS) forgetWarning(vfolder string) {
	v.warnMu.Lock()
	defer v.warnMu.Unlock()
	delete(v.warned, vfolder)
}

// firstWarning records the vfolder and reports whether it is new.
func (v *VFS) firstWarning(vfolder string) bool {
	v.warnMu.Lock()
	defer v.warnMu.Unlock()
	if v.warned == nil {
		v.warned = map[string]struct{}{}
	}
	if _, seen := v.warned[vfolder]; seen {
		return false
	}
	v.warned[vfolder] = struct{}{}
	return true
}

// level is a directory of a walk: the opened directory, what lstat read of it, and how many
// directories are above it.
type level struct {
	root  *os.Root
	info  fs.FileInfo
	depth int
}

// walk calls visit with the lstat result of every entry that is not a directory below l, and goes
// into the directories. It does not follow a link. A directory that cannot be read counts for
// nothing, and one that is deeper than the limit is CodeTooDeep.
func (v *VFS) walk(ctx context.Context, l level, visit func(fs.FileInfo)) error {
	if l.depth > v.maxDepth {
		return Fail(storageproxy.CodeTooDeep, fmt.Sprintf("a directory is deeper than %d directories", v.maxDepth), nil)
	}
	if opened, err := l.root.Stat("."); err != nil || !os.SameFile(l.info, opened) {
		return nil
	}
	d, err := l.root.Open(".")
	if err != nil {
		return nil
	}
	entries, err := readAndClose(d)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		fi, err := l.root.Lstat(e.Name())
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			visit(fi)
			continue
		}
		if err := v.walkDir(ctx, l, fi, visit); err != nil {
			return err
		}
	}
	return nil
}

func (v *VFS) walkDir(ctx context.Context, parent level, fi fs.FileInfo, visit func(fs.FileInfo)) error {
	sub, err := parent.root.OpenRoot(fi.Name())
	if err != nil {
		return nil
	}
	defer func() { _ = sub.Close() }()
	return v.walk(ctx, level{root: sub, info: fi, depth: parent.depth + 1}, visit)
}
