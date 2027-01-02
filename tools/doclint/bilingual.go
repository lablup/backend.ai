package main

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/lablup/backend.ai/tools/internal/kdoc"
)

func headingStartPattern() *regexp.Regexp {
	return regexp.MustCompile(`^(#{1,6}) `)
}

func englishPath(sc *scope, koPath string) string {
	return strings.TrimSuffix(koPath, sc.spec.Documents.TranslationSuffix) + sc.spec.Documents.Extension
}

func headingCounts(sc *scope, path string) (map[int]int, error) {
	data, err := sc.read(path)
	if err != nil {
		return nil, err
	}
	lines := kdoc.SplitLines(string(data))
	if len(lines) > 0 && lines[0] == "---" {
		if at := slices.Index(lines[1:], "---"); at >= 0 {
			lines = lines[at+2:]
		}
	}
	counts := map[int]int{}
	fence, headingStart := fencePattern(), headingStartPattern()
	fenced := false
	for _, line := range lines {
		if fence.MatchString(line) {
			fenced = !fenced
		} else if !fenced {
			if match := headingStart.FindStringSubmatch(line); match != nil {
				counts[len(match[1])]++
			}
		}
	}
	return counts, nil
}

func formatCounts(counts map[int]int) string {
	levels := make([]int, 0, len(counts))
	for level := range counts {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	parts := make([]string, len(levels))
	for i, level := range levels {
		parts[i] = fmt.Sprintf("(%d, %d)", level, counts[level])
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func sameCounts(a, b map[int]int) bool {
	if len(a) != len(b) {
		return false
	}
	for level, count := range a {
		if b[level] != count {
			return false
		}
	}
	return true
}

// checkPairs validates the translations: an English file beside each, with the same number of
// headings at each level. A restricted run checks the pairs with a file among the changed.
func checkPairs(sc *scope, changed map[string]bool) ([]string, error) {
	koFiles, err := sc.listFiles(sc.pathspec(sc.spec.Documents.TranslationSuffix))
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, koPath := range koFiles {
		enPath := englishPath(sc, koPath)
		if sc.restricted() && !changed[koPath] && !changed[enPath] {
			continue
		}
		found, err := sc.has(enPath)
		if err != nil {
			return nil, err
		}
		if !found {
			problems = append(problems, fmt.Sprintf("%s: %s is missing", koPath, enPath))
			continue
		}
		koCounts, err := headingCounts(sc, koPath)
		if err != nil {
			return nil, err
		}
		enCounts, err := headingCounts(sc, enPath)
		if err != nil {
			return nil, err
		}
		if !sameCounts(koCounts, enCounts) {
			problems = append(problems, fmt.Sprintf("%s: headings differ from %s: %s and %s",
				koPath, enPath, formatCounts(koCounts), formatCounts(enCounts)))
		}
	}
	return problems, nil
}

// checkAddedKorean rejects Korean added to a document that is not a translation.
func checkAddedKorean(sc *scope) ([]string, error) {
	diff, err := git(sc.root, "diff", "--unified=0", "--no-color", sc.diffRange(),
		"--", sc.pathspec(sc.spec.Documents.Extension))
	suffix := sc.spec.Documents.TranslationSuffix
	if err != nil {
		return nil, err
	}
	var problems []string
	current := ""
	diffFile := diffFilePattern()
	for _, line := range strings.Split(diff, "\n") {
		if match := diffFile.FindStringSubmatch(line); match != nil {
			current = match[1]
		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") && sc.covers(current) &&
			!strings.HasSuffix(current, suffix) && sc.spec.Pairs.TranslationCharacters.MatchString(line) {
			problems = append(problems, fmt.Sprintf("%s: Korean added, move it to the %s file: %s",
				current, suffix, strings.TrimSpace(line[1:])))
		}
	}
	return problems, nil
}

// bodyAfterFrontMatter returns the document without its front matter, and whether it has one.
func bodyAfterFrontMatter(doc string) (string, bool) {
	const open, end = "---\n", "\n---\n"
	if !strings.HasPrefix(doc, open) {
		return doc, false
	}
	// The search starts at the newline of the opening line, so an empty front matter closes.
	rest := doc[len(open)-1:]
	at := strings.Index(rest, end)
	if at < 0 {
		return doc, false
	}
	return rest[at+len(end):], true
}

// frontMatterOnly reports whether a modified English document leaves nothing to translate: its
// translation has no front matter, and the body after the front matter is the same byte for byte.
func frontMatterOnly(sc *scope, partner, old, current string) (bool, error) {
	translation, err := sc.read(partner)
	if err != nil {
		return false, err
	}
	if _, has := bodyAfterFrontMatter(string(translation)); has {
		return false, nil
	}
	oldBody, _ := bodyAfterFrontMatter(old)
	currentBody, _ := bodyAfterFrontMatter(current)
	return oldBody == currentBody, nil
}

// oneSided is a changed document of a pair whose partner did not change.
type oneSided struct {
	path, partner string
	// modifiedEnglish marks a change that may be in the front matter only.
	modifiedEnglish bool
}

// frontMatterOnlyPaths returns the modified English documents among changes that
// frontMatterOnly accepts.
func frontMatterOnlyPaths(sc *scope, changes []oneSided) (map[string]bool, error) {
	var english []oneSided
	for _, change := range changes {
		if change.modifiedEnglish {
			english = append(english, change)
		}
	}
	if len(english) == 0 {
		return nil, nil
	}
	before, after := "HEAD", ""
	if sc.base != "" {
		base, err := git(sc.root, "merge-base", sc.base, "HEAD")
		if err != nil {
			return nil, err
		}
		before, after = strings.TrimSpace(base), "HEAD"
	}
	// A --worktree run reads the current version from the working tree.
	versions := []string{before, after}
	if sc.worktree {
		versions = versions[:1]
	}
	names := make([]string, 0, len(versions)*len(english))
	for _, change := range english {
		for _, version := range versions {
			names = append(names, version+":./"+change.path)
		}
	}
	contents, err := gitObjects(sc.root, names)
	if err != nil {
		return nil, err
	}
	paths := map[string]bool{}
	for i, change := range english {
		old, current := contents[len(versions)*i], ""
		if sc.worktree {
			data, err := sc.read(change.path)
			if err != nil {
				return nil, err
			}
			current = string(data)
		} else {
			current = contents[len(versions)*i+1]
		}
		same, err := frontMatterOnly(sc, change.partner, old, current)
		if err != nil {
			return nil, err
		}
		if same {
			paths[change.path] = true
		}
	}
	return paths, nil
}

// checkPairUpdates requires both files of a pair to change together. A newly added .ko.md is
// exempt, since it translates an English file that does not change. So is an English file whose
// change is in its front matter only (frontMatterOnly).
func checkPairUpdates(sc *scope) ([]string, error) {
	pathspec := sc.pathspec(sc.spec.Documents.Extension)
	changedList, err := gitLines(sc.root, "diff", "--name-only", sc.diffRange(), "--", pathspec)
	if err != nil {
		return nil, err
	}
	addedList, err := gitLines(sc.root, "diff", "--name-only", "--diff-filter=A", sc.diffRange(), "--", pathspec)
	if err != nil {
		return nil, err
	}
	modifiedList, err := gitLines(sc.root, "diff", "--name-only", "--diff-filter=M", sc.diffRange(), "--", pathspec)
	if err != nil {
		return nil, err
	}
	modified := map[string]bool{}
	for _, path := range modifiedList {
		modified[path] = true
	}
	changed := map[string]bool{}
	for _, path := range changedList {
		changed[path] = true
	}
	added := map[string]bool{}
	for _, path := range addedList {
		added[path] = true
	}
	sort.Strings(changedList)
	var changes []oneSided
	for _, path := range changedList {
		var partner string
		if strings.HasSuffix(path, sc.spec.Documents.TranslationSuffix) {
			if added[path] {
				continue
			}
			partner = englishPath(sc, path)
		} else {
			partner = strings.TrimSuffix(path, sc.spec.Documents.Extension) + sc.spec.Documents.TranslationSuffix
			found, err := sc.has(partner)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
		}
		if !changed[partner] && sc.covers(path) {
			english := !strings.HasSuffix(path, sc.spec.Documents.TranslationSuffix)
			changes = append(changes, oneSided{path, partner, english && modified[path]})
		}
	}
	frontMatter, err := frontMatterOnlyPaths(sc, changes)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, change := range changes {
		if !frontMatter[change.path] {
			problems = append(problems, fmt.Sprintf("%s: changed without %s", change.path, change.partner))
		}
	}
	return problems, nil
}

func runBilingual(sc *scope, out *report) error {
	changed, err := sc.changedSet()
	if err != nil {
		return err
	}
	problems, err := checkPairs(sc, changed)
	if err != nil {
		return err
	}
	if sc.diffing() {
		added, err := checkAddedKorean(sc)
		if err != nil {
			return err
		}
		updates, err := checkPairUpdates(sc)
		if err != nil {
			return err
		}
		problems = append(problems, added...)
		if sc.allowOneSide {
			for _, update := range updates {
				out.review(update)
			}
		} else {
			problems = append(problems, updates...)
		}
	}
	for _, problem := range problems {
		out.fail(problem)
	}
	return nil
}
