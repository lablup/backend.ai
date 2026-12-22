package volume

import (
	"context"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// sweeping is the state of one sweep of the uploads of a volume.
type sweeping struct {
	// cutoff is the latest modification time of an upload to delete.
	cutoff time.Time
	limit  int
	result UploadSweepResult
	// beforeLock is VFS.beforeSweepLock.
	beforeLock func(upload string)
}

func (s *sweeping) full() bool { return s.result.Removed >= s.limit }

func (s *sweeping) fail(err error) {
	s.result.Failed++
	if s.result.FirstError == nil {
		s.result.FirstError = err
	}
}

// expired reports whether a file of the modification time of st is past the retention period.
func (s *sweeping) expired(st unix.Stat_t) bool {
	sec, nsec := st.Mtim.Unix()
	return time.Unix(sec, nsec).Before(s.cutoff)
}

// SweepUploads deletes the uploads of every quota scope that got no bytes for the retention period:
// by the modification time of the data file, or, with no data file, of the info file. An upload
// that another process holds stays. A link is not followed and an entry that is not of an upload
// stays.
func (v *VFS) SweepUploads(ctx context.Context, in UploadSweep) (UploadSweepResult, error) {
	s := &sweeping{cutoff: v.now().Add(-in.Retention), limit: in.Limit, beforeLock: v.beforeSweepLock}
	for _, scope := range v.sweepScopes(s) {
		if s.full() {
			break
		}
		if err := v.sweepScope(ctx, s, scope); err != nil {
			if ctx.Err() != nil {
				return s.result, ctx.Err()
			}
			s.fail(err)
		}
	}
	return s.result, nil
}

// sweepScopes lists the quota scope directories of both layouts.
func (v *VFS) sweepScopes(s *sweeping) []string {
	var out []string
	for _, kind := range []string{storageproxy.QuotaScopeUser, storageproxy.QuotaScopeProject} {
		entries, err := v.readDir(kind)
		if err != nil {
			if !isNotExist(err) {
				s.fail(err)
			}
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				out = append(out, kind+"/"+e.Name())
			}
		}
	}
	main, err := v.mainScopes()
	if err != nil {
		s.fail(err)
	}
	return append(out, main...)
}

// sweepScope sweeps the staging directory of a quota scope. The directory itself stays.
func (v *VFS) sweepScope(ctx context.Context, s *sweeping, scope string) error {
	dir, err := openStagingDir(v.root.Name(), scope)
	if err != nil || dir == nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	for !s.full() {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := dir.ReadDir(removeBatch)
		for _, e := range entries {
			if s.full() {
				break
			}
			file, ok := parseUploadName(e.Name())
			if !ok || !e.Type().IsRegular() {
				s.result.Unknown++
				continue
			}
			if err := s.expire(dir, file); err != nil {
				s.fail(err)
			}
		}
		switch {
		case err == nil:
		case isEOF(err):
			return nil
		default:
			return err
		}
	}
	return nil
}

// uploadFile is a file of a staging directory that is of an upload.
type uploadFile struct {
	name string
	// upload is `<vfolder id>.<upload id>`.
	upload string
	suffix string
	// temp is set for an info file that is being written.
	temp bool
}

func parseUploadName(name string) (uploadFile, bool) {
	rest, temp := strings.CutPrefix(name, TempPrefix)
	suffix := path.Ext(rest)
	if suffix != infoSuffix && (suffix != dataSuffix || temp) {
		return uploadFile{}, false
	}
	upload := strings.TrimSuffix(rest, suffix)
	vfolder, id, ok := strings.Cut(upload, ".")
	if u, err := uuid.Parse(vfolder); !ok || err != nil || u.String() != vfolder || !validUploadID(id) {
		return uploadFile{}, false
	}
	return uploadFile{name: name, upload: upload, suffix: suffix, temp: temp}, true
}

// expire deletes the upload of f when it is past the retention period. The data file stands for
// the upload, then the info file, then the temporary one.
func (s *sweeping) expire(dir *os.File, f uploadFile) error {
	var before []string
	switch {
	case f.temp:
		before = []string{f.upload + dataSuffix, f.upload + infoSuffix}
	case f.suffix == infoSuffix:
		before = []string{f.upload + dataSuffix}
	}
	for _, other := range before {
		if _, err := statAt(dir, other); !isNotExist(err) {
			return err
		}
	}
	st, err := statAt(dir, f.name)
	switch {
	case isNotExist(err):
		return nil
	case err != nil:
		return err
	case !s.expired(st):
		return nil
	case f.suffix == dataSuffix:
		return s.removeData(dir, f.upload)
	}
	return s.removeUpload(dir, f.upload)
}

// removeData deletes an upload with a data file, holding its lock. One that another process holds,
// or that got bytes before the lock was taken, stays.
func (s *sweeping) removeData(dir *os.File, upload string) error {
	if s.beforeLock != nil {
		s.beforeLock(upload)
	}
	f, busy, err := lockFile(dir, upload+dataSuffix)
	if isPermission(err) {
		return s.removeUnopened(dir, upload, err)
	}
	if err != nil || busy || f == nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	if !s.expired(st) {
		return nil
	}
	return s.removeUpload(dir, upload)
}

// removeUnopened deletes an expired upload whose data file the worker may not open, without its
// lock: one left with mode 0600 by a creation that was cut short, or 0 by a damaged upload. An
// upload that is being received has the mode 0664, which the data group opens (createFile), so a
// file its group can read and write stays and openErr is the failure.
func (s *sweeping) removeUnopened(dir *os.File, upload string, openErr error) error {
	st, err := statAt(dir, upload+dataSuffix)
	switch {
	case isNotExist(err):
		return nil
	case err != nil:
		return err
	case os.FileMode(st.Mode)&groupRW == groupRW:
		return openErr
	}
	return s.removeUpload(dir, upload)
}

func (s *sweeping) removeUpload(dir *os.File, upload string) error {
	if err := removeUploadFiles(dir, upload, unlinkAt); err != nil {
		return err
	}
	s.result.Removed++
	return nil
}

// purgeUploads deletes every file of the staging directory that is of the vfolder at folder, locked
// or not: a request that still writes into one cannot publish it, and a creation that makes files
// after this finds the vfolder gone and removes them (Uploads.create). The data files go last, so an
// upload whose info file stays does not look complete.
func (v *VFS) purgeUploads(ctx context.Context, folder string) error {
	scope, vfolder := path.Split(folder)
	dir, err := openStagingDir(v.root.Name(), strings.TrimSuffix(scope, "/"))
	if err != nil {
		return internalFailure("open the staging directory of "+scope, err)
	}
	if dir == nil {
		return nil
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return internalFailure("read the staging directory of "+scope, err)
	}
	var names, data []string
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.IsDir() || !strings.HasPrefix(strings.TrimPrefix(name, TempPrefix), vfolder+"."):
		case strings.HasSuffix(name, dataSuffix):
			data = append(data, name)
		default:
			names = append(names, name)
		}
	}
	for _, name := range slices.Concat(names, data) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := unlinkAt(dir, name); err != nil && !isNotExist(err) {
			return internalFailure("remove "+scope+StagingDir+"/"+name, err)
		}
	}
	return nil
}
