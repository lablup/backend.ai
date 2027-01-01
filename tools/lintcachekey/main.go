// Command lintcachekey prints the hash of a golangci-lint config for the key of the CI result cache.
//
// Usage, from the repository root:
//
//	go run ./tools/lintcachekey .golangci.yml
//
// The hash leaves out linters.exclusions: golangci-lint saves the issues of a package before it
// applies the exclusions, so a result saved under other exclusions is still right. Every other
// value counts; comments, layout and the order of keys do not. It fails, printing nothing, when the
// file cannot be read or is not one YAML mapping.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

func main() {
	hash, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "lintcachekey:", err)
		os.Exit(1)
	}
	fmt.Println(hash)
}

func run(args []string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("usage: lintcachekey <golangci-lint config>")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return "", err
	}
	return configHash(data)
}

func configHash(data []byte) (string, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var config map[string]any
	if err := decoder.Decode(&config); err != nil {
		return "", fmt.Errorf("read the config: %w", err)
	}
	if len(config) == 0 {
		return "", errors.New("the config is empty")
	}
	var next yaml.Node
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) {
		return "", errors.New("the config has more than one YAML document")
	}
	if linters, ok := config["linters"].(map[string]any); ok {
		delete(linters, "exclusions")
	}
	kept, err := yaml.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("write the config: %w", err)
	}
	sum := sha256.Sum256(kept)
	return hex.EncodeToString(sum[:]), nil
}
