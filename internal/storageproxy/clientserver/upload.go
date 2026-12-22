package clientserver

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/api/storageproxy/clientfiles/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// The keys of Upload-Metadata the server reads.
const (
	metadataPath      = "path"
	metadataOverwrite = "overwrite"
	// maxMetadataBytes holds a path of MaxPathPrefixBytes in base64 and a few other keys.
	maxMetadataBytes = 2 * vfolder.MaxPathPrefixBytes
)

func invalidUpload(msg string) error {
	return errcode.NewSystem(volume.UploadErrorDomain, errcode.Create, errcode.InvalidInput).WithMsg(msg)
}

// parseMetadata reads the target of Upload-Metadata: comma separated `key base64` pairs, the
// value left out for an empty one.
func parseMetadata(header string) (volume.UploadInfo, error) {
	info := volume.UploadInfo{Metadata: header}
	if len(header) > maxMetadataBytes {
		return info, invalidUpload("Upload-Metadata is too long")
	}
	values := map[string]string{}
	for pair := range strings.SplitSeq(header, ",") {
		key, encoded, _ := strings.Cut(strings.TrimSpace(pair), " ")
		if key == "" {
			return info, invalidUpload("Upload-Metadata is comma separated `key base64` pairs")
		}
		if _, seen := values[key]; seen {
			return info, invalidUpload("Upload-Metadata has a key twice")
		}
		value, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return info, invalidUpload("a value of Upload-Metadata is not base64")
		}
		values[key] = string(value)
	}
	switch values[metadataOverwrite] {
	case "", "false":
	case "true":
		info.Overwrite = true
	default:
		return info, invalidUpload("overwrite of Upload-Metadata is true or false")
	}
	path, ok := values[metadataPath]
	// The info file is JSON, which would rename a path that is not UTF-8.
	if ok && !utf8.ValidString(path) {
		return info, invalidUpload("path of Upload-Metadata is not UTF-8")
	}
	if !ok {
		return info, invalidUpload("Upload-Metadata needs the key path, the target of the file")
	}
	info.Path = path
	return info, nil
}

// vfolderUploads are the open uploads of the vfolder of a token. Close uploads.
type vfolderUploads struct {
	uploads *volume.Uploads
	claims  vfolder.FileTokenClaims
	// info is the upload a request names. It is zero for a creation.
	info volume.UploadInfo
}

// uploads checks that the token allows the upload of every path, then opens the uploads of its
// vfolder.
func (h *Handler) uploads(ctx context.Context, paths ...string) (vfolderUploads, error) {
	g, err := h.grant(ctx, vfolder.FileUpload, paths...)
	if err != nil {
		return vfolderUploads{}, err
	}
	u, err := volume.OpenUploads(g.spec, &h.locks)
	return vfolderUploads{uploads: u, claims: g.claims}, err
}

// upload opens the upload id of the user of the token. The upload of another user or of another
// vfolder is not found, and one whose target is outside the path prefix is forbidden.
func (h *Handler) upload(ctx context.Context, id string) (vfolderUploads, error) {
	v, err := h.uploads(ctx)
	if err != nil {
		return vfolderUploads{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = v.uploads.Close()
		}
	}()
	if v.info, err = v.uploads.Info(id); err != nil {
		return vfolderUploads{}, err
	}
	if v.info.User != v.claims.Sub {
		return vfolderUploads{}, errcode.NewSystem(volume.UploadErrorDomain, errcode.Read, errcode.NotFound).WithMsg("no upload of this id")
	}
	if !v.claims.Covers(v.info.Path) {
		return vfolderUploads{}, forbidden("the path is outside the path prefix of the token")
	}
	keep = true
	return v, nil
}

// UploadOptions answers the tus discovery.
func (h *Handler) UploadOptions(context.Context, gen.UploadOptionsRequestObject) (gen.UploadOptionsResponseObject, error) {
	version, extensions := tusVersion, tusExtensions
	headers := gen.UploadOptions204ResponseHeaders{TusVersion: &version, TusExtension: &extensions}
	if h.maxUpload > 0 {
		headers.TusMaxSize = &h.maxUpload
	}
	return gen.UploadOptions204Response{Headers: headers}, nil
}

// tooLarge is the 413 of an upload, a status no errcode kind has.
type tooLarge struct {
	req *http.Request
	msg string
}

