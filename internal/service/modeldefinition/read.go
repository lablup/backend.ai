package modeldefinitionservice

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// maxReason is the most bytes of a parse error a message repeats, so it never holds the file.
const maxReason = 200

// Files reads one file of a vfolder. The error is a Storage Proxy that cannot serve the request.
type Files interface {
	ReadFile(ctx context.Context, folder vfolder.Folder, path string) (vfolder.FileContent, error)
}

// Reader reads the model definition file of a model folder. Build it with NewReader.
type Reader struct {
	files Files
}

// NewReader returns the Reader.
func NewReader(files Files) (*Reader, error) {
	if files == nil {
		return nil, errors.New("model definition reader: files is required")
	}
	return &Reader{files: files}, nil
}

// Read reads the first model definition file of the folder (deployment.ModelFolder.Candidates)
// for a new revision of the request operation op, which its errors name. Its failure is in the result: invalid input for a file that is missing though named, refused,
// too large or not valid, and unavailable for a Storage Proxy that cannot serve the read. Call it
// with no transaction open.
func (r *Reader) Read(ctx context.Context, op errcode.Operation, folder deployment.ModelFolder) deployment.ModelFile {
	out, _ := r.read(ctx, op, folder)
	return out
}

// read is Read that also reports a Storage Proxy that cannot serve the read.
func (r *Reader) read(ctx context.Context, op errcode.Operation, folder deployment.ModelFolder) (deployment.ModelFile, bool) {
	out := deployment.ModelFile{Asked: true}
	fail := fileError{op: op}
	named := folder.DefinitionPath != ""
	// A folder that cannot be read has no file a Storage Proxy serves.
	if folder.VolumeName == "" {
		out.Unreadable = folder.Unreadable
		if out.Unreadable == "" {
			out.Unreadable = "the model folder cannot be read"
		}
		if named {
			out.Err = fail.invalid(out.Absence())
		}
		return out, false
	}
	at := vfolder.Folder{
		VolumeName: folder.VolumeName, QuotaScopeID: folder.QuotaScopeID,
		VFolderID: folder.VFolderID, RelativePath: folder.RelativePath,
	}
	var refused string
	for _, path := range folder.Candidates() {
		content, err := r.files.ReadFile(ctx, at, path)
		if err != nil {
			out.Err = fail.unavailable(ctx, err.Error())
			return out, true
		}
		switch content.State {
		case vfolder.FileRead:
			definition, ok, err := Parse(path, content.Data)
			if err != nil {
				out.Err = fail.invalid("the model definition file " + path + ": " + short(err.Error()))
				return out, false
			}
			if ok {
				out.Definition = definition
				return out, false
			}
		case vfolder.FileMissing:
		case vfolder.FileRefused, vfolder.FileTooLarge:
			refused = "the model definition file " + path + ": " + content.Reason
		case vfolder.FileUnavailable, vfolder.FileTimedOut:
			out.Err = fail.unavailable(ctx, content.Reason)
			return out, true
		}
	}
	switch {
	case refused != "":
		out.Err = fail.invalid(refused)
	case named:
		out.Err = fail.invalid("the model definition file " + folder.Candidates()[0] + " does not exist or is empty")
	}
	return out, false
}

func short(reason string) string {
	if len(reason) <= maxReason {
		return reason
	}
	return strings.ToValidUTF8(reason[:maxReason], "") + "..."
}

// fileError makes the errors of one read.
type fileError struct{ op errcode.Operation }

func (e fileError) invalid(msg string) error {
	return errcode.NewEntity(deployment.Type(), e.op, errcode.InvalidInput).WithMsg(msg)
}

func (e fileError) unavailable(ctx context.Context, reason string) error {
	slog.WarnContext(ctx, "a model definition file could not be read from the Storage Proxy", "reason", reason)
	return errcode.NewEntity(deployment.Type(), e.op, errcode.Unavailable).
		WithMsg("the model definition file cannot be read now")
}
