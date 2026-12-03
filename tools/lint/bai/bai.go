// Package bai is the golangci-lint module plugin `bai`: the analyzers of the code rules.
package bai

import (
	"github.com/golangci/plugin-module-register/register"
	"golang.org/x/tools/go/analysis"

	"github.com/lablup/backend.ai/tools/lint/rules"
)

type plugin struct{}

// New is the constructor golangci-lint calls with the settings of the linter.
func New(any) (register.LinterPlugin, error) {
	return plugin{}, nil
}

func (plugin) BuildAnalyzers() ([]*analysis.Analyzer, error) {
	return rules.All(), nil
}

func (plugin) GetLoadMode() string {
	return register.LoadModeTypesInfo
}
