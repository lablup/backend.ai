package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// builderPackage is a package tools/dbtemplate is built from.
type builderPackage struct {
	Dir        string
	ImportPath string
	Standard   bool
	GoFiles    []string
	CgoFiles   []string
	EmbedFiles []string
	Module     *builderModule
}

// builderModule is the module of a builderPackage.
type builderModule struct {
	Path    string
	Version string
	Main    bool
	Replace *builderModule
}

// templateLine is the line of `dbtest.Uses` for what makes a template and the test binary does not
// contain: the files of the packages of this module that tools/dbtemplate is built from, the rows
// of dbtest/seed/minimum among them, and the versions of the other modules. The migrations are left
// out, as the other lines stand for them.
func templateLine(ctx context.Context, root, module string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-deps",
		"-json=Dir,ImportPath,Standard,GoFiles,CgoFiles,EmbedFiles,Module", "./tools/dbtemplate")
	cmd.Dir = root
	// One platform, so every machine writes the same line.
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go list tools/dbtemplate: %w", err)
	}
	var inputs []string
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p builderPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return "", fmt.Errorf("go list tools/dbtemplate: %w", err)
		}
		lines, err := p.inputs(module + "/migrations")
		if err != nil {
			return "", err
		}
		inputs = append(inputs, lines...)
	}
	slices.Sort(inputs)
	sum := sha256.New()
	for _, line := range slices.Compact(inputs) {
		_, _ = fmt.Fprintln(sum, line)
	}
	return "template " + hex.EncodeToString(sum.Sum(nil)), nil
}

// inputs returns what the package adds to the builder: its module version when it is of another
// module, a hash per file when it is of this one, nothing for the standard library and skipped.
func (p builderPackage) inputs(skipped string) ([]string, error) {
	if p.Standard || p.Module == nil || p.ImportPath == skipped {
		return nil, nil
	}
	if !p.Module.Main {
		m := p.Module
		line := m.Path + "@" + m.Version
		if m.Replace != nil {
			line += " => " + m.Replace.Path + "@" + m.Replace.Version
		}
		return []string{line}, nil
	}
	var out []string
	for _, name := range slices.Concat(p.GoFiles, p.CgoFiles, p.EmbedFiles) {
		data, err := os.ReadFile(filepath.Join(p.Dir, name))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		out = append(out, p.ImportPath+"/"+name+" "+hex.EncodeToString(sum[:]))
	}
	return out, nil
}
