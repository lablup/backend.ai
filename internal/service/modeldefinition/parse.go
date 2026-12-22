package modeldefinitionservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// maxExpandedSize is the most a YAML document may hold with its aliases written out: a node
// counts one and a scalar also its bytes. A few aliases of a large value make a file of 1 MiB
// hold gigabytes.
const maxExpandedSize = 4 << 20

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
		var err error
		if tree, err = decodeYAML(data); err != nil {
			return nil, false, err
		}
	default:
		return nil, false, errors.New("a model definition file is a .toml, .yaml or .yml file")
	}
	if tree == nil {
		return nil, false, nil
	}
	raw, err := json.Marshal(jsonValue(tree))
	if err != nil {
		return nil, false, fmt.Errorf("the model definition has a value JSON cannot hold: %w", err)
	}
	definition, err = deployment.NormalizeDefinitionFile(raw)
	if err != nil {
		return nil, false, err
	}
	return definition, true, nil
}

// decodeYAML decodes the first document of data, unless its aliases make it larger than
// maxExpandedSize. The size is measured on the nodes, where an alias is not written out yet.
func decodeYAML(data []byte) (any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("read the YAML: %w", err)
	}
	if doc.Kind == 0 {
		return nil, nil
	}
	m := measure{sizes: map[*yaml.Node]int{}}
	if m.size(&doc) > maxExpandedSize {
		return nil, fmt.Errorf("the YAML holds more than %d bytes with its aliases written out, or an alias of itself", maxExpandedSize)
	}
	var tree any
	if err := doc.Decode(&tree); err != nil {
		return nil, fmt.Errorf("read the YAML: %w", err)
	}
	return tree, nil
}

// measure keeps the size of each node, so a node is walked once however often it is named.
type measure struct{ sizes map[*yaml.Node]int }

// size returns the expanded size of n, at most maxExpandedSize+1. A node that holds itself is
// over the limit.
func (m measure) size(n *yaml.Node) int {
	const over = maxExpandedSize + 1
	if size, ok := m.sizes[n]; ok {
		return size
	}
	// Seen again while its children are walked is a recursive alias.
	m.sizes[n] = over
	size := 1 + len(n.Value)
	if n.Alias != nil {
		size = m.size(n.Alias)
	}
	for _, child := range n.Content {
		size = min(size+m.size(child), over)
		if size == over {
			break
		}
	}
	m.sizes[n] = min(size, over)
	return m.sizes[n]
}

// jsonValue returns v as JSON can hold it: a key that is not a string is written as one, and a
// number that is not finite is null, so neither keeps the rest of the file from being read.
func jsonValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			v[k] = jsonValue(x)
		}
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[fmt.Sprint(k)] = jsonValue(x)
		}
		return out
	case []any:
		for i, x := range v {
			v[i] = jsonValue(x)
		}
	case []map[string]any:
		for _, x := range v {
			jsonValue(x)
		}
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}
	}
	return v
}