func (t tooLarge) write(w http.ResponseWriter) error {
	writeStatus(w, t.req, http.StatusRequestEntityTooLarge, errcode.NewSystem(volume.UploadErrorDomain, errcode.Update, errcode.InvalidInput).WithMsg(t.msg))
	return nil
}

// VisitCreateUploadResponse writes the 413 of a creation.
func (t tooLarge) VisitCreateUploadResponse(w http.ResponseWriter) error { return t.write(w) }

// VisitAppendUploadResponse writes the 413 of an append.
func (t tooLarge) VisitAppendUploadResponse(w http.ResponseWriter) error { return t.write(w) }

func requestOf(ctx context.Context) (*http.Request, error) {
	req, ok := ctx.Value(requestKey{}).(*http.Request)
	if !ok {
		return nil, errcode.NewSystem(volume.UploadErrorDomain, errcode.Read, errcode.Internal)
	}
	return req, nil
}

// CreateUpload creates an upload.
func (h *Handler) CreateUpload(ctx context.Context, r gen.CreateUploadRequestObject) (gen.CreateUploadResponseObject, error) {
	req, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	p := r.Params
	switch {
	case p.UploadDeferLength != nil:
		return nil, invalidUpload("Upload-Defer-Length is not supported")
	case p.UploadLength == nil || *p.UploadLength < 0:
		return nil, invalidUpload("Upload-Length is required and is not negative")
	case p.UploadMetadata == nil:
		return nil, invalidUpload("Upload-Metadata needs the key path, the target of the file")
	case h.maxUpload > 0 && *p.UploadLength > h.maxUpload:
		return tooLarge{req: req, msg: "the file is larger than Tus-Max-Size"}, nil
	}
	info, err := parseMetadata(*p.UploadMetadata)
	if err != nil {
		return nil, err
	}
	v, err := h.uploads(ctx, info.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = v.uploads.Close() }()
	info.Length, info.User = *p.UploadLength, v.claims.Sub
	id, err := v.uploads.Create(info)
	if err != nil {
		return nil, err
	}
	// Relative to /v1/uploads, so a proxy that serves the API below a path keeps it.
	location, offset := "uploads/"+id, int64(0)
	return gen.CreateUpload201Response{Headers: gen.CreateUpload201ResponseHeaders{Location: &location, UploadOffset: &offset}}, nil
}

// GetUpload reports the received bytes of an upload.
func (h *Handler) GetUpload(ctx context.Context, r gen.GetUploadRequestObject) (gen.GetUploadResponseObject, error) {
	v, err := h.upload(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = v.uploads.Close() }()
	offset, err := v.uploads.Offset(r.Id, v.info)
	if err != nil {
		return nil, err
	}
	noStore := "no-store"
	return gen.GetUpload200Response{Headers: gen.GetUpload200ResponseHeaders{
		CacheControl: &noStore, UploadOffset: &offset, UploadLength: &v.info.Length, UploadMetadata: &v.info.Metadata,
	}}, nil
}

// AppendUpload appends to an upload.
func (h *Handler) AppendUpload(ctx context.Context, r gen.AppendUploadRequestObject) (gen.AppendUploadResponseObject, error) {
	req, err := requestOf(ctx)
	if err != nil {
		return nil, err
	}
	if r.Params.UploadOffset < 0 {
		return nil, invalidUpload("Upload-Offset is not negative")
	}
	v, err := h.upload(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = v.uploads.Close() }()
	offset, over, err := v.uploads.Append(r.Id, volume.Chunk{Offset: r.Params.UploadOffset, Body: r.Body, Size: req.ContentLength})
	if err != nil {
		return nil, err
	}
	if over {
		return tooLarge{req: req, msg: "the body is longer than the rest of Upload-Length"}, nil
	}
	return gen.AppendUpload204Response{Headers: gen.AppendUpload204ResponseHeaders{UploadOffset: &offset}}, nil
}

// TerminateUpload ends an upload.
func (h *Handler) TerminateUpload(ctx context.Context, r gen.TerminateUploadRequestObject) (gen.TerminateUploadResponseObject, error) {
	v, err := h.upload(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = v.uploads.Close() }()
	if err := v.uploads.Terminate(r.Id); err != nil {
		return nil, err
	}
	return gen.TerminateUpload204Response{}, nil
}
