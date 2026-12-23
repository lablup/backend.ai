package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	guidesHead = "guides:\n  paths:\n    - '(^|/)AGENTS\\.md$'\n"
	lineLimit  = "  max_line_chars: 10\n"
	fileLimit  = "  max_file_chars: 40\n"
)

func TestGuideCharsDiff(t *testing.T) {
	const old = "old long line 0\nshort\n"
	long := strings.Repeat("가", 11)
	added := "AGENTS.md:3: line of 11 chars, limit 10\n"
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"added long line", old + long + "\n", added},
		{"changed line", "old long line 0\n" + long + "\n", "AGENTS.md:2: line of 11 chars, limit 10\n"},
		{"Hangul is counted in characters", old + strings.Repeat("가", 10) + "\n", ""},
		{"CRLF is not counted", old + strings.Repeat("a", 10) + "\r\n", ""},
		{"old long line is not reported", old + "more\n", ""},
		{"removed line only", "old long line 0\n", ""},
		{"added in a code block", old + "```\n" + long + "\n```\n", ""},
		{"added outside the code block", old + "~~~\n~~~\n" + long + "\n", "AGENTS.md:5: line of 11 chars, limit 10\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRegistryRepo(t, docsSpec+guidesHead+lineLimit)
			writeFile(t, root, "AGENTS.md", old)
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "base")
			writeFile(t, root, "AGENTS.md", tt.content)
			gitIn(t, root, "add", ".")
			if out, failed := runCheck(t, root, "--staged"); out != tt.want || failed != (tt.want != "") {
				t.Errorf("--staged: failed=%v out=%q, want %q", failed, out, tt.want)
			}
			gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "change")
			if out, failed := runCheck(t, root, "--base", "HEAD~1"); out != tt.want || failed != (tt.want != "") {
				t.Errorf("--base: failed=%v out=%q, want %q", failed, out, tt.want)
			}
		})
	}
}

func TestGuideCharsStagedLineInExistingBlock(t *testing.T) {
	root := newRegistryRepo(t, docsSpec+guidesHead+lineLimit)
	writeFile(t, root, "AGENTS.md", "```\nx\n```\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "base")
	writeFile(t, root, "AGENTS.md", "```\nx\n"+strings.Repeat("a", 11)+"\n```\n")
	gitIn(t, root, "add", ".")
	if out, failed := runCheck(t, root, "--staged"); failed || out != "" {
		t.Fatalf("failed=%v out=%q", failed, out)
	}
}

func TestGuideChars(t *testing.T) {
	long := strings.Repeat("a", 11)
	// 45 characters with the line ends, one line over the line limit.
	content := "```\n" + strings.Repeat("b", 24) + "\n```\n" + long + "\n"
	fileProblem := "AGENTS.md:1: 45 chars, limit 40\n"
	lineProblem := "AGENTS.md:4: line of 11 chars, limit 10\n"
	tests := []struct {
		name    string
		limits  string
		content string
		want    string
	}{
		{"both limits", lineLimit + fileLimit, content, fileProblem + lineProblem},
		{"line limit only", lineLimit, content, lineProblem},
		{"file limit only", fileLimit, content, fileProblem},
		{"table, quote and frontmatter lines", lineLimit, "---\n" + long + "\n---\n> " + long + "\n| " + long + " |\n",
			"AGENTS.md:2: line of 11 chars, limit 10\nAGENTS.md:4: line of 13 chars, limit 10\nAGENTS.md:5: line of 15 chars, limit 10\n"},
		{"a shorter fence does not close", lineLimit, "````\n```\n" + long + "\n```\n````\n" + long + "\n",
			"AGENTS.md:6: line of 11 chars, limit 10\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRegistryRepo(t, docsSpec+guidesHead+tt.limits)
			writeFile(t, root, "AGENTS.md", tt.content)
			writeFile(t, root, "other.md", content)
			writeFile(t, root, "link/README.md", "x\n")
			if err := os.Symlink("../AGENTS.md", filepath.Join(root, "link", "AGENTS.md")); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{nil, {"--only", "guide-chars"}, {"AGENTS.md", "other.md"}} {
				if out, failed := runCheck(t, root, args...); !failed || out != tt.want {
					t.Errorf("%v: failed=%v out=%q, want %q", args, failed, out, tt.want)
				}
			}
		})
	}
}

func TestInvalidGuides(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"no limit", guidesHead, "needs max_line_chars or max_file_chars"},
		{"zero line limit", guidesHead + "  max_line_chars: 0\n", "guides.max_line_chars must be above 0"},
		{"negative file limit", guidesHead + "  max_file_chars: -1\n", "guides.max_file_chars must be above 0"},
		{"no paths", "guides:\n" + lineLimit, "missing value guides.paths"},
		{"empty paths", "guides:\n  paths: []\n" + lineLimit, "missing value guides.paths"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRegistryRepo(t, docsSpec+tt.spec)
			_, _, err := runWith([]string{"--root", root}, "")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
