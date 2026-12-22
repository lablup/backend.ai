package volume

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// UploadErrorDomain is the error domain of an upload.
const UploadErrorDomain errcode.ErrorDomain = "storage-proxy-upload"

const (
	// StagingDir is the directory of a quota scope directory that holds the files being received.
	// The Storage Proxy worker makes it (VFS.CreateFolder and VFS.RefreshUsage).
	StagingDir  = ".uploads"
	stagingMode = os.ModeSetgid | 0o770

	uploadFileMode = os.FileMode(0o664)
	uploadIDBytes  = 16
	infoSuffix     = ".info"
	dataSuffix     = ".data"
	maxInfoBytes   = 64 << 10
	uploadBuffer   = 256 << 10
)

// UploadInfo is what the creation of an upload fixes. It is the content of the info file.
type UploadInfo struct {
	// Path is the target, relative to the vfolder root.
	Path   string `json:"path"`
	Length int64  `json:"length"`
	// User is the user the upload belongs to.
	User      string `json:"user"`
	Overwrite bool   `json:"overwrite"`
	// Metadata is the Upload-Metadata of the creation, as sent.
	Metadata string `json:"metadata"`
}

// UploadLocks holds the uploads this process works on. A fcntl lock belongs to a process, not to
// an open file, so it does not keep two requests of one process apart, and closing any descriptor
// of a file drops it. The zero value is ready.
type UploadLocks struct {
	mu   sync.Mutex
	held map[string]struct{}
}

func (l *UploadLocks) try(key string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, busy := l.held[key]; busy {
		return nil, false
	}
	if l.held == nil {
		l.held = map[string]struct{}{}
	}
	l.held[key] = struct{}{}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.held, key)
	}, true
}

// Uploads are the uploads of one vfolder. The state of an upload is in the staging directory of
// its quota scope, `<vfolder id>.<upload id>.info` and `.data`, so every replica of the Storage
// Proxy api sees it. The info file is written after the data file and removed before it: an upload
// with an info file and no data file is complete. The modification time of the data file is when
// bytes last arrived.
type Uploads struct {
	tree *Tree
	// dir is the staging directory, nil while the worker has not made it.
	dir     *os.File
	vfolder string
	locks   *UploadLocks
}

// OpenUploads opens the vfolder and the staging directory of its quota scope. Close the result.
func OpenUploads(s TreeSpec, locks *UploadLocks) (*Uploads, error) {
	tree, err := OpenTree(s)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = tree.Close()
		}
	}()
	dir, err := openStaging(s)
	if err != nil {
		return nil, err
	}
	keep = true
	return &Uploads{tree: tree, dir: dir, vfolder: s.VFolder.String(), locks: locks}, nil
}

// Close releases the vfolder and the staging directory.
func (u *Uploads) Close() error {
	if u.dir != nil {
		_ = u.dir.Close()
	}
	return u.tree.Close()
}

// scopeDirOf is the quota scope directory above the folder of a vfolder: `<kind>/<scope id>` of
// the layout of this backend, or the first name of a layout that starts with the scope id, as the
// one of main (`<scope id in hex>/..`).
func scopeDirOf(s TreeSpec) (string, bool) {
	folder := s.RelativePath
	if folder == "" {
		folder = folderPath(s.Scope, s.VFolder)
	}
	id := s.Scope.ID.String()
	for _, dir := range []string{s.Scope.Kind + "/" + id, strings.ReplaceAll(id, "-", ""), id} {
		if strings.HasPrefix(folder, dir+"/") {
			return dir, true
		}
	}
	return "", false
}

// openStaging opens the staging directory, or returns nil when there is none.
func openStaging(s TreeSpec) (*os.File, error) {
	scope, ok := scopeDirOf(s)
	if !ok {
		return nil, nil
	}
	vol, err := os.Open(s.VolumeRoot)
	if err != nil {
		return nil, fileError(errcode.Read, err)
	}
	defer func() { _ = vol.Close() }()
	cur, err := openDirAt(vol, ".")
	if err != nil {
		return nil, fileError(errcode.Read, err)
	}
	for name := range strings.SplitSeq(scope+"/"+StagingDir, "/") {
		if cur, err = step(cur, name, openFlags{open: unix.O_RDONLY | unix.O_DIRECTORY, crossMount: true}); err != nil {
			if isNotExist(err) {
				return nil, nil
			}
			return nil, fileError(errcode.Read, err)
		}
	}
	return cur, nil
}

