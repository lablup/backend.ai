package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/tools/internal/spec"
)

const rulesSpec = docsSpec + `rules:
  generated:
    begin: '<!-- BEGIN'
    end: '<!-- END'
  limits:
    - paths: ['(^|/)AGENTS\.md$']
      max_rule_chars: 120
      notice_file_chars: 400
      max_file_chars: 600
    - paths: ['^rules/']
      max_rule_chars: 10
      notice_file_chars: 50
    - paths: ['^rules/', '^docs/']
      max_rule_chars: 5
`

const (
	overRule   = "AGENTS.md:%d: rule of %d chars, limit 120: split the rule or move the reason out\n"
	overAdvice = "shorten the document or move a part of it out\n"
)

// ruleModes runs the change of the working tree against HEAD in each comparing mode and
// checks that all report want. A line without "review:" in want makes the run fail.
func ruleModes(t *testing.T, root, want string) {
	t.Helper()
	failed := false
	for line := range strings.Lines(want) {
		failed = failed || !strings.HasPrefix(line, "review:")
	}
	expect := func(args ...string) {
		t.Helper()
		if out, got := runCheck(t, root, args...); got != failed || out != want {
			t.Errorf("%v: failed=%v out=%q, want %q", args, got, out, want)
		}
	}
	expect("--worktree")
	gitIn(t, root, "add", "-A")
	expect("--staged")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "change")
	expect("--base", "HEAD~1")
}

func commitAll(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		writeFile(t, root, rel, content)
	}
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "base")
}

func TestRuleCharsNewRules(t *testing.T) {
	long := strings.Repeat("a", 121)
	split := strings.Repeat("a", 60) + "\n  " + strings.Repeat("b", 60)
	kept := "- " + strings.Repeat("k", 130) + "\n"
	old := "# T\n\n" + kept + "- short\n"
	tests := []struct {
		name  string
		after string
		want  string
	}{
		{"added", old + "- " + long + "\n", fmt.Sprintf(overRule, 5, 121)},
		{"added on two lines", old + "- " + split + "\n", fmt.Sprintf(overRule, 5, 121)},
		{"another line changed", "# T\n\n" + kept + "- other\n", ""},
		{"wrapped again and moved", "# T\n\n- short\n- " + strings.Repeat("k", 130) + "\n", ""},
		{"changed long rule", "# T\n\n- " + strings.Repeat("k", 131) + "\n- short\n", fmt.Sprintf(overRule, 3, 131)},
		{"at the limit", old + "- " + strings.Repeat("가", 120) + "\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRegistryRepo(t, rulesSpec)
			commitAll(t, root, map[string]string{"AGENTS.md": old})
			writeFile(t, root, "AGENTS.md", tt.after)
			ruleModes(t, root, tt.want)
		})
	}
}

