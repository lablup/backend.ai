package modeldefinitionservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

// maxExpandedSize is the most a YAML document may hold with its aliases written out: a node
// counts one and a scalar also its bytes. A few aliases of a large value make a file of 1 MiB
// hold gigabytes.
const maxExpandedSize = 4 << 20

// maxEntries is the most keys and table headers of a TOML document in all.
const maxEntries = 10_000

// maxDepth is the most levels a definition is nested, counting the parts of a TOML key, and
// maxKeys the most keys of one mapping. A decoder takes quadratic time for the keys of a mapping,
// and a walk of the decoded value goes as deep as the file.
const (
	maxDepth = 100
	maxKeys  = 1000
)

// Parse reads the model definition of the file name with the content data.
func Parse(name string, data []byte) (definition []byte, ok bool, err error) {
	var tree any
	switch path.Ext(name) {
	case ".toml":
		table, err := decodeTOML(data)
		if err != nil {
			return nil, false, err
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
	if tree, err = jsonValue(tree, 0); err != nil {
		return nil, false, err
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

// decodeTOML decodes data, unless it is nested over maxDepth or a table holds over maxKeys keys.
// The keys are counted on the syntax tree, before anything is built from it.
func decodeTOML(data []byte) (map[string]any, error) {
	if err := checkTOML(data); err != nil {
		return nil, err
	}
	var table map[string]any
	if err := toml.Unmarshal(data, &table); err != nil {
		return nil, fmt.Errorf("read the TOML: %w", err)
	}
	return table, nil
}

// keyTree is the keys a TOML document names, and the levels down to it.
type keyTree struct {
	children map[string]*keyTree
	depth    int
}

// child returns the table of the key name of t, which it adds when it is new.
func (t *keyTree) child(name []byte) (*keyTree, error) {
	if c, ok := t.children[string(name)]; ok {
		return c, nil
	}
	if t.depth >= maxDepth {
		return nil, fmt.Errorf("the definition is nested over %d levels", maxDepth)
	}
	if len(t.children) >= maxKeys {
		return nil, fmt.Errorf("a mapping of the definition has over %d keys", maxKeys)
	}
	if t.children == nil {
		t.children = map[string]*keyTree{}
	}
	c := &keyTree{depth: t.depth + 1}
	t.children[string(name)] = c
	return c, nil
}

// path returns the table the parts of a key lead to from t.
func (t *keyTree) path(key unstable.Iterator) (*keyTree, error) {
	for key.Next() {
		var err error
		if t, err = t.child(key.Node().Data); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func checkTOML(data []byte) error {
	var p unstable.Parser
	p.Reset(data)
	root := &keyTree{}
	c := tomlCheck{table: root}
	for p.NextExpression() {
		e := p.Expression()
		var err error
		header := e.Kind == unstable.Table || e.Kind == unstable.ArrayTable
		if header {
			if err = c.count(); err == nil {
				c.table, err = root.path(e.Key())
			}
		} else if e.Kind == unstable.KeyValue {
			err = c.keyValue(c.table, e)
		}
		if err != nil {
			return err
		}
	}
	if err := p.Error(); err != nil {
		return fmt.Errorf("read the TOML: %w", err)
	}
	return nil
}

// tomlCheck is the walk of a TOML document: the table of the last header, and the keys and table
// headers read so far.
type tomlCheck struct {
	table   *keyTree
	entries int
}

func (c *tomlCheck) count() error {
	if c.entries++; c.entries > maxEntries {
		return fmt.Errorf("the definition has over %d keys and tables", maxEntries)
	}
	return nil
}

func (c *tomlCheck) keyValue(table *keyTree, kv *unstable.Node) error {
	if err := c.count(); err != nil {
		return err
	}
	at, err := table.path(kv.Key())
	if err != nil {
		return err
	}
	return c.value(at, kv.Value())
}

// value walks the arrays and inline tables of a value; an array is a level too.
func (c *tomlCheck) value(at *keyTree, v *unstable.Node) error {
	if v.Kind == unstable.Array {
		element, err := at.child(nil)
		if err != nil {
			return err
		}
		for it := v.Children(); it.Next(); {
			if err := c.value(element, it.Node()); err != nil {
				return err
			}
		}
	}
	if v.Kind == unstable.InlineTable {
		for it := v.Children(); it.Next(); {
			if it.Node().Kind == unstable.KeyValue {
				if err := c.keyValue(at, it.Node()); err != nil {
					return err
				}
			}
		}
	}
	return nil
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
	size := m.size(&doc)
	if m.wide {
		return nil, fmt.Errorf("a mapping of the definition has over %d keys", maxKeys)
	}
	if size > maxExpandedSize {
		return nil, fmt.Errorf("the YAML holds more than %d bytes with its aliases written out, or an alias of itself", maxExpandedSize)
	}
	var tree any
	if err := doc.Decode(&tree); err != nil {
		return nil, fmt.Errorf("read the YAML: %w", err)
	}
	return tree, nil
}

// measure keeps the size of each node, so a node is walked once however often it is named.
type measure struct {
	sizes map[*yaml.Node]int
	// wide is set for a mapping of over maxKeys keys.
	wide bool
}

// size returns the expanded size of n, at most maxExpandedSize+1. A node that holds itself is
// over the limit.
func (m *measure) size(n *yaml.Node) int {
	const over = maxExpandedSize + 1
	if size, ok := m.sizes[n]; ok {
		return size
	}
	// Seen again while its children are walked is a recursive alias.
	m.sizes[n] = over
	// The content of a mapping is its keys and values in turn.
	m.wide = m.wide || (n.Kind == yaml.MappingNode && len(n.Content) > 2*maxKeys)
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

// jsonValue returns v, found depth levels down, as JSON can hold it: a key that is not a string is
// written as one, and a number that is not finite is null, so neither keeps the rest of the file
// from being read. A value nested over maxDepth is an error.
func jsonValue(v any, depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("the definition is nested over %d levels", maxDepth)
	}
	var err error
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if v[k], err = jsonValue(x, depth+1); err != nil {
				return nil, err
			}
		}
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if out[fmt.Sprint(k)], err = jsonValue(x, depth+1); err != nil {
				return nil, err
			}
		}
		return out, nil
	case []any:
		for i, x := range v {
			if v[i], err = jsonValue(x, depth+1); err != nil {
				return nil, err
			}
		}
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, nil
		}
	}
	return v, nil
}
