package clientserver

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/lablup/backend.ai/internal/api/storageproxy/clientfiles/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// archiveRoute is the pattern of the route that downloads a zip. Like downloadRoute it takes the
// token in the query and has an idle write deadline.
const archiveRoute = http.MethodGet + " /v1/archives"

const (
	// rootArchiveName is the name of the zip of several paths or of the root.
	rootArchiveName = "archive"
	archiveSuffix   = ".zip"
	copyBufferBytes = 32 * 1024
	// entryIndexBytes is what an entry is counted as in the central directory besides its name.
	entryIndexBytes = 256
	// escapedBackslash replaces `\` in a name: an unzip of Windows reads it as a separator, so that
	// `..\` would leave the folder.
	escapedBackslash = "%5C"
	// The permissions of the entries: not those of the files, which hold the data group.
	entryFileMode = 0o644
	entryDirMode  = 0o755
)

// DownloadArchive returns a zip of files and directories.
func (h *Handler) DownloadArchive(ctx context.Context, r gen.DownloadArchiveRequestObject) (gen.DownloadArchiveResponseObject, error) {
	req, ok := ctx.Value(requestKey{}).(*http.Request)
	if !ok {
		return nil, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.Internal)
	}
	paths := r.Params.Path
	if len(paths) == 0 || len(paths) > h.archivePaths {
		return nil, invalidSelection(fmt.Sprintf("an archive takes 1 to %d paths", h.archivePaths))
	}
	tree, err := h.open(ctx, vfolder.FileDownload, paths...)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = tree.Close()
		}
	}()
	if err := checkOverlap(paths); err != nil {
		return nil, err
	}
	for _, p := range paths {
		if err := tree.CheckSelection(p); err != nil {
			return nil, err
		}
	}
	keep = true
	return archive{req: req, tree: tree, paths: paths, maxEntries: h.archiveEntries, maxIndex: h.archiveIndex}, nil
}

func invalidSelection(msg string) error {
	return errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.InvalidInput).WithMsg(msg)
}

// checkOverlap refuses two paths whose entries would share a name at the top of the archive, and a
// path inside another. The paths pass vfolder.ValidFilePath.
func checkOverlap(paths []string) error {
	selected := make(map[string]bool, len(paths))
	names := make(map[string]bool, len(paths))
	for _, p := range paths {
		name := path.Base(p)
		if names[name] {
			return invalidSelection("two paths have the name " + name)
		}
		names[name], selected[p] = true, true
	}
	for _, p := range paths {
		if p != vfolder.RootPath && selected[vfolder.RootPath] {
			return invalidSelection("a path is inside another")
		}
		for dir := path.Dir(p); dir != vfolder.RootPath; dir = path.Dir(dir) {
			if selected[dir] {
				return invalidSelection("a path is inside another")
			}
		}
	}
	return nil
}

// archive is the response of a zip, written while the files are read.
type archive struct {
	req        *http.Request
	tree       *volume.Tree
	paths      []string
	maxEntries int
	maxIndex   int
}

// VisitDownloadArchiveResponse writes the zip and closes the tree. A failure after the response
// started aborts the connection, so the response has no end and the client does not take the zip
// for a complete one.
func (a archive) VisitDownloadArchiveResponse(w http.ResponseWriter) error {
	defer func() { _ = a.tree.Close() }()
	name := rootArchiveName
	if len(a.paths) == 1 && a.paths[0] != vfolder.RootPath {
		name = path.Base(a.paths[0])
	}
	out := w.Header()
	out.Set("Content-Type", "application/zip")
	// The token may be in the URL, and the content is of one holder of a token.
	out.Set("Cache-Control", "no-store")
	out.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + archiveSuffix}))
	out.Set("Accept-Ranges", "none")
	w.WriteHeader(http.StatusOK)
	if a.req.Method == http.MethodHead {
		return nil
	}
	ctx := a.req.Context()
	if err := a.write(ctx, w); err != nil {
		requestID, _ := requestctx.RequestIDFrom(ctx)
		slog.WarnContext(ctx, "archive cut", "error", err, "request_id", requestID)
		panic(http.ErrAbortHandler)
	}
	return nil
}

// write writes the zip of the paths. The end of the zip, its central directory, is written only
// when every entry was.
func (a archive) write(ctx context.Context, w http.ResponseWriter) (err error) {
	out := zip.NewWriter(w)
	complete := false
	defer func() {
		if complete {
			err = out.Close()
		}
	}()
	z := &zipper{
		ctx: ctx, zip: out, buf: make([]byte, copyBufferBytes),
		entries: len(a.paths), maxEntries: a.maxEntries, maxIndex: a.maxIndex,
	}
	// An empty write starts the idle deadline again while the walk reads and writes nothing.
	step := func() { _, _ = w.Write(nil) }
	for _, p := range a.paths {
		if err := a.tree.Walk(ctx, volume.WalkInput{Path: p, Visit: z.add, Read: z.count, Step: step}); err != nil {
			return err
		}
	}
	complete = true
	return nil
}

// zipper adds the entries of a walk to a zip. The entries are stored, not compressed.
type zipper struct {
	ctx context.Context
	zip *zip.Writer
	buf []byte
	// entries counts the paths and the names read, which the walk keeps until it takes them, and
	// index the central directory, which the zip keeps until its end. maxEntries and maxIndex bound
	// the memory.
	entries    int
	maxEntries int
	index      int
	maxIndex   int
}

// count adds the names read from a directory.
func (z *zipper) count(names int) error {
	if z.entries += names; z.entries > z.maxEntries {
		return fmt.Errorf("more than %d entries", z.maxEntries)
	}
	return nil
}

func (z *zipper) add(e volume.WalkEntry) error {
	name := strings.ReplaceAll(e.Name, `\`, escapedBackslash)
	if e.Dir {
		name += "/"
	}
	if len(name) > vfolder.MaxPathPrefixBytes {
		return fmt.Errorf("%q: the name of the entry is longer than %d bytes", e.Name, vfolder.MaxPathPrefixBytes)
	}
	if z.index += len(name) + entryIndexBytes; z.index > z.maxIndex {
		return fmt.Errorf("%q: the central directory is more than %d bytes", e.Name, z.maxIndex)
	}
	header := &zip.FileHeader{Name: name, Method: zip.Store, Modified: e.ModTime}
	mode := fs.FileMode(entryFileMode)
	if e.Dir {
		mode = fs.ModeDir | entryDirMode
	}
	// SetMode marks the entry as made on Unix. Without it an unzip reads the name in the code page of
	// DOS, also with the UTF-8 flag, as that of macOS does.
	header.SetMode(mode)
	out, err := z.zip.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("%q: %w", e.Name, err)
	}
	if e.File == nil {
		return nil
	}
	// The size at the open bounds a file that grows while it is read. The zip records the size and
	// the CRC of what was read.
	content := io.LimitReader(stoppable{ctx: z.ctx, ReadSeeker: e.File}, e.File.Size)
	if _, err := io.CopyBuffer(out, content, z.buf); err != nil {
		return fmt.Errorf("%q: %w", e.Name, err)
	}
	return nil
}