func uploadConflict(op errcode.Operation, msg string) error {
	return errcode.NewSystem(UploadErrorDomain, op, errcode.Conflict).WithMsg(msg)
}

func noUpload(op errcode.Operation) error {
	return errcode.NewSystem(UploadErrorDomain, op, errcode.NotFound).WithMsg("no upload of this id")
}

func locked(op errcode.Operation) error {
	return uploadConflict(op, "upload_locked: another request holds the upload")
}

func validUploadID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == uploadIDBytes && hex.EncodeToString(b) == id
}

func (u *Uploads) name(id, suffix string) string { return u.vfolder + "." + id + suffix }

// Info reads an upload. An unknown id, or one of another vfolder, is not found.
func (u *Uploads) Info(id string) (UploadInfo, error) {
	if u.dir == nil || !validUploadID(id) {
		return UploadInfo{}, noUpload(errcode.Read)
	}
	f, err := openAt(u.dir, u.name(id, infoSuffix), openFlags{open: unix.O_RDONLY})
	if err != nil {
		if isNotExist(err) {
			return UploadInfo{}, noUpload(errcode.Read)
		}
		return UploadInfo{}, fileError(errcode.Read, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxInfoBytes))
	if err != nil {
		return UploadInfo{}, fileError(errcode.Read, err)
	}
	var info UploadInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return UploadInfo{}, errcode.NewSystem(UploadErrorDomain, errcode.Read, errcode.Internal).Wrap(err)
	}
	return info, nil
}

// Offset is the number of bytes received: the size of the data file after it is opened, which
// reads fresh attributes on NFS, and the length of a complete upload. While another request of
// this process holds the upload the file is not opened, since its close would drop the lock.
func (u *Uploads) Offset(id string, info UploadInfo) (int64, error) {
	name := u.name(id, dataSuffix)
	release, free := u.locks.try(name)
	var st unix.Stat_t
	var err error
	if free {
		defer release()
		st, err = openStat(u.dir, name)
	} else {
		st, err = statAt(u.dir, name)
	}
	if isNotExist(err) {
		// Removed by the publish or by the end of the upload.
		if _, err := u.Info(id); err != nil {
			return 0, err
		}
		return info.Length, nil
	}
	if err != nil {
		return 0, fileError(errcode.Read, err)
	}
	return st.Size, nil
}

func openStat(dir *os.File, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	f, err := openAt(dir, name, openFlags{open: unix.O_RDONLY})
	if err != nil {
		return st, err
	}
	defer func() { _ = f.Close() }()
	err = unix.Fstat(int(f.Fd()), &st)
	return st, err
}

// checkTarget checks that the parent of p exists and that p can take a file.
func (u *Uploads) checkTarget(p string, overwrite bool) error {
	at, err := u.tree.locate(p, errcode.Create)
	if err != nil {
		return err
	}
	defer func() { _ = at.dir.Close() }()
	st, err := statAt(at.dir, at.name)
	switch {
	case isNotExist(err):
		return nil
	case err != nil:
		return fileError(errcode.Create, err)
	case isDirStat(st):
		return uploadConflict(errcode.Create, "the path is a directory")
	case !overwrite:
		return uploadConflict(errcode.Create, "the path exists")
	}
	return nil
}

// Create makes an upload and returns its id. An upload of length 0 is complete at once.
func (u *Uploads) Create(info UploadInfo) (string, error) {
	if err := u.checkTarget(info.Path, info.Overwrite); err != nil {
		return "", err
	}
	if u.dir == nil {
		return "", uploadConflict(errcode.Create, "upload_staging_unavailable: the Storage Proxy worker has not made the staging directory of the quota scope yet; it does at the next usage refresh")
	}
	random := make([]byte, uploadIDBytes)
	if _, err := rand.Read(random); err != nil {
		return "", errcode.NewSystem(UploadErrorDomain, errcode.Create, errcode.Internal).Wrap(err)
	}
	id := hex.EncodeToString(random)
	release, free := u.locks.try(u.name(id, dataSuffix))
	if !free {
		return "", locked(errcode.Create)
	}
	defer release()
	if err := u.create(id, info); err != nil {
		u.remove(id)
		return "", err
	}
	return id, nil
}

func (u *Uploads) create(id string, info UploadInfo) error {
	f, err := u.createFile(u.name(id, dataSuffix))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := u.writeInfo(id, info); err != nil {
		return err
	}
	if info.Length == 0 {
		return u.publish(f, id, info)
	}
	return nil
}

