package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	runtimevariantstore "github.com/lablup/backend.ai/internal/store/api/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const (
	// runtimeVariantSeedKind is the kind of the files in the directory of the same name.
	runtimeVariantSeedKind = "runtime_variant"
	// runtimeVariantPresetSeedKind is the kind of the files in the directory of the same name.
	runtimeVariantPresetSeedKind = "runtime_variant_preset"
	// portBelowDefinition is a layer under a default model definition: the port is often given
	// by a layer above it, so the check of a definition does not require one.
	portBelowDefinition = `{"models":[{"service":{"port":1}}]}`
)

// runtimeVariantSeeds are the runtime variants and presets of the seed directory.
type runtimeVariantSeeds struct {
	variants []runtimevariant.VariantSeedInput
	presets  []runtimevariant.PresetSeedInput
}

// runtimeVariantSeedFile is a file of <dir>/runtime_variant.
type runtimeVariantSeedFile struct {
	Kind    string                    `yaml:"kind"`
	Version int                       `yaml:"version"`
	Items   []runtimeVariantSeedEntry `yaml:"items"`
}

type runtimeVariantSeedEntry struct {
	ID                      string    `yaml:"id"`
	Name                    string    `yaml:"name"`
	Description             *string   `yaml:"description"`
	ReadsVfolderConfigFiles bool      `yaml:"reads_vfolder_config_files"`
	DefaultModelDefinition  yaml.Node `yaml:"default_model_definition"`
}

// runtimeVariantPresetSeedFile is a file of <dir>/runtime_variant_preset.
type runtimeVariantPresetSeedFile struct {
	Kind    string                          `yaml:"kind"`
	Version int                             `yaml:"version"`
	Items   []runtimeVariantPresetSeedEntry `yaml:"items"`
}

type runtimeVariantPresetSeedEntry struct {
	ID                string    `yaml:"id"`
	RuntimeVariantID  string    `yaml:"runtime_variant_id"`
	Name              string    `yaml:"name"`
	Description       *string   `yaml:"description"`
	Rank              int32     `yaml:"rank"`
	PresetTarget      string    `yaml:"preset_target"`
	ValueType         string    `yaml:"value_type"`
	DefaultValue      *string   `yaml:"default_value"`
	Key               string    `yaml:"key"`
	Required          bool      `yaml:"required"`
	AddedVersion      *string   `yaml:"added_version"`
	DeprecatedVersion *string   `yaml:"deprecated_version"`
	Category          *string   `yaml:"category"`
	DisplayName       *string   `yaml:"display_name"`
	UIOption          yaml.Node `yaml:"ui_option"`
}

// readRuntimeVariantSeeds reads the files of <dir>/runtime_variant and
// <dir>/runtime_variant_preset and checks each item with the checks of a create. A default model
// definition is also checked with the rules a model deployment reads it with. A directory that
// does not exist has no items.
func readRuntimeVariantSeeds(dir string) (runtimeVariantSeeds, error) {
	var out runtimeVariantSeeds
	var err error
	if out.variants, err = readSeedKind(filepath.Join(dir, runtimeVariantSeedKind), readRuntimeVariantSeedFile); err != nil {
		return runtimeVariantSeeds{}, err
	}
	if out.presets, err = readSeedKind(filepath.Join(dir, runtimeVariantPresetSeedKind), readRuntimeVariantPresetSeedFile); err != nil {
		return runtimeVariantSeeds{}, err
	}
	ids, names := map[uuid.UUID]bool{}, map[string]bool{}
	for _, in := range out.variants {
		if err := checkVariantSeed(in); err != nil {
			return runtimeVariantSeeds{}, fmt.Errorf("%s %s: %w", runtimeVariantSeedKind, in.Name, err)
		}
		if ids[in.ID.UUID()] || names[in.Name] {
			return runtimeVariantSeeds{}, fmt.Errorf("%s %s: the id %s or the name is in the files twice", runtimeVariantSeedKind, in.Name, in.ID.UUID())
		}
		ids[in.ID.UUID()], names[in.Name] = true, true
	}
	ids, names = map[uuid.UUID]bool{}, map[string]bool{}
	for _, in := range out.presets {
		if err := in.Validate(); err != nil {
			return runtimeVariantSeeds{}, fmt.Errorf("%s %s: %w", runtimeVariantPresetSeedKind, in.Name, err)
		}
		name := in.RuntimeVariantID.UUID().String() + "/" + in.Name
		if ids[in.ID.UUID()] || names[name] {
			return runtimeVariantSeeds{}, fmt.Errorf("%s %s: the id %s or the name in the runtime variant is in the files twice", runtimeVariantPresetSeedKind, in.Name, in.ID.UUID())
		}
		ids[in.ID.UUID()], names[name] = true, true
	}
	return out, nil
}

