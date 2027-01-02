package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/tools/internal/kdoc"
)

// fenceLinePattern splits a fence line into its marker and the text after it.
func fenceLinePattern() *regexp.Regexp {
	return regexp.MustCompile("^\\s*(`{3,}|~{3,})(.*)$")
}

// unfencedLines returns line number to text, without the fenced blocks and their fences. A
// block ends at a fence of the same character, at least as long, with no text after it.
func unfencedLines(text string) map[int]string {
	fence := fenceLinePattern()
	return linesOutsideFences(text, fence, fence)
}

// linesOutsideFences is unfencedLines with its own pattern for an opening line, whose first
// group is the fence. The text of an opening line before the fence stays a line.
func linesOutsideFences(text string, opening, fence *regexp.Regexp) map[int]string {
	lines := map[int]string{}
	open := ""
	for i, line := range kdoc.SplitLines(text) {
		pattern := fence
		if open == "" {
			pattern = opening
		}
		match := pattern.FindStringSubmatch(line)
		switch {
		case open != "":
			if match != nil && strings.HasPrefix(match[1], open) && strings.TrimSpace(match[2]) == "" {
				open = ""
			}
		case match != nil && (match[1][0] != '`' || !strings.Contains(match[2], "`")):
			open = match[1]
			if before := line[:pattern.FindStringSubmatchIndex(line)[2]]; strings.TrimSpace(before) != "" {
				lines[i+1] = before
			}
		default:
			lines[i+1] = line
		}
	}
	return lines
}

// checkGuideLines reports the lines over the limit among numbers (nil for every line).
func checkGuideLines(sc *scope, rel string, numbers map[int]bool, out *report) error {
	data, err := sc.read(rel)
	if err != nil {
		return err
	}
	limit := *sc.spec.Guides.MaxLineChars
	lines := unfencedLines(string(data))
	for _, number := range slices.Sorted(maps.Keys(lines)) {
		if numbers != nil && !numbers[number] {
			continue
		}
		if count := utf8.RuneCountInString(lines[number]); count > limit {
			out.fail(fmt.Sprintf("%s:%d: line of %d chars, limit %d", rel, number, count, limit))
		}
	}
	return nil
}

func checkGuideFile(sc *scope, rel string, out *report) error {
	data, err := sc.read(rel)
	if err != nil {
		return err
	}
	if limit, count := *sc.spec.Guides.MaxFileChars, utf8.RuneCount(data); count > limit {
		out.fail(fmt.Sprintf("%s:1: %d chars, limit %d", rel, count, limit))
	}
	return nil
}

// guideLineNumbers returns the lines to check of each selected document: the added ones in a
// diffing run, and every line (nil) of a given file or of a run that compares nothing.
func guideLineNumbers(sc *scope, selected []string) (map[string]map[int]bool, error) {
	numbers := map[string]map[int]bool{}
	if !sc.diffing() {
		return numbers, nil
	}
	added, err := addedLines(sc)
	if err != nil {
		return nil, err
	}
	for _, rel := range selected {
		if !sc.worktree && slices.Contains(sc.files, rel) {
			continue
		}
		if numbers[rel] = added[rel]; numbers[rel] == nil {
			numbers[rel] = map[int]bool{}
		}
	}
	return numbers, nil
}

func runGuideChars(sc *scope, out *report) error {
	all, err := sc.allDocuments()
	if err != nil {
		return err
	}
	guides := sc.spec.Guides
	var candidates []string
	for _, rel := range all {
		if matchesAny(guides.Paths, rel) {
			candidates = append(candidates, rel)
		}
	}
	selected, err := sc.selected(candidates)
	if err != nil {
		return err
	}
	numbers, err := guideLineNumbers(sc, selected)
	if err != nil {
		return err
	}
	for _, rel := range selected {
		if guides.MaxFileChars != nil {
			if err := checkGuideFile(sc, rel, out); err != nil {
				return err
			}
		}
		if guides.MaxLineChars != nil {
			if err := checkGuideLines(sc, rel, numbers[rel], out); err != nil {
				return err
			}
		}
	}
	return nil
}
