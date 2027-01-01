package secretfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Read reads the section from a JSON file. An unknown key or a second value is an error.
// A key cannot come from an environment variable, so the file is the source.
func Read(path string) (secretcol.Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return secretcol.Config{}, fmt.Errorf("read the secret encryption config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c secretcol.Config
	if err := dec.Decode(&c); err != nil {
		return secretcol.Config{}, fmt.Errorf("parse the secret encryption config %s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return secretcol.Config{}, fmt.Errorf("parse the secret encryption config %s: %w", path, errors.New("text after the JSON value"))
	}
	return c, nil
}
