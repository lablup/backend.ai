package app

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	metricpresetcategorystore "github.com/lablup/backend.ai/internal/store/api/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const (
	// metricPresetCategorySeedKind is the kind of the files in the directory of the same name.
	metricPresetCategorySeedKind = "metric_preset_category"
	// metricPresetSeedKind is the kind of the files in the directory of the same name.
	metricPresetSeedKind = "metric_preset"
)

// metricPresetSeeds are the metric preset categories and metric presets of the seed directory.
type metricPresetSeeds struct {
	categories []metricpresetcategory.SeedInput
	presets    []metricpreset.SeedInput
}

// metricPresetCategorySeedFile is a file of <dir>/metric_preset_category.
type metricPresetCategorySeedFile struct {
	Kind    string                          `yaml:"kind"`
	Version int                             `yaml:"version"`
	Items   []metricPresetCategorySeedEntry `yaml:"items"`
}

type metricPresetCategorySeedEntry struct {
	ID          string  `yaml:"id"`
	Name        string  `yaml:"name"`
	Description *string `yaml:"description"`
}

// metricPresetSeedFile is a file of <dir>/metric_preset.
type metricPresetSeedFile struct {
	Kind    string                  `yaml:"kind"`
	Version int                     `yaml:"version"`
	Items   []metricPresetSeedEntry `yaml:"items"`
}

type metricPresetSeedEntry struct {
	ID            string   `yaml:"id"`
	Name          string   `yaml:"name"`
	Description   *string  `yaml:"description"`
	Rank          *int     `yaml:"rank"`
	MetricName    string   `yaml:"metric_name"`
	QueryTemplate string   `yaml:"query_template"`
	TimeWindow    *string  `yaml:"time_window"`
	TargetType    *string  `yaml:"target_type"`
	FilterLabels  []string `yaml:"filter_labels"`
	GroupLabels   []string `yaml:"group_labels"`
	CategoryID    *string  `yaml:"category_id"`
}

// readMetricPresetSeeds reads the files of <dir>/metric_preset_category and <dir>/metric_preset
// and checks each item with the checks of a create. A directory that does not exist has no items.
func readMetricPresetSeeds(dir string) (metricPresetSeeds, error) {
	var out metricPresetSeeds
	var err error
	if out.categories, err = readSeedKind(filepath.Join(dir, metricPresetCategorySeedKind), readMetricPresetCategorySeedFile); err != nil {
		return metricPresetSeeds{}, err
	}
	if out.presets, err = readSeedKind(filepath.Join(dir, metricPresetSeedKind), readMetricPresetSeedFile); err != nil {
		return metricPresetSeeds{}, err
	}
	seen := map[uuid.UUID]string{}
	for _, in := range out.categories {
		if err := in.Validate(); err != nil {
			return metricPresetSeeds{}, fmt.Errorf("%s %s: %w", metricPresetCategorySeedKind, in.Name, err)
		}
		if other, ok := seen[in.ID.UUID()]; ok {
			return metricPresetSeeds{}, fmt.Errorf("%s %s: the id %s is also the id of %s", metricPresetCategorySeedKind, in.Name, in.ID.UUID(), other)
		}
		seen[in.ID.UUID()] = in.Name
	}
	seen = map[uuid.UUID]string{}
	for _, in := range out.presets {
		if err := in.Validate(); err != nil {
			return metricPresetSeeds{}, fmt.Errorf("%s %s: %w", metricPresetSeedKind, in.Name, err)
		}
		if other, ok := seen[in.ID.UUID()]; ok {
			return metricPresetSeeds{}, fmt.Errorf("%s %s: the id %s is also the id of %s", metricPresetSeedKind, in.Name, in.ID.UUID(), other)
		}
		seen[in.ID.UUID()] = in.Name
	}
	return out, nil
}

func readMetricPresetCategorySeedFile(name string) ([]metricpresetcategory.SeedInput, error) {
	file, err := decodeSeedFile[metricPresetCategorySeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, metricPresetCategorySeedKind); err != nil {
		return nil, err
	}
	out := make([]metricpresetcategory.SeedInput, 0, len(file.Items))
	for _, e := range file.Items {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: id: %w", e.Name, err)
		}
		out = append(out, metricpresetcategory.SeedInput{
			ID:          entity.NewID[entity.MetricPresetCategoryKind](id),
			CreateInput: metricpresetcategory.CreateInput{Name: e.Name, Description: e.Description},
		})
	}
	return out, nil
}