// createFile makes a new file of the staging directory, mode 0664 and the data group.
func (u *Uploads) createFile(name string) (*os.File, error) {
	f, err := openCreate(u.dir, name)
	if err != nil {
		return nil, fileError(errcode.Create, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
		}
	}()
	if err := u.setFile(f); err != nil {
		return nil, err
	}
	keep = true
	return f, nil
}

func openCreate(dir *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

// setFile sets the group and the mode of a file through its handle, which the umask does not change.
func (u *Uploads) setFile(f *os.File) error {
	if u.tree.gid != nil {
		if err := f.Chown(-1, *u.tree.gid); err != nil {
			return fileError(errcode.Create, err)
		}
	}
	if err := f.Chmod(uploadFileMode); err != nil {
		return fileError(errcode.Create, err)
	}
	return nil
}

// writeInfo publishes the info file whole, by a rename of a temporary one.
func (u *Uploads) writeInfo(id string, info UploadInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return errcode.NewSystem(UploadErrorDomain, errcode.Create, errcode.Internal).Wrap(err)
	}
	tmp := TempPrefix + u.name(id, infoSuffix)
	f, err := u.createFile(tmp)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(data); err != nil {
		return fileError(errcode.Create, err)
	}
	if err := f.Sync(); err != nil {
		return fileError(errcode.Create, err)
	}
	fd := int(u.dir.Fd())
	if err := unix.Renameat(fd, tmp, fd, u.name(id, infoSuffix)); err != nil {
		return fileError(errcode.Create, err)
	}
	return nil
}

// remove deletes the files of an upload, the info file first.
func (u *Uploads) remove(id string) {
	for _, name := range []string{u.name(id, infoSuffix), TempPrefix + u.name(id, infoSuffix), u.name(id, dataSuffix)} {
		_ = unlinkAt(u.dir, name)
	}
}

// heldUpload is an upload locked for this request. file is nil when the upload is complete.
type heldUpload struct {
	file    *os.File
	release func()
}

func (h heldUpload) Close() {
	if h.file != nil {
		_ = h.file.Close()
	}
	h.release()
}

// hold takes the lock of the upload, in this process and by fcntl between processes, and does not
// wait for either. Close the result.
func (u *Uploads) hold(id string, op errcode.Operation) (heldUpload, error) {
	name := u.name(id, dataSuffix)
	release, free := u.locks.try(name)
	if !free {
		return heldUpload{}, locked(op)
	}
	held := heldUpload{release: release}
	keep := false
	defer func() {
		if !keep {
			held.Close()
		}
	}()
	f, err := u.lockData(name, op)
	if err != nil {
		return heldUpload{}, err
	}
	held.file = f
	// The upload may have ended before the lock was taken.
	if _, err := u.Info(id); err != nil {
		return heldUpload{}, err
	}
	keep = true
	return held, nil
}

// lockData opens and locks the data file, or returns nil when there is none.
func (u *Uploads) lockData(name string, op errcode.Operation) (*os.File, error) {
	f, err := openAt(u.dir, name, openFlags{open: unix.O_RDWR})
	if err != nil {
		if isNotExist(err) {
			return nil, nil
		}
		return nil, fileError(op, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
		}
	}()
	lock := unix.Flock_t{Type: unix.F_WRLCK, Whence: io.SeekStart}
	if err := unix.FcntlFlock(f.Fd(), unix.F_SETLK, &lock); err != nil {
		if isWouldBlock(err) || isPermission(err) {
			return nil, locked(op)
		}
		return nil, fileError(op, err)
	}
	// The holder before may have published or removed the file this handle was opened from.
	var opened unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &opened); err != nil {
		return nil, fileError(op, err)
	}
	named, err := statAt(u.dir, name)
	switch {
	case isNotExist(err):
		return nil, nil
	case err != nil:
		return nil, fileError(op, err)
	case named.Ino != opened.Ino || named.Dev != opened.Dev:
		return nil, nil
	}
	keep = true
	return f, nil
}

// Terminate ends an upload. The file of a complete one stays.
func (u *Uploads) Terminate(id string) error {
	h, err := u.hold(id, errcode.Purge)
	if err != nil {
		return err
	}
	defer h.Close()
	u.remove(id)
	return nil
}

// Chunk is the input of an append.
type Chunk struct {
	// Offset is where the body starts.
	Offset int64
	Body   io.Reader
	// Size is the length of the body, negative when it is not known.
	Size int64
}