func TestRuleCharsRenameAndNewFile(t *testing.T) {
	content := "- " + strings.Repeat("a", 130) + "\n- two\n- three\n"
	t.Run("renamed only", func(t *testing.T) {
		root := newRegistryRepo(t, rulesSpec)
		commitAll(t, root, map[string]string{"a/AGENTS.md": content})
		writeFile(t, root, "b/AGENTS.md", content)
		if err := os.Remove(filepath.Join(root, "a", "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		ruleModes(t, root, "")
	})
	t.Run("new file", func(t *testing.T) {
		root := newRegistryRepo(t, rulesSpec)
		commitAll(t, root, nil)
		writeFile(t, root, "AGENTS.md", content)
		ruleModes(t, root, fmt.Sprintf(overRule, 1, 130))
	})
}

func TestRuleCharsGrowth(t *testing.T) {
	// body returns a document of size characters in short rules.
	body := func(size int) string {
		return strings.Repeat("- abcdefg\n", size/10)
	}
	review := func(size int) string {
		return fmt.Sprintf("review: AGENTS.md:1: %d chars, over 400: "+overAdvice, size)
	}
	tests := []struct {
		name          string
		before, after int
		want          string
	}{
		{"under the notice", 300, 400, ""},
		{"passes the notice", 400, 410, "AGENTS.md:1: 410 chars, over 400: " + overAdvice},
		{"grows within the limit", 410, 600, review(600)},
		{"grows past the limit", 590, 610, "AGENTS.md:1: 610 chars, limit 600, up from 590: " +
			"do not add to the document, move a part of it out\n"},
		{"shrinks past the limit", 700, 650, review(650)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRegistryRepo(t, rulesSpec)
			commitAll(t, root, map[string]string{"AGENTS.md": body(tt.before)})
			writeFile(t, root, "AGENTS.md", body(tt.after))
			ruleModes(t, root, tt.want)
		})
	}
}

func TestRuleCharsEntries(t *testing.T) {
	root := newRegistryRepo(t, rulesSpec)
	commitAll(t, root, nil)
	writeFile(t, root, "docs/a.md", "123456\n")
	writeFile(t, root, "rules/a.md", strings.Repeat("- 12345678901\n", 100))
	writeFile(t, root, "other.md", strings.Repeat("a", 900)+"\n")
	want := "docs/a.md:1: rule of 6 chars, limit 5: split the rule or move the reason out\n"
	for line := 1; line <= 100; line++ {
		want += fmt.Sprintf("rules/a.md:%d: rule of 11 chars, limit 10: split the rule or move the reason out\n", line)
	}
	// The second entry has no max_file_chars.
	want += "rules/a.md:1: 1400 chars, over 50: " + overAdvice
	ruleModes(t, root, want)
}

func TestRuleCharsWithoutComparison(t *testing.T) {
	root := newRegistryRepo(t, rulesSpec)
	commitAll(t, root, map[string]string{"AGENTS.md": "- " + strings.Repeat("a", 500) + "\n"})
	want := "review: AGENTS.md:1: 503 chars, over 400: " + overAdvice
	for _, args := range [][]string{nil, {"AGENTS.md"}, {"--only", "rule-chars"}} {
		if out, failed := runCheck(t, root, args...); failed || out != want {
			t.Errorf("%v: failed=%v out=%q, want %q", args, failed, out, want)
		}
	}
}

func TestRuleReader(t *testing.T) {
	pattern := func(source string) spec.Pattern {
		return spec.Pattern{Regexp: regexp.MustCompile(source)}
	}
	reader := newRuleReader(&spec.GeneratedBlock{Begin: pattern("BEGIN"), End: pattern("END")})
	tests := []struct {
		name    string
		content string
		want    []rule
	}{
		{"items and children", "- one\n  two\n  - child\n+ three\n1) four\n",
			[]rule{{1, "one two"}, {3, "child"}, {4, "three"}, {5, "four"}}},
		{"paragraph in an item", "- one\n\n  two\n", []rule{{1, "one"}, {3, "two"}}},
		{"quote", "> one\n> two\n>\n> three\n", []rule{{1, "one two"}, {4, "three"}}},
		{"number in a paragraph", "in\n2027. it ends\n", []rule{{1, "in 2027. it ends"}}},
		{"not counted", "---\nname: x\n---\n# Title\nSetext\n===\n***\n<!-- a\nb -->\n[a]: http://x.test\n", nil},
		{"comment inside a line", "a <!-- b --> c `<!--` d\n", []rule{{1, "a c `\ue002!--` d"}}},
		{"code blocks", "```\nx\n```\n\n    indented\n\n- item\n\n  ~~~\n  y\n  ~~~\n\n      code\n",
			[]rule{{7, "item"}}},
		{"generated block", "a\n<!-- BEGIN -->\n- long\n<!-- END -->\nb\n", []rule{{1, "a"}, {5, "b"}}},
		{"link addresses", "[the link](http://x.test/(a)) ![img](a.png \"t\") [ref][r] <https://x.test> at https://x.test/p.\n",
			[]rule{{1, "the link img ref at ."}}},
		{"table", "| a | b \\| c | `d|e` |\n|---|:-:|---|\n| f |\n", []rule{
			{1, "a"}, {1, "b \ue000 c"}, {1, "`d\ue000e`"}, {3, "f"}}},
		{"code block on a list marker", "- ```bash\n  ls\n  ```\n1. ~~~sh\n   ls\n   ~~~\nafter\n", []rule{{7, "after"}}},
		{"nested list marker with a code block", "- a\n  - ```\n    x\n    ```\n\n    more\n", []rule{{1, "a"}, {6, "more"}}},
		{"a fence with a marker does not close", "```\n- ```\nx\n```\nafter\n", []rule{{5, "after"}}},
		{"link definitions", "[a]: http://x.test \"t\"\n[b]: <u> (t)\n[주의]: 긴 글 입니다\n", []rule{{3, "[주의]: 긴 글 입니다"}}},
		{"text after a quote in a list item", "- item\n\n  > quoted\n\n    more\n", []rule{{1, "item"}, {3, "quoted"}, {5, "more"}}},
		{"code after a quote outside a list", "- item\n\n> quoted\n\n    code\n", []rule{{1, "item"}, {3, "quoted"}}},
		{"table without leading pipes", "a | b\n--|--\nc | d\n", []rule{{1, "a"}, {1, "b"}, {3, "c"}, {3, "d"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := reader.read(tt.content).rules; !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
	if got := reader.read("ab\n<!-- BEGIN -->\nxxxx\n<!-- END -->\n```\nc\n```\n").chars; got != 13 {
		t.Errorf("chars = %d, want 13", got)
	}
}

func TestRuleCharsWorktreeFiles(t *testing.T) {
	long := "- " + strings.Repeat("a", 121) + "\n"
	root := newRegistryRepo(t, rulesSpec+"guides:\n  paths: ['x']\n  max_line_chars: 300\n"+wordsTail)
	commitAll(t, root, map[string]string{"AGENTS.md": "x\n", "a/AGENTS.md": "x\n", "old.md": "We refuse it.\n"})
	writeFile(t, root, "AGENTS.md", "x\n"+long)
	writeFile(t, root, "a/AGENTS.md", "x\nWe refuse it.\n")
	writeFile(t, root, "new.md", "We refuse it.\n")
	if err := os.Symlink("AGENTS.md", filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	long121 := fmt.Sprintf(overRule, 2, 121)
	tests := []struct {
		files []string
		want  string
	}{
		{nil, refused("a/AGENTS.md", 2) + refused("new.md", 1) + long121},
		{[]string{"new.md"}, refused("new.md", 1)},
		{[]string{"old.md"}, ""},
		{[]string{"CLAUDE.md"}, long121},
		{[]string{"CLAUDE.md", "AGENTS.md"}, long121},
	}
	for _, tt := range tests {
		out, failed := runCheck(t, root, append([]string{"--worktree"}, tt.files...)...)
		if out != tt.want || failed != (tt.want != "") {
			t.Errorf("%v: failed=%v out=%q, want %q", tt.files, failed, out, tt.want)
		}
	}
	if _, set := os.LookupEnv(indexVariable); set {
		t.Errorf("%s is left set", indexVariable)
	}
}

func TestSymlinkOutsideRoot(t *testing.T) {
	root := newRegistryRepo(t, docsSpec+wordsTail)
	target := filepath.Join(t.TempDir(), "out.md")
	if err := os.WriteFile(target, []byte("We refuse it.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if out, failed := runCheck(t, root, "link.md"); !failed || out != refused("link.md", 1) {
		t.Errorf("failed=%v out=%q", failed, out)
	}
}

func TestWorktreeWithoutCommit(t *testing.T) {
	root := newRegistryRepo(t, rulesSpec)
	writeFile(t, root, "AGENTS.md", "- "+strings.Repeat("a", 121)+"\n")
	want := fmt.Sprintf(overRule, 1, 121)
	if out, failed := runCheck(t, root, "--worktree"); !failed || out != want {
		t.Errorf("failed=%v out=%q, want %q", failed, out, want)
	}
}

func TestWorktreeBilingual(t *testing.T) {
	root := newRegistryRepo(t, docsSpec+"pairs:\n  translation_characters: '[가-힣]'\n")
	commitAll(t, root, map[string]string{"a.md": "# A\n", "a.ko.md": "# 가\n"})
	writeFile(t, root, "a.md", "# A\n\nMore.\n")
	writeFile(t, root, "b.md", "한글\n")
	ruleModes(t, root, "b.md: Korean added, move it to the .ko.md file: 한글\na.md: changed without a.ko.md\n")
}

func TestWorktreeExcludes(t *testing.T) {
	root := newRegistryRepo(t, rulesSpec)
	for _, args := range [][]string{{"--staged"}, {"--base", "HEAD"}, {"--stdin"}} {
		_, _, err := runWith(append([]string{"--root", root, "--worktree"}, args...), "")
		if err == nil || !strings.Contains(err.Error(), "--worktree") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	entry := "rules:\n  limits:\n    - paths: ['x']\n"
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"no value", entry, "needs max_rule_chars or notice_file_chars"},
		{"zero", entry + "      max_rule_chars: 0\n", "max_rule_chars must be above 0"},
		{"max without notice", entry + "      max_file_chars: 10\n", "needs a smaller notice_file_chars"},
		{"max not above notice", entry + "      notice_file_chars: 10\n      max_file_chars: 10\n",
			"needs a smaller notice_file_chars"},
		{"empty paths", "rules:\n  limits:\n    - paths: []\n      max_rule_chars: 1\n", "missing value rules.limits[0].paths"},
		{"generated without end", "rules:\n  generated:\n    begin: 'a'\n" + strings.TrimPrefix(entry, "rules:\n") +
			"      max_rule_chars: 1\n", "rules.generated needs begin and end"},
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
