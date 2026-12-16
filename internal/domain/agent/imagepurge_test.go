package agent_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func imageID() entity.ImageID { return entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7())) }

func TestPurgeImagesInputNeedsOneToMaxImagesAndNoRepeat(t *testing.T) {
	one := imageID()
	tooMany := make([]entity.ImageID, agent.MaxPurgeImages+1)
	for i := range tooMany {
		tooMany[i] = imageID()
	}
	for name, tc := range map[string]struct {
		ids []entity.ImageID
		ok  bool
	}{
		"none":               {nil, false},
		"one":                {[]entity.ImageID{one}, true},
		"max":                {tooMany[:agent.MaxPurgeImages], true},
		"above max":          {tooMany, false},
		"the same one twice": {[]entity.ImageID{one, imageID(), one}, false},
	} {
		err := agent.PurgeImagesInput{ImageIDs: tc.ids}.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%s: Validate = %v, want ok=%v", name, err, tc.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Validate = %v, want InvalidInput", name, err)
		}
	}
}

func TestPurgeRequestCallNamesTheImages(t *testing.T) {
	req := agent.PurgeRequest{Images: []agent.PurgeImage{{Name: "a:1"}, {Name: "b:2"}}, Force: true}
	if c := req.Call(); !slices.Equal(c.Images, []string{"a:1", "b:2"}) || !c.Force || c.NoPrune {
		t.Fatalf("Call = %+v", c)
	}
}

func TestSettleIsDoneOnlyWhenEveryImageIsDeleted(t *testing.T) {
	req := agent.PurgeRequest{Images: []agent.PurgeImage{{Name: "a:1"}, {Name: "b:2"}}}
	state, images := req.Settle([]agent.PurgeImageReply{{Image: "a:1"}, {Image: "b:2"}})
	if state != agent.PurgeSucceeded || images[0].Error != "" || images[1].Error != "" {
		t.Fatalf("Settle = %s, %+v, want done", state, images)
	}
	state, images = req.Settle([]agent.PurgeImageReply{{Image: "a:1"}, {Image: "b:2", Error: "in use"}})
	if state != agent.PurgeFailed || images[0].Error != "" || images[1].Error != "in use" {
		t.Fatalf("Settle with an error = %s, %+v, want failed", state, images)
	}
	state, images = req.Settle([]agent.PurgeImageReply{{Image: "a:1"}})
	if state != agent.PurgeFailed || images[1].Error == "" {
		t.Fatalf("Settle with a missing answer = %s, %+v, want failed", state, images)
	}
}

func TestCallAsksForAnImageNamedTwiceOnce(t *testing.T) {
	req := agent.PurgeRequest{Images: []agent.PurgeImage{{Name: "a:1"}, {Name: "b:2"}, {Name: "a:1"}}}
	if c := req.Call(); !slices.Equal(c.Images, []string{"a:1", "b:2"}) {
		t.Fatalf("Call = %+v, want each name once", c)
	}
}

func TestCutErrorKeepsAtMostTheLimit(t *testing.T) {
	long := strings.Repeat("あ", agent.MaxPurgeErrorLength+10)
	if got := agent.CutError(long); len([]rune(got)) != agent.MaxPurgeErrorLength {
		t.Fatalf("CutError = %d characters, want %d", len([]rune(got)), agent.MaxPurgeErrorLength)
	}
	if got := agent.CutError("a\x00b\xffc"); got != "ab\uFFFDc" {
		t.Fatalf("CutError = %q, want the NUL removed and the bad byte replaced", got)
	}
	if agent.CutError("short") != "short" {
		t.Fatal("CutError changed a short text")
	}
}
