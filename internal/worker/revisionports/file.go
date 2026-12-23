package revisionportsjob

import (
	"bytes"
	"context"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
)

// failure is a revision whose file cannot fill it: how many times it was tried and when it is
// tried again.
type failure struct {
	count int
	next  time.Time
	// slow is set for a read that timed out; the revision is read after all the others.
	slow bool
	// reported is set once the revision is counted as one its file cannot fill.
	reported bool
	// seen is set by the pass that found the revision still with no port.
	seen bool
}

// filePass is what one pass keeps about the files it reads.
type filePass struct {
	left      int
	exhausted bool
	last      deployment.RevisionID
	// down holds the volumes whose Storage Proxy did not answer; they are left to the next pass.
	down map[string]bool
	// earlier holds the revisions before the resume point, read after the others.
	earlier []deployment.PortlessRevision
	// slow holds the revisions whose read timed out before, read last.
	slow []deployment.PortlessRevision
	// failed and unavailable are the numbers of revisions the pass reports.
	failed, unavailable int
}

func newFilePass(reads int) *filePass {
	return &filePass{left: reads, down: map[string]bool{}}
}

func (p *filePass) report(ctx context.Context) {
	if p.failed > 0 {
		slog.WarnContext(ctx, "model revisions have no model definition file that gives their ports", "count", p.failed)
	}
	if p.unavailable > 0 || len(p.down) > 0 {
		slog.WarnContext(ctx, "model definition files could not be read; they are read again", "revisions", p.unavailable, "volumes", len(p.down))
	}
}

// visit reads the file of a revision in its turn: at once after the resume point, after the
// others before it, and last when its read timed out before. A revision whose folder cannot be
// asked for is counted and left.
func (j *Job) visit(ctx context.Context, p *filePass, r deployment.PortlessRevision) error {
	f, failed := j.failed[r.ID]
	if failed {
		f.seen = true
		j.failed[r.ID] = f
	}
	if reason := j.unreadable(r); reason != "" {
		p.unavailable++
		slog.DebugContext(ctx, "the model definition file of a revision cannot be asked for", "revision", r.ID.UUID(), "reason", reason)
		return nil
	}
	if failed && j.clock.Now().Before(f.next) {
		return nil
	}
	if f.slow {
		if len(p.slow) < j.opts.FileReads {
			p.slow = append(p.slow, r)
		}
		return nil
	}
	id, resume := r.ID.UUID(), j.resume.UUID()
	if bytes.Compare(id[:], resume[:]) <= 0 && j.resume != (deployment.RevisionID{}) {
		if len(p.earlier) < j.opts.FileReads {
			p.earlier = append(p.earlier, r)
		}
		return nil
	}
	return j.fillFromFile(ctx, p, r)
}

// unreadable says why the file of the revision cannot be asked for; empty when it can.
func (j *Job) unreadable(r deployment.PortlessRevision) string {
	switch volume := r.Folder.VolumeName; {
	case volume == "":
		return "the model vfolder is gone or not ready"
	case j.files == nil:
		return "no Storage Proxy is configured"
	case !j.files.Serves(volume):
		return "no Storage Proxy serves the volume " + volume
	}
	return ""
}

// finish reads the revisions before the resume point and then the slow ones, keeps where the next
// pass starts and forgets the failures of the revisions that are gone or filled.
func (j *Job) finish(ctx context.Context, p *filePass) []error {
	var errs []error
	for _, r := range p.earlier {
		if err := j.fillFromFile(ctx, p, r); err != nil {
			errs = append(errs, err)
		}
	}
	// The slow ones have their own order, so they do not move the resume point.
	last := p.last
	for _, r := range p.slow {
		if err := j.fillFromFile(ctx, p, r); err != nil {
			errs = append(errs, err)
		}
	}
	j.resume = deployment.RevisionID{}
	if p.exhausted {
		j.resume = last
	}
	for id, f := range j.failed {
		if !f.seen {
			delete(j.failed, id)
			continue
		}
		f.seen = false
		j.failed[id] = f
	}
	return errs
}

