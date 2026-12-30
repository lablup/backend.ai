package app

import (
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint/servicedef"
)

// definitionDir is the directory of the service definitions in an image.
const definitionDir = "/etc/backend.ai/service-defs"

// loadDefinitions reads every *.json file of dir, keyed by the file name without the extension.
// A missing directory holds no definition. No file outside dir is read, through a link either.
func loadDefinitions(dir string) (map[string]servicedef.Definition, error) {
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return map[string]servicedef.Definition{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open the service definition directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	files, err := fs.Glob(root.FS(), "*.json")
	if err != nil {
		return nil, fmt.Errorf("list the service definitions: %w", err)
	}
	definitions := make(map[string]servicedef.Definition, len(files))
	for _, file := range files {
		definition, err := readDefinition(root, file)
		if err != nil {
			return nil, fmt.Errorf("service definition %q: %w", file, err)
		}
		definitions[definition.Name] = definition
	}
	return definitions, nil
}

func readDefinition(root *os.Root, file string) (servicedef.Definition, error) {
	info, err := root.Stat(file)
	if err != nil {
		return servicedef.Definition{}, err
	}
	// Opening a pipe would block.
	if !info.Mode().IsRegular() {
		return servicedef.Definition{}, fmt.Errorf("%w: not a regular file", servicedef.ErrInvalidDefinition)
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return servicedef.Definition{}, err
	}
	return servicedef.Parse(strings.TrimSuffix(file, ".json"), data)
}
