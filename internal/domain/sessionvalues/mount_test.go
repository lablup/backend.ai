package sessionvalues_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
)

func folder() entity.VFolderID {
	return entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
}

func TestSettleMountDestinationsUsesTheFolderName(t *testing.T) {
	t.Parallel()
	data, models, own := folder(), folder(), "/srv/models"
	mounts := []sessionvalues.MountInput{{VFolderID: data}, {VFolderID: models, MountDestination: &own}}
	names := map[entity.VFolderID]string{data: "data", models: "models"}
	if err := sessionvalues.SettleMountDestinations(mounts, names); err != nil {
		t.Fatal(err)
	}
	if got := mounts[0].Destination(); got != "/home/work/data" {
		t.Errorf("destination %q, want /home/work/data", got)
	}
	if got := mounts[1].Destination(); got != own {
		t.Errorf("destination %q, want %q", got, own)
	}
}

func TestSettleMountDestinationsRejectsOneDestinationTwice(t *testing.T) {
	t.Parallel()
	data, other, own := folder(), folder(), "/home/work/data"
	cases := map[string][]sessionvalues.MountInput{
		"two default destinations":          {{VFolderID: data}, {VFolderID: data}},
		"a default and a given destination": {{VFolderID: data}, {VFolderID: other, MountDestination: &own}},
	}
	for name, mounts := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := sessionvalues.SettleMountDestinations(mounts, map[entity.VFolderID]string{data: "data", other: "other"})
			if kind, ok := errcode.KindOf(err); !ok || kind != errcode.InvalidInput {
				t.Fatalf("error %v, want invalid input", err)
			}
		})
	}
}