func checkVariantSeed(in runtimevariant.VariantSeedInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	_, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
		VariantName: in.Name,
		Definitions: []json.RawMessage{json.RawMessage(portBelowDefinition), in.DefaultModelDefinition},
	})
	return err
}

func readRuntimeVariantSeedFile(name string) ([]runtimevariant.VariantSeedInput, error) {
	file, err := decodeSeedFile[runtimeVariantSeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, runtimeVariantSeedKind); err != nil {
		return nil, err
	}
	out := make([]runtimevariant.VariantSeedInput, 0, len(file.Items))
	for _, e := range file.Items {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: id: %w", e.Name, err)
		}
		definition, err := yamlToJSON(&e.DefaultModelDefinition)
		if err != nil {
			return nil, fmt.Errorf("%s: default_model_definition: %w", e.Name, err)
		}
		out = append(out, runtimevariant.VariantSeedInput{
			ID:                      entity.NewID[entity.RuntimeVariantKind](id),
			VariantCreateInput:      runtimevariant.VariantCreateInput{Name: e.Name, Description: e.Description},
			ReadsVfolderConfigFiles: e.ReadsVfolderConfigFiles,
			DefaultModelDefinition:  definition,
		})
	}
	return out, nil
}

func readRuntimeVariantPresetSeedFile(name string) ([]runtimevariant.PresetSeedInput, error) {
	file, err := decodeSeedFile[runtimeVariantPresetSeedFile](name)
	if err != nil {
		return nil, err
	}
	if err := checkSeedKind(file.Kind, file.Version, runtimeVariantPresetSeedKind); err != nil {
		return nil, err
	}
	out := make([]runtimevariant.PresetSeedInput, 0, len(file.Items))
	for _, e := range file.Items {
		id, err := uuid.Parse(e.ID)
		if err != nil {
			return nil, fmt.Errorf("%s: id: %w", e.Name, err)
		}
		variant, err := uuid.Parse(e.RuntimeVariantID)
		if err != nil {
			return nil, fmt.Errorf("%s: runtime_variant_id: %w", e.Name, err)
		}
		option, err := yamlToJSON(&e.UIOption)
		if err != nil {
			return nil, fmt.Errorf("%s: ui_option: %w", e.Name, err)
		}
		out = append(out, runtimevariant.PresetSeedInput{
			ID:   entity.NewID[entity.RuntimeVariantPresetKind](id),
			Rank: e.Rank,
			PresetCreateInput: runtimevariant.PresetCreateInput{
				RuntimeVariantID: entity.NewID[entity.RuntimeVariantKind](variant),
				Name:             e.Name, Description: e.Description, Category: e.Category, DisplayName: e.DisplayName,
				Target: runtimevariant.PresetTarget(e.PresetTarget), ValueType: runtimevariant.PresetValueType(e.ValueType),
				DefaultValue: e.DefaultValue, Key: e.Key, Required: e.Required,
				AddedVersion: e.AddedVersion, DeprecatedVersion: e.DeprecatedVersion, UIOption: option,
			},
		})
	}
	return out, nil
}

// yamlToJSON writes a YAML value as JSON. A key that is left out and a null are nil.
func yamlToJSON(node *yaml.Node) (json.RawMessage, error) {
	switch node.Kind {
	case 0:
		return nil, nil
	case yaml.MappingNode:
		out := map[string]json.RawMessage{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i].Value
			if _, ok := out[key]; ok {
				return nil, fmt.Errorf("line %d: the key %q is given twice", node.Content[i].Line, key)
			}
			v, err := yamlElementToJSON(node.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[key] = v
		}
		return json.Marshal(out)
	case yaml.SequenceNode:
		out := make([]json.RawMessage, len(node.Content))
		for i, child := range node.Content {
			v, err := yamlElementToJSON(child)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return json.Marshal(out)
	case yaml.ScalarNode:
		return yamlScalarToJSON(node)
	case yaml.DocumentNode, yaml.AliasNode:
	}
	return nil, fmt.Errorf("line %d: an alias is not supported", node.Line)
}

// yamlElementToJSON is yamlToJSON for a value inside another one, where a null is written.
func yamlElementToJSON(node *yaml.Node) (json.RawMessage, error) {
	v, err := yamlToJSON(node)
	if err == nil && v == nil {
		v = json.RawMessage("null")
	}
	return v, err
}

func yamlScalarToJSON(node *yaml.Node) (json.RawMessage, error) {
	switch node.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!bool":
		return yamlValueToJSON[bool](node)
	case "!!int":
		return yamlValueToJSON[int64](node)
	case "!!float":
		return yamlValueToJSON[float64](node)
	}
	return yamlValueToJSON[string](node)
}

