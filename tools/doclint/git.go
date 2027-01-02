package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// indexVariable names the index file git reads.
const indexVariable = "GIT_INDEX_FILE"

func hunkPattern() *regexp.Regexp {
	return regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)
}

func diffFilePattern() *regexp.Regexp {
	return regexp.MustCompile(`^\+\+\+ b/(.+)$`)
}

func git(root string, args ...string) (string, error) {
	return gitInput(root, "", args...)
}

// gitInput runs git with input on its standard input.
func gitInput(root, input string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.quotePath=false"}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func gitLines(root string, args ...string) ([]string, error) {
	out, err := git(root, args...)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// gitObjects returns the content of each named object, in order, read by one git process.
func gitObjects(root string, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := gitInput(root, strings.Join(names, "\n")+"\n", "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	contents := make([]string, len(names))
	for i, name := range names {
		// A found object answers "<object> <type> <size>", the content and a newline.
		header, rest, _ := strings.Cut(out, "\n")
		fields := strings.Fields(header)
		size := -1
		if len(fields) == 3 {
			if n, err := strconv.Atoi(fields[2]); err == nil {
				size = n
			}
		}
		if size < 0 || size >= len(rest) {
			return nil, fmt.Errorf("git cat-file: cannot read %s: %s", name, header)
		}
		contents[i], out = rest[:size], rest[size+1:]
	}
	return contents, nil
}

// worktreeHead returns HEAD, or the empty tree in a repository without a commit.
func worktreeHead(root string) (string, error) {
	if _, err := git(root, "rev-parse", "-q", "--verify", "HEAD^{commit}"); err == nil {
		return "HEAD", nil
	}
	out, err := git(root, "hash-object", "-t", "tree", "--stdin")
	return strings.TrimSpace(out), err
}

// useWorktreeIndex points git at a copy of the index that also lists the untracked files, with
// no content (add --intent-to-add), so that a diff against HEAD covers them and finds renames.
// The returned function restores the environment.
func useWorktreeIndex(root string) (restore func(), err error) {
	out, err := git(root, "rev-parse", "--git-path", "index")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(resolve(root, strings.TrimSuffix(out, "\n")))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "doclint")
	if err != nil {
		return nil, err
	}
	previous, set := os.LookupEnv(indexVariable)
	restore = func() {
		if set {
			_ = os.Setenv(indexVariable, previous)
		} else {
			_ = os.Unsetenv(indexVariable)
		}
		_ = os.RemoveAll(dir)
	}
	index := filepath.Join(dir, "index")
	if data != nil {
		err = os.WriteFile(index, data, 0o600)
	}
	if err == nil {
		err = os.Setenv(indexVariable, index)
	}
	if err == nil {
		err = addUntracked(root)
	}
	if err != nil {
		restore()
		return nil, err
	}
	return restore, nil
}

func addUntracked(root string) error {
	out, err := git(root, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	var paths strings.Builder
	for path := range strings.SplitSeq(out, "\x00") {
		// A path ending in a slash is a nested repository.
		if path != "" && !strings.HasSuffix(path, "/") {
			paths.WriteString(path + "\x00")
		}
	}
	if paths.Len() == 0 {
		return nil
	}
	_, err = gitInput(root, paths.String(), "--literal-pathspecs", "add", "--intent-to-add",
		"--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

// changedFiles returns the changed documents, without the deleted ones.
func changedFiles(sc *scope) ([]string, error) {
	return gitLines(sc.root, "diff", "--name-only", "--diff-filter=d", sc.diffRange(), "--", sc.pathspec(sc.spec.Documents.Extension))
}

// addedLines returns the line numbers added to each changed document.
func addedLines(sc *scope) (map[string]map[int]bool, error) {
	diff, err := git(sc.root, "diff", "--unified=0", "--no-color", "--diff-filter=d", sc.diffRange(),
		"--", sc.pathspec(sc.spec.Documents.Extension))
	if err != nil {
		return nil, err
	}
	added := map[string]map[int]bool{}
	current := ""
	diffFile, hunk := diffFilePattern(), hunkPattern()
	for _, line := range strings.Split(diff, "\n") {
		if match := diffFile.FindStringSubmatch(line); match != nil {
			current = match[1]
		} else if match := hunk.FindStringSubmatch(line); match != nil {
			first, _ := strconv.Atoi(match[1])
			count := 1
			if match[2] != "" {
				count, _ = strconv.Atoi(match[2])
			}
			if !sc.covers(current) {
				continue
			}
			if added[current] == nil {
				added[current] = map[int]bool{}
			}
			for n := first; n < first+count; n++ {
				added[current][n] = true
			}
		}
	}
	return added, nil
}
