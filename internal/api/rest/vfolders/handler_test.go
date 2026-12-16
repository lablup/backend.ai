package vfoldersrest

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

type fakeTokens struct {
	id  entity.VFolderID
	in  vfolder.FileTokenInput
	out vfolder.FileToken
	err error
}

func (f *fakeTokens) Issue(_ context.Context, id entity.VFolderID, in vfolder.FileTokenInput) (vfolder.FileToken, error) {
	f.id, f.in = id, in
	return f.out, f.err
}

func TestIssueVFolderFileTokenPassesTheInputAndAnswersTheToken(t *testing.T) {
	expires := time.Unix(1700000000, 0).UTC()
	f := &fakeTokens{out: vfolder.FileToken{Token: "t", URL: "https://p.example.com", ExpiresAt: expires}}
	h := &Handler{tokens: f}
	id := uuid.Must(uuid.NewV7())
	prefix := "data"

	res, err := h.IssueVFolderFileToken(t.Context(), gen.IssueVFolderFileTokenRequestObject{
		VfolderId: id, Body: &gen.IssueVFolderFileTokenJSONRequestBody{Operations: []string{"upload", "list"}, PathPrefix: &prefix},
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.id.UUID() != id || len(f.in.Operations) != 2 || f.in.Operations[0] != "upload" || f.in.PathPrefix == nil || *f.in.PathPrefix != "data" {
		t.Errorf("the service got id %v, input %+v", f.id, f.in)
	}
	got, ok := res.(gen.IssueVFolderFileToken200JSONResponse)
	if !ok || got.Token != "t" || got.Url != "https://p.example.com" || !got.ExpiresAt.Equal(expires) {
		t.Errorf("response = %#v", res)
	}
}

func TestIssueVFolderFileTokenAnswersTheErrorOfTheService(t *testing.T) {
	for _, c := range []struct {
		kind   errcode.Kind
		status int
	}{{errcode.Forbidden, 403}, {errcode.NotFound, 404}, {errcode.Conflict, 409}, {errcode.NotImplemented, 501}} {
		kind, status := c.kind, c.status
		h := &Handler{tokens: &fakeTokens{err: errcode.NewEntity(vfolder.Type(), errcode.Create, kind)}}
		_, err := h.IssueVFolderFileToken(t.Context(), gen.IssueVFolderFileTokenRequestObject{
			VfolderId: uuid.Must(uuid.NewV7()), Body: &gen.IssueVFolderFileTokenJSONRequestBody{Operations: []string{"list"}},
		})
		if err == nil {
			t.Fatalf("%s: no error", kind)
		}
		rec := httptest.NewRecorder()
		problem.ResponseError(rec, httptest.NewRequest("POST", "/", nil), err)
		if rec.Code != status {
			t.Errorf("%s: status %d, want %d", kind, rec.Code, status)
		}
	}
}
