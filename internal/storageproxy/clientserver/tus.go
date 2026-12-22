package clientserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// The parts of tus 1.0 the server speaks (https://tus.io/protocols/resumable-upload).
const (
	tusVersion     = "1.0.0"
	tusExtensions  = "creation,termination"
	tusContentType = "application/offset+octet-stream"
	uploadsPath    = "/v1/uploads"
	// uploadOptionsRoute is the tus discovery, which takes no token.
	uploadOptionsRoute = http.MethodOptions + " " + uploadsPath

	methodOverrideHeader = "X-HTTP-Method-Override"
	tusResumableHeader   = "Tus-Resumable"
	tusVersionHeader     = "Tus-Version"
)

const (
	corsMethods        = "GET, POST, DELETE, PATCH, HEAD"
	corsRequestHeaders = "Authorization, Content-Type, If-Range, Range, Tus-Resumable, Upload-Length, Upload-Offset, Upload-Metadata, Upload-Defer-Length, X-HTTP-Method-Override"
	tusExposedHeaders  = "Location, Tus-Resumable, Tus-Version, Tus-Extension, Tus-Max-Size, Upload-Offset, Upload-Length, Upload-Metadata"
)

func isUploadPath(p string) bool { return p == uploadsPath || strings.HasPrefix(p, uploadsPath+"/") }

func isAppend(r *http.Request) bool { return r.Method == http.MethodPatch && isUploadPath(r.URL.Path) }

// methodOverride gives a POST of an upload URL the method of X-HTTP-Method-Override, as tus has
// it for a client that cannot send PATCH or DELETE. It comes before anything that routes.
func methodOverride(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.Header.Get(methodOverrideHeader)
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, uploadsPath+"/") &&
			slices.Contains([]string{http.MethodPatch, http.MethodHead, http.MethodDelete}, method) {
			r = r.Clone(r.Context())
			r.Method = method
		}
		next.ServeHTTP(w, r)
	})
}

// tus applies the rules of tus that hold before a request is routed: the version, the content type
// of an append and the empty body of a creation. The body of an append has an idle read deadline
// in place of the one of the whole request.
func (h *Handler) tus(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isUploadPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set(tusResumableHeader, tusVersion)
		refuse := func(status int, msg string) {
			writeStatus(w, r, status, errcode.NewSystem(volume.UploadErrorDomain, errcode.Read, errcode.InvalidInput).WithMsg(msg))
		}
		switch {
		case r.Method == http.MethodOptions:
		case r.Header.Get(tusResumableHeader) != tusVersion:
			w.Header().Set(tusVersionHeader, tusVersion)
			refuse(http.StatusPreconditionFailed, "Tus-Resumable must be "+tusVersion)
			return
		case r.Method == http.MethodPost && r.ContentLength != 0:
			refuse(http.StatusBadRequest, "the creation of an upload has no body")
			return
		case r.Method == http.MethodPatch:
			if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != tusContentType {
				refuse(http.StatusUnsupportedMediaType, "Content-Type must be "+tusContentType)
				return
			}
			body := &idleBody{rc: r.Body, conn: http.NewResponseController(w), ctx: r.Context(), timeout: h.idleTimeout}
			defer body.expireWithContext()()
			r = r.Clone(r.Context())
			r.Body = body
		}
		next.ServeHTTP(w, r)
	})
}

// responseError writes the error a handler returned: 423 for a held upload, which a tus client
// tries again at the same URL, where a 409 of HEAD would make it upload anew.
func responseError(w http.ResponseWriter, r *http.Request, err error) {
	if volume.IsUploadLocked(err) {
		writeStatus(w, r, http.StatusLocked, errcode.NewSystem(volume.UploadErrorDomain, errcode.Update, errcode.Conflict).
			WithMsg("upload_locked: another request holds the upload").Wrap(err))
		return
	}
	problem.ResponseError(w, r, err)
}

// writeStatus writes err as a problem with a status no errcode kind has.
func writeStatus(w http.ResponseWriter, r *http.Request, status int, err *errcode.Error) {
	_, body := problem.Of(err)
	body.Title = http.StatusText(status)
	problem.Log(r.Context(), problem.Failure{Status: status, Code: body.ErrorCode, Err: err, Attrs: []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path)}})
	w.Header().Set("Content-Type", problem.ContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// idleBody is the body of an append. Every read starts the read deadline again, so a transfer lasts
// as long as the client keeps sending. The end of the context of the request, as when the server
// stops, fails the read that is waiting.
type idleBody struct {
	// rc is not embedded: the request validator walks the exported fields of a request.
	rc      io.ReadCloser
	conn    *http.ResponseController
	ctx     context.Context
	timeout time.Duration
}

// Read reads within the idle deadline. A writer of no connection, as in a test, has no deadline.
func (b *idleBody) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	_ = b.conn.SetReadDeadline(time.Now().Add(b.timeout))
	// The context may have ended since the check, and its expiry been overwritten.
	if b.ctx.Err() != nil {
		b.expire()
	}
	n, err := b.rc.Read(p)
	if err == io.EOF {
		// What follows the body has no deadline. A failed read keeps it, which bounds what the
		// server drains.
		_ = b.conn.SetReadDeadline(time.Time{})
	}
	return n, err
}

// Close closes the body.
func (b *idleBody) Close() error { return b.rc.Close() }

func (b *idleBody) expire() { _ = b.conn.SetReadDeadline(time.Now()) }

// expireWithContext expires the read when the context of the request ends. The result releases
// that, and returns after an expiry that has started.
func (b *idleBody) expireWithContext() (release func()) {
	done := make(chan struct{})
	stop := context.AfterFunc(b.ctx, func() {
		defer close(done)
		b.expire()
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}
