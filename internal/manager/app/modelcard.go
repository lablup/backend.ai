package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	modelcardsrest "github.com/lablup/backend.ai/internal/api/rest/modelcards"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentrevisionpresetstore "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset"
	modelcardstore "github.com/lablup/backend.ai/internal/store/api/modelcard"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// modelCardSlot is the slot of the ModelCard (REST tag modelcards).
type modelCardSlot struct {
	emptySlot
	ops *modelCardOps
}

// modelCardOps is the Ops of the model card: its store, and the preset store for the presets a
// card fits.
type modelCardOps struct {
	*modelcardstore.Store
	presets *deploymentrevisionpresetstore.Store
}

// AvailablePresets searches the presets whose resources meet the requirements of the card.
func (o *modelCardOps) AvailablePresets(ctx context.Context, id entity.ModelCardID, in deploymentrevisionpreset.SearchInput) (query.Result[deploymentrevisionpreset.Preset], error) {
	return o.presets.AvailableSearch(ctx, id, in)
}

func (s *modelCardSlot) build(d storeDeps) error {
	store, err := modelcardstore.New(modelcardstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
	})
	if err != nil {
		return err
	}
	presets, err := slotOf[*deploymentRevisionPresetSlot](d)
	if err != nil {
		return err
	}
	s.ops = &modelCardOps{Store: store, presets: presets.store}
	return nil
}

func (s *modelCardSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	modelcardsrest.Mount(mux, baseURL, s.ops, v)
}

func (s *modelCardSlot) connect(r *resolver.Resolver) error {
	if s.ops == nil {
		return errors.New("the model card store is not built")
	}
	r.UseModelCards(s.ops)
	return nil
}
