package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadMetricTargetToken(t *testing.T) {
	write := func(content string) string {
		path := filepath.Join(t.TempDir(), "token")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if got, err := readMetricTargetToken(""); err != nil || got != "" {
		t.Errorf("no file = %q, %v, want no token", got, err)
	}
	if got, err := readMetricTargetToken(write("0123456789abcdef\n")); err != nil || got != "0123456789abcdef" {
		t.Errorf("a token = %q, %v", got, err)
	}
	if _, err := readMetricTargetToken(write("shortsecret\n")); err == nil || strings.Contains(err.Error(), "shortsecret") {
		t.Errorf("a short token: err = %v, want one without the content", err)
	}
	if _, err := readMetricTargetToken(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("a missing file was accepted")
	}
}
