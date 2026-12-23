package vfolderservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

const (
	defaultMaxReadBytes = 1 << 20
	defaultReadTimeout  = 10 * time.Second
	// defaultReadTokenTTL covers the difference of the clocks of the two servers.
	defaultReadTokenTTL = time.Minute
	// maxProblemBytes is the most of an error response the reader reads.
	maxProblemBytes = 4 << 10
)

// ReaderOptions are the limits of the file reads of the server.
type ReaderOptions struct {
	// MaxBytes is the largest file read. Zero means 1 MiB.
	MaxBytes int64
	// Timeout limits one read. Zero means 10s.
	Timeout time.Duration
	// TokenTTL is the lifetime of the token of one read. Zero means 1m.
	TokenTTL time.Duration
}

// ReaderDeps are the objects the Reader calls.
type ReaderDeps struct {
	// Proxies is the registry of the Storage Proxies. Nil serves no volume.
	Proxies *Registry
	// Now is the clock. Nil is time.Now.
	Now func() time.Time
}

// Reader reads one file of a vfolder for the server itself from the client api of the Storage
// Proxy. Build it with NewReader. The caller decides the permission.
type Reader struct {
	proxies *Registry
	now     func() time.Time
	opts    ReaderOptions
	client  *http.Client
}

// NewReader returns the Reader.
func NewReader(d ReaderDeps, o ReaderOptions) (*Reader, error) {
	if o.MaxBytes < 0 || o.Timeout < 0 || o.TokenTTL < 0 {
		return nil, errors.New("vfolder file reader: the limits must not be negative")
	}
	if o.MaxBytes == 0 {
		o.MaxBytes = defaultMaxReadBytes
	}
	if o.Timeout == 0 {
		o.Timeout = defaultReadTimeout
	}
	if o.TokenTTL == 0 {
		o.TokenTTL = defaultReadTokenTTL
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	// A redirect is not followed, so the token goes to the configured address only.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Reader{proxies: d.Proxies, now: now, opts: o, client: client}, nil
}

// ReadFile reads the file at path, relative to the vfolder root, with a token that reads that path
// only. The error is a Storage Proxy that cannot serve the request: none serves the volume, it
// cannot be reached, it does not answer in time or it answers no file state. It holds no token.
// The download-file storage policy is not checked: the file is not given to the user, and the same
// READ lets the folder be mounted into a replica.
func (r *Reader) ReadFile(ctx context.Context, folder vfolder.Folder, path string) (vfolder.FileContent, error) {
	var none vfolder.FileContent
	// The root would let the token read every file of the vfolder.
	if !vfolder.ValidFilePath(path) || path == vfolder.RootPath {
		return vfolder.FileContent{State: vfolder.FileRefused, Reason: "the path is not a file inside the vfolder"}, nil
	}
	p, ok := r.proxies.of(folder.VolumeName)
	if !ok {
		return none, fmt.Errorf("no storage proxy serves the volume %s", folder.VolumeName)
	}
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errors.New("no acting user")
	}
	now := r.now().Truncate(time.Second)
	token, err := vfolder.SignFileToken(p.activeKID, p.keys[p.activeKID], vfolder.FileTokenClaims{
		Aud: p.name, Sub: user.ID.String(), Iat: now.Unix(), Exp: now.Add(r.opts.TokenTTL).Unix(),
		VFolderID: folder.VFolderID.String(), QuotaScopeID: folder.QuotaScopeID, Volume: folder.VolumeName,
		Operations: []vfolder.FileOperation{vfolder.FileDownload}, PathPrefix: path, ReadOnly: true,
		RelativePath: folder.RelativePath,
	})
	if err != nil {
		return none, errors.New("the file token could not be signed")
	}
	address, err := url.Parse(p.clientAPI)
	if err != nil {
		return none, fmt.Errorf("the address of the storage proxy %s: %w", p.name, err)
	}
	address = address.JoinPath("v1", "files", "content")
	address.RawQuery = url.Values{"path": {path}}.Encode()
	ctx, cancel := context.WithTimeout(ctx, r.opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return none, fmt.Errorf("make the file read: %w", err)
	}
	// The token goes in the header, so no address of a log or an error holds it.
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := r.client.Do(req)
	if err != nil {
		return none, fmt.Errorf("read a file from the storage proxy %s: %w", p.name, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return r.refusal(p.name, res)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, r.opts.MaxBytes+1))
	if err != nil {
		return none, fmt.Errorf("read a file from the storage proxy %s: %w", p.name, err)
	}
	if int64(len(data)) > r.opts.MaxBytes {
		return vfolder.FileContent{State: vfolder.FileTooLarge, Reason: fmt.Sprintf("the file is over %d bytes", r.opts.MaxBytes)}, nil
	}
	return vfolder.FileContent{State: vfolder.FileRead, Data: data}, nil
}

// refusal is the state an answer other than the file gives.
func (r *Reader) refusal(proxy string, res *http.Response) (vfolder.FileContent, error) {
	var body struct {
		Msg string `json:"msg"`
	}
	// A body that is no problem leaves the message empty.
	_ = json.NewDecoder(io.LimitReader(res.Body, maxProblemBytes)).Decode(&body)
	switch res.StatusCode {
	case http.StatusBadRequest, http.StatusForbidden:
		return vfolder.FileContent{State: vfolder.FileRefused, Reason: body.Msg}, nil
	case http.StatusNotFound:
		if body.Msg == vfolder.PathMissingMessage {
			return vfolder.FileContent{State: vfolder.FileMissing, Reason: body.Msg}, nil
		}
	}
	return vfolder.FileContent{}, fmt.Errorf("the storage proxy %s answered %d to a file read", proxy, res.StatusCode)
}
