// Package codemap names the data of the code structure figures (docs/architecture/code) and reads
// it with the shared package of the `layerimport` analyzer. tools/figure draws the figures; the
// rules of the data are in docs/architecture/AGENTS.md.
package codemap

import (
	"errors"
	"fmt"

	"github.com/lablup/devflow/lint/layers"
)

// Config is the configuration file of the data, relative to the module root.
const Config = "docs/architecture/code/config.yaml"

// Load reads the data of the configuration file config, relative to moduleRoot, and checks that
// it has the texts the figures draw.
func Load(moduleRoot, config string) (*layers.Map, error) {
	m, err := layers.Load(moduleRoot, config)
	if err != nil {
		return nil, err
	}
	var problems []error
	lacks := func(text map[string]string) bool { return text["en"] == "" || text["ko"] == "" }
	for _, f := range m.Files {
		if lacks(f.Title) {
			problems = append(problems, fmt.Errorf("%s: the title lacks a language", f.Path))
		}
	}
	for _, b := range m.Boxes {
		if lacks(b.Label) {
			problems = append(problems, fmt.Errorf("%s: box %s: the label lacks a language", b.File, b.ID))
		}
	}
	return m, errors.Join(problems...)
}
