package resolver

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

type fakeFileTokens struct {
	id  entity.VFolderID
	in  vfolder.FileTokenInput
	out vfolder.FileToken
}

func (f *fakeFileTokens) Issue(_ context.Context, id entity.VFolderID, in vfolder.FileTokenInput) (vfolder.FileToken, error) {
	f.id, f.in = id, in
	return f.out, nil
}

func TestIssueVFolderFileTokenPassesTheInputAndAnswersTheToken(t *testing.T) {
	expires := time.Unix(1700000000, 0).UTC()
	f := &fakeFileTokens{out: vfolder.FileToken{Token: "t", URL: "https://p.example.com", ExpiresAt: expires}}
	r := &Resolver{}
	r.UseVFolderFileTokens(f)
	id := uuid.Must(uuid.NewV7())
	prefix := "data"

	got, err := (&mutationResolver{r}).IssueVFolderFileToken(t.Context(), id, gen.IssueVFolderFileTokenInput{Operations: []string{"download"}, PathPrefix: &prefix})
	if err != nil {
		t.Fatal(err)
	}
	if f.id.UUID() != id || len(f.in.Operations) != 1 || f.in.Operations[0] != "download" || f.in.PathPrefix == nil || *f.in.PathPrefix != "data" {
		t.Errorf("the service got id %v, input %+v", f.id, f.in)
	}
	if got.Token != "t" || got.URL != "https://p.example.com" || !got.ExpiresAt.Equal(expires) {
		t.Errorf("token = %+v", got)
	}
}