// Append writes the body at its offset and returns the bytes received, synced to the volume. A body
// that ends in an error keeps what arrived. tooLarge reports a body that is longer than the rest of
// the upload, of which nothing is kept. When the last byte arrives the file is published; if that
// fails the bytes stay, and an empty append at the length publishes again.
func (u *Uploads) Append(id string, c Chunk) (offset int64, tooLarge bool, err error) {
	h, err := u.hold(id, errcode.Update)
	if err != nil {
		return 0, false, err
	}
	defer h.Close()
	info, err := u.Info(id)
	if err != nil {
		return 0, false, err
	}
	at := info.Length
	if h.file != nil {
		st, err := h.file.Stat()
		if err != nil {
			return 0, false, fileError(errcode.Update, err)
		}
		at = st.Size()
	}
	if c.Offset != at {
		return 0, false, uploadConflict(errcode.Update, "Upload-Offset is not the number of bytes received")
	}
	rest := info.Length - at
	if c.Size > rest {
		return 0, true, nil
	}
	if h.file == nil {
		// Complete: a repeat of the last request. A body of unknown size is read to see that it is empty.
		if n, _ := c.Body.Read(make([]byte, 1)); n > 0 {
			return 0, true, nil
		}
		return at, false, nil
	}
	written, over, werr := receive(h.file, c.Body, at, info.Length)
	if over {
		if err := h.file.Truncate(at); err != nil {
			return 0, false, fileError(errcode.Update, err)
		}
		written = at
	}
	if err := h.file.Sync(); err != nil {
		return 0, false, fileError(errcode.Update, err)
	}
	switch {
	case over:
		return 0, true, nil
	case werr != nil:
		return 0, false, fileError(errcode.Update, werr)
	case written == info.Length:
		if err := u.publish(h.file, id, info); err != nil {
			return 0, false, err
		}
	}
	return written, false, nil
}

// receive writes body to f from the offset at until it ends, by its end or by an error of the
// reading. over reports more bytes than length. werr is an error of the writing.
func receive(f *os.File, body io.Reader, at, length int64) (end int64, over bool, werr error) {
	buf := make([]byte, uploadBuffer)
	for {
		n, rerr := body.Read(buf)
		if int64(n) > length-at {
			return at, true, nil
		}
		if n > 0 {
			written, err := f.WriteAt(buf[:n], at)
			at += int64(written)
			if err != nil {
				return at, false, err
			}
		}
		if rerr != nil {
			return at, false, nil
		}
	}
}

// publish moves the data file to the target of the upload. It replaces nothing unless the upload
// says so, and on a failure the data file stays.
func (u *Uploads) publish(f *os.File, id string, info UploadInfo) error {
	if err := u.setFile(f); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return fileError(errcode.Create, err)
	}
	dst, err := u.tree.locate(info.Path, errcode.Create)
	if err != nil {
		return err
	}
	defer func() { _ = dst.dir.Close() }()
	src := location{dir: u.dir, name: u.name(id, dataSuffix)}
	if err := u.move(src, dst, info.Overwrite); err != nil {
		return err
	}
	// The file is in place; a failure to sync its directory does not undo that.
	_ = dst.dir.Sync()
	return nil
}

func (u *Uploads) move(src, dst location, overwrite bool) error {
	// A link a move without RENAME_NOREPLACE made before it was cut short.
	if a, err := statAt(src.dir, src.name); err == nil {
		if b, err := statAt(dst.dir, dst.name); err == nil && a.Ino == b.Ino && a.Dev == b.Dev {
			if err := unlinkAt(src.dir, src.name); err != nil {
				return fileError(errcode.Create, err)
			}
			return nil
		}
	}
	if st, err := statAt(dst.dir, dst.name); err == nil && isDirStat(st) {
		return uploadConflict(errcode.Create, "the path is a directory")
	}
	var err error
	if overwrite {
		err = unix.Renameat(int(src.dir.Fd()), src.name, int(dst.dir.Fd()), dst.name)
	} else {
		err = u.tree.exclusive(entryRef{fd: int(src.dir.Fd()), name: src.name}, entryRef{fd: int(dst.dir.Fd()), name: dst.name})
		if err != nil && isNotSupported(err) {
			err = u.tree.renameWithoutFlag(src, dst)
		}
	}
	switch {
	case err == nil:
		return nil
	case isExist(err):
		return uploadConflict(errcode.Create, "the path exists")
	}
	return fileError(errcode.Create, err)
}
