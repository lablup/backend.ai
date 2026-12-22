package clientserver

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/lablup/backend.ai/internal/api/storageproxy/clientfiles/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// downloadRoute is the pattern of the route that downloads a file. It alone takes the token in the
// query and has an idle write deadline.
const downloadRoute = http.MethodGet + " /v1/files/content"

// tokenQuery is the query parameter of the file token.
const tokenQuery = "token"

type requestKey struct{}

// DownloadFile returns the content of a regular file.
func (h *Handler) DownloadFile(ctx context.Context, r gen.DownloadFileRequestObject) (gen.DownloadFileResponseObject, error) {
	req, ok := ctx.Value(requestKey{}).(*http.Request)
	if !ok {
		return nil, errcode.NewSystem(volume.FileErrorDomain, errcode.Read, errcode.Internal)
	}
	tree, err := h.open(ctx, vfolder.FileDownload, r.Params.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tree.Close() }()
	file, err := tree.OpenFile(r.Params.Path)
	if err != nil {
		return nil, err
	}
	return download{req: req, file: file, name: path.Base(r.Params.Path)}, nil
}

// download is the response of a file. It serves the Range, If-Range and the other conditional
// headers of the request with http.ServeContent.
type download struct {
	req  *http.Request
	file volume.OpenedFile
	name string
}

// VisitDownloadFileResponse writes the file and closes it.
func (d download) VisitDownloadFileResponse(w http.ResponseWriter) error {
	defer func() { _ = d.file.Close() }()
	req := d.req
	// One range only: a request of several gets the whole file.
	if strings.Contains(req.Header.Get("Range"), ",") {
		req = req.Clone(req.Context())
		req.Header.Del("Range")
	}
	out := w.Header()
	out.Set("Content-Type", "application/octet-stream")
	// The token may be in the URL, and the content is of one holder of a token.
	out.Set("Cache-Control", "no-store")
	out.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": d.name}))
	out.Set("ETag", fmt.Sprintf(`"%x-%x-%x"`, d.file.Inode, d.file.Size, d.file.ModTime.UnixNano()))
	http.ServeContent(w, req, "", d.file.ModTime, stoppable{ctx: req.Context(), ReadSeeker: d.file})
	return nil
}

// stoppable ends the reading of a file when the context of its request ends, so a transfer does
// not outlast the shutdown of the server.
type stoppable struct {
	ctx context.Context
	io.ReadSeeker
}

// Read reads unless the context has ended.
func (s stoppable) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.ReadSeeker.Read(p)
}