// fillFromFile fills the revision from the definition of its model vfolder. It holds no lock while
// the file is read. The error is a write that failed.
func (j *Job) fillFromFile(ctx context.Context, p *filePass, r deployment.PortlessRevision) error {
	if p.down[r.Folder.VolumeName] || ctx.Err() != nil {
		return nil
	}
	// Once one revision does not fit, none is read after it, so the next pass starts with it.
	if p.exhausted || p.left < len(r.Folder.Candidates()) {
		p.exhausted = true
		return nil
	}
	p.last = r.ID
	definition, ok := j.readDefinition(ctx, p, r)
	if !ok {
		return nil
	}
	serving, err := deployment.ServingOf(r.LayersWithFile(definition)...)
	switch {
	case err != nil:
		j.fail(ctx, p, r.ID, err.Error())
		return nil
	case len(serving.Ports) == 0:
		j.fail(ctx, p, r.ID, "the model definition names no port")
		return nil
	}
	if _, err := j.store.Fill(ctx, r.ID, serving); err != nil {
		return err
	}
	delete(j.failed, r.ID)
	return nil
}

// readDefinition reads the first model definition file of the revision. The definition is nil when
// every file is missing or holds none. ok is false when a file may be there but was not read.
func (j *Job) readDefinition(ctx context.Context, p *filePass, r deployment.PortlessRevision) (definition []byte, ok bool) {
	folder := vfolder.Folder{
		VolumeName: r.Folder.VolumeName, QuotaScopeID: r.Folder.QuotaScopeID,
		VFolderID: r.Folder.VFolderID, RelativePath: r.Folder.RelativePath,
	}
	// kept marks a file that is there and was not read; reason is why.
	kept, reason := false, ""
	for _, path := range r.Folder.Candidates() {
		p.left--
		content, err := j.files.ReadFile(ctx, folder, path)
		if err != nil {
			p.down[folder.VolumeName] = true
			slog.DebugContext(ctx, "the Storage Proxy did not answer a file read", "revision", r.ID.UUID(), "error", err)
			return nil, false
		}
		switch content.State {
		case vfolder.FileRead:
			definition, ok, err := modeldefinitionservice.Parse(path, content.Data)
			if err != nil {
				j.fail(ctx, p, r.ID, err.Error())
				return nil, false
			}
			if ok {
				return definition, true
			}
		case vfolder.FileMissing:
		case vfolder.FileRefused, vfolder.FileTooLarge:
			kept, reason = true, content.Reason
		case vfolder.FileUnavailable:
			p.unavailable++
			// Put off, so the folders that are gone do not take every read of the passes.
			f := j.putOff(r.ID)
			f.slow = false
			j.failed[r.ID] = f
			slog.DebugContext(ctx, "a model definition file could not be read", "revision", r.ID.UUID(), "error", content.Reason)
			return nil, false
		case vfolder.FileTimedOut:
			// The volume may hang as a whole, so it is left to the next pass.
			p.down[folder.VolumeName] = true
			p.unavailable++
			f := j.putOff(r.ID)
			f.slow = true
			j.failed[r.ID] = f
			slog.DebugContext(ctx, "the read of a model definition file timed out", "revision", r.ID.UUID(), "error", content.Reason)
			return nil, false
		}
	}
	if kept {
		j.fail(ctx, p, r.ID, reason)
		return nil, false
	}
	return nil, true
}

// fail records a file that cannot fill the revision. A revision is counted in the report of the
// pass the first time.
func (j *Job) fail(ctx context.Context, p *filePass, id deployment.RevisionID, reason string) {
	f := j.putOff(id)
	if !f.reported {
		p.failed++
	}
	f.slow, f.reported = false, true
	j.failed[id] = f
	slog.DebugContext(ctx, "a model definition file does not fill a revision", "revision", id.UUID(), "reason", reason)
}

// putOff puts the next read of the revision off: Options.Interval after the first failure,
// doubled each time, at most a day.
func (j *Job) putOff(id deployment.RevisionID) failure {
	f := j.failed[id]
	f.count++
	f.seen = true
	wait := j.opts.Interval
	for i := 1; i < f.count && wait < maxInterval; i++ {
		wait *= 2
	}
	f.next = j.clock.Now().Add(min(wait, maxInterval))
	j.failed[id] = f
	return f
}
