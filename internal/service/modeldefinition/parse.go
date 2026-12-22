package modeldefinitionservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// Parse reads the model definition of the file name with the content data.
func Parse(name string, data []byte) (definition []byte, ok bool, err error) {
	var tree any
	switch path.Ext(name) {
	case ".toml":
		var table map[string]any
		if _, err := toml.Decode(string(data), &table); err != nil {
			return nil, false, fmt.Errorf("read the TOML: %w", err)
		}
		if len(table) > 0 {
			tree = table
		}
	case ".yaml", ".yml":
		if err := yaml.Unmarshal(data, &tree); err != nil {
			return nil, false, fmt.Errorf("read the YAML: %w", err)
		}
	default:
		return nil, false, errors.New("a model definition file is a .toml, .yaml or .yml file")
	}
	if tree == nil {
		return nil, false, nil
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, false, fmt.Errorf("the model definition has a value JSON cannot hold: %w", err)
	}
	definition, err = deployment.NormalizeDefinitionFile(raw)
	if err != nil {
		return nil, false, err
	}
	return definition, true, nil
}