func yamlValueToJSON[T bool | int64 | float64 | string](node *yaml.Node) (json.RawMessage, error) {
	var v T
	if err := node.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// seedRuntimeVariantStores are the stores the runtime variant seeds are written with.
type seedRuntimeVariantStores struct {
	variants *runtimevariantstore.VariantStore
	presets  *runtimevariantstore.PresetStore
}

// newSeedRuntimeVariantStores builds the runtime variant stores the way the server does.
func newSeedRuntimeVariantStores(ctx context.Context, pools *db.Pools) (seedRuntimeVariantStores, error) {
	singletons, err := rbacstore.LoadSingletons(ctx, pools.Primary())
	if err != nil {
		return seedRuntimeVariantStores{}, fmt.Errorf("load the global singletons: %w", err)
	}
	recorder, err := newAuditRecorder()
	if err != nil {
		return seedRuntimeVariantStores{}, err
	}
	deps := runtimevariantstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Graph:    graph.New(),
	}
	variants, err := runtimevariantstore.New(deps)
	if err != nil {
		return seedRuntimeVariantStores{}, err
	}
	presets, err := runtimevariantstore.NewPreset(deps)
	if err != nil {
		return seedRuntimeVariantStores{}, err
	}
	return seedRuntimeVariantStores{variants: variants, presets: presets}, nil
}

// apply makes the runtime variants, then the presets, and prints a line for each. A preset of a
// variant of the files goes to the row the variant seed answers, which has another id when a row
// of the name exists.
func (s seedRuntimeVariantStores) apply(ctx context.Context, seeds runtimeVariantSeeds, stdout io.Writer) error {
	rows := map[entity.RuntimeVariantID]entity.RuntimeVariantID{}
	names := map[entity.RuntimeVariantID]string{}
	for _, in := range seeds.variants {
		res, err := s.variants.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s: %w", runtimeVariantSeedKind, in.Name, err)
		}
		rows[in.ID], names[in.ID] = res.Variant.ID, in.Name
		outcome := createdOrUnchanged(res.Created)
		if res.ExistingID != nil {
			outcome = fmt.Sprintf("unchanged (id %s)", res.ExistingID.UUID())
		}
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", runtimeVariantSeedKind, in.Name, outcome)
	}
	for _, in := range seeds.presets {
		label := in.Name
		if variant, ok := names[in.RuntimeVariantID]; ok {
			label = variant + "/" + in.Name
			in.RuntimeVariantID = rows[in.RuntimeVariantID]
		}
		res, err := s.presets.Seed(ctx, in)
		if err != nil {
			return fmt.Errorf("%s %s: %w", runtimeVariantPresetSeedKind, label, err)
		}
		outcome := createdOrUnchanged(res.Created)
		if res.ExistingID != nil {
			outcome = fmt.Sprintf("unchanged (id %s)", res.ExistingID.UUID())
		}
		_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", runtimeVariantPresetSeedKind, label, outcome)
	}
	return nil
}

// checkVariants fails when a preset names a runtime variant that neither the seed files nor the
// database has. The command calls it before it writes a row.
func (s seedRuntimeVariantStores) checkVariants(ctx context.Context, seeds runtimeVariantSeeds) error {
	inSeed := map[entity.RuntimeVariantID]bool{}
	for _, v := range seeds.variants {
		inSeed[v.ID] = true
	}
	var outside []entity.RuntimeVariantID
	for _, p := range seeds.presets {
		if !inSeed[p.RuntimeVariantID] {
			outside = append(outside, p.RuntimeVariantID)
		}
	}
	if len(outside) == 0 {
		return nil
	}
	missing, err := s.variants.MissingVariants(ctx, outside)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: no seed file or database row has the runtime variant %s", runtimeVariantPresetSeedKind, missing[0].UUID())
	}
	return nil
}