func readMetricPresetSeedFile(name string) ([]metricpreset.SeedInput, error) {
	file, err := decodeSeedFile[metricPresetSeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, metricPresetSeedKind); err != nil {
		return nil, err
	}
	out := make([]metricpreset.SeedInput, 0, len(file.Items))
	for _, e := range file.Items {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: id: %w", e.Name, err)
		}
		in := metricpreset.SeedInput{
			ID: entity.NewID[entity.MetricPresetKind](id),
			CreateInput: metricpreset.CreateInput{
				Name: e.Name, Description: e.Description, Rank: e.Rank,
				MetricName: e.MetricName, QueryTemplate: e.QueryTemplate, TimeWindow: e.TimeWindow,
				FilterLabels: e.FilterLabels, GroupLabels: e.GroupLabels,
			},
		}
		if e.TargetType != nil {
			t := metricpreset.TargetType(*e.TargetType)
			in.TargetType = &t
		}
		if e.CategoryID != nil {
			cid, err := uuid.Parse(*e.CategoryID)
			if err != nil {
				return nil, fmt.Errorf("%s: category_id: %w", e.Name, err)
			}
			c := entity.NewID[entity.MetricPresetCategoryKind](cid)
			in.CategoryID = &c
		}
		out = append(out, in)
	}
	return out, nil
}

// applyMetricPresetSeeds makes the categories, then the presets, and prints a line for each.
func applyMetricPresetSeeds(ctx context.Context, pools *db.Pools, seeds metricPresetSeeds, stdout io.Writer) error {
	if len(seeds.categories) == 0 && len(seeds.presets) == 0 {
		return nil
	}
	singletons, err := rbacstore.LoadSingletons(ctx, pools.Primary())
	if err != nil {
		return fmt.Errorf("load the global singletons: %w", err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	recorder, err := newAuditRecorder()
	if err != nil {
		return err
	}
	env := pipeline.Env{Pools: pools, Gate: gate, Audit: recorder, Positions: writepos.New()}
	categories, err := metricpresetcategorystore.New(metricpresetcategorystore.Deps{
		Pipeline: env,
		Graph:    graph.New(),
	})
	if err != nil {
		return err
	}
	presets, err := metricpresetstore.New(metricpresetstore.Deps{
		Pipeline: env,
		Graph:    graph.New(),
		Queries:  metricpresetservice.Parser{},
	})
	if err != nil {
		return err
	}
	if err := checkSeedCategories(ctx, presets, seeds); err != nil {
		return err
	}
	for _, in := range seeds.categories {
		res, err := categories.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s: %w", metricPresetCategorySeedKind, in.Name, err)
		}
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", metricPresetCategorySeedKind, in.Name, createdOrUnchanged(res.Created))
	}
	for _, in := range seeds.presets {
		res, err := presets.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s: %w", metricPresetSeedKind, in.Name, err)
		}
		outcome := createdOrUnchanged(res.Created)
		switch {
		case res.Updated:
			outcome = "updated"
		case res.ExistingID != nil:
			outcome = fmt.Sprintf("unchanged (id %s)", res.ExistingID.UUID())
		}
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", metricPresetSeedKind, in.Name, outcome)
	}
	return nil
}

// checkSeedCategories fails before any row is written when a preset names a category that neither
// the seed files nor the database has.
func checkSeedCategories(ctx context.Context, presets *metricpresetstore.Store, seeds metricPresetSeeds) error {
	inSeed := map[entity.MetricPresetCategoryID]bool{}
	for _, c := range seeds.categories {
		inSeed[c.ID] = true
	}
	var outside []entity.MetricPresetCategoryID
	for _, p := range seeds.presets {
		if p.CategoryID != nil && !inSeed[*p.CategoryID] {
			outside = append(outside, *p.CategoryID)
		}
	}
	if len(outside) == 0 {
		return nil
	}
	missing, err := presets.MissingCategories(ctx, outside)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: no seed file or database row has the metric preset category %s", metricPresetSeedKind, missing[0].UUID())
	}
	return nil
}

func createdOrUnchanged(created bool) string {
	if created {
		return "created"
	}
	return "unchanged"
}
