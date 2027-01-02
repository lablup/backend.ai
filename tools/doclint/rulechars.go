package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/tools/internal/spec"
)

func runRuleChars(sc *scope, out *report) error {
	all, err := sc.allDocuments()
	if err != nil {
		return err
	}
	var candidates []string
	for _, rel := range all {
		if _, ok := ruleLimit(sc.spec.Rules, rel); ok {
			candidates = append(candidates, rel)
		}
	}
	selected, err := sc.selected(candidates)
	if err != nil {
		return err
	}
	var previous map[string]string
	if sc.diffing() {
		if previous, err = previousDocuments(sc, selected); err != nil {
			return err
		}
	}
	reader := newRuleReader(sc.spec.Rules.Generated)
	for _, rel := range selected {
		data, err := sc.read(rel)
		if err != nil {
			return err
		}
		limit, _ := ruleLimit(sc.spec.Rules, rel)
		current := reader.read(string(data))
		if !sc.diffing() {
			if notice := limit.NoticeFileChars; notice != nil && current.chars > *notice {
				out.review(overNotice(rel, current.chars, *notice))
			}
			continue
		}
		// A document without a previous one compares with the empty document.
		old := reader.read(previous[rel])
		checkRules(rel, limit, [2]ruleDocument{old, current}, out)
		checkGrowth(rel, limit, [2]int{old.chars, current.chars}, out)
	}
	return nil
}

// ruleLimit returns the first entry whose paths match the document.
func ruleLimit(rules *spec.Rules, rel string) (spec.RuleLimit, bool) {
	for _, limit := range rules.Limits {
		if matchesAny(limit.Paths, rel) {
			return limit, true
		}
	}
	return spec.RuleLimit{}, false
}

// checkRules fails for a rule over the limit whose text the previous document does not have.
// documents holds the previous and the current one.
func checkRules(rel string, limit spec.RuleLimit, documents [2]ruleDocument, out *report) {
	if limit.MaxRuleChars == nil {
		return
	}
	known := map[string]bool{}
	for _, r := range documents[0].rules {
		known[r.text] = true
	}
	for _, r := range documents[1].rules {
		if count := utf8.RuneCountInString(r.text); count > *limit.MaxRuleChars && !known[r.text] {
			out.fail(fmt.Sprintf("%s:%d: rule of %d chars, limit %d: split the rule or move the reason out",
				rel, r.line, count, *limit.MaxRuleChars))
		}
	}
}

func overNotice(rel string, count, notice int) string {
	return fmt.Sprintf("%s:1: %d chars, over %d: shorten the document or move a part of it out", rel, count, notice)
}

// checkGrowth checks the characters of a document, chars holding the previous and the current.
func checkGrowth(rel string, limit spec.RuleLimit, chars [2]int, out *report) {
	old, current := chars[0], chars[1]
	notice, highest := limit.NoticeFileChars, limit.MaxFileChars
	switch {
	case notice == nil || current <= *notice:
	case old <= *notice:
		out.fail(overNotice(rel, current, *notice))
	case highest != nil && current > *highest && current > old:
		out.fail(fmt.Sprintf("%s:1: %d chars, limit %d, up from %d: do not add to the document, move a part of it out",
			rel, current, *highest, old))
	default:
		out.review(overNotice(rel, current, *notice))
	}
}

// previousDocuments returns the previous content of each document that has one: at the merge
// base with --base, else at HEAD, under the path before a rename.
func previousDocuments(sc *scope, paths []string) (map[string]string, error) {
	revision := "HEAD"
	if sc.base != "" {
		base, err := git(sc.root, "merge-base", sc.base, "HEAD")
		if err != nil {
			return nil, err
		}
		revision = strings.TrimSpace(base)
	} else if _, err := git(sc.root, "rev-parse", "-q", "--verify", "HEAD^{commit}"); err != nil {
		return map[string]string{}, nil // The first commit.
	}
	tracked, err := gitLines(sc.root, "ls-tree", "-r", "--name-only", revision)
	if err != nil {
		return nil, err
	}
	exists := map[string]bool{}
	for _, path := range tracked {
		exists[path] = true
	}
	renames, err := gitLines(sc.root, "diff", "--name-status", "--find-renames", "--diff-filter=R", sc.diffRange(),
		"--", sc.pathspec(sc.spec.Documents.Extension))
	if err != nil {
		return nil, err
	}
	before := map[string]string{}
	for _, line := range renames {
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			before[fields[2]] = fields[1]
		}
	}
	var found, names []string
	for _, path := range paths {
		old := path
		if from, ok := before[path]; ok {
			old = from
		}
		if exists[old] {
			found = append(found, path)
			names = append(names, revision+":./"+old)
		}
	}
	contents, err := gitObjects(sc.root, names)
	if err != nil {
		return nil, err
	}
	previous := map[string]string{}
	for i, path := range found {
		previous[path] = contents[i]
	}
	return previous, nil
}

// rule is a list item, a paragraph or a table cell: its first line and its counted text.
type rule struct {
	line int
	text string
}

type ruleDocument struct {
	rules []rule
	// chars counts the document without its generated blocks.
	chars int
}

// ruleReader splits a Markdown document into rules.
type ruleReader struct {
	generated                                  *spec.GeneratedBlock
	quote, item, heading, underline, thematic  *regexp.Regexp
	definition, divider, link, reference, auto *regexp.Regexp
	address, codeSpan, opening, fence          *regexp.Regexp
}

func newRuleReader(generated *spec.GeneratedBlock) ruleReader {
	return ruleReader{
		generated: generated,
		quote:     regexp.MustCompile(`^ {0,3}(?:> ?)+`),
		item:      regexp.MustCompile(`^( *)([-*+]|\d{1,9}[.)])(?: +|$)(?:\[[ xX]\](?: +|$))?`),
		heading:   regexp.MustCompile(`^ {0,3}#{1,6}(?:\s|$)`),
		underline: regexp.MustCompile(`^ {0,3}(?:=+|-+) *$`),
		thematic:  regexp.MustCompile(`^ {0,3}(?:(?:\* *){3,}|(?:- *){3,}|(?:_ *){3,})$`),
		// A footnote ([^1]: ...) is text.
		// Nothing but a title follows the address of a link definition.
		definition: regexp.MustCompile(`^ {0,3}\[[^\]^][^\]]*\]:\s*(?:<[^<>]*>|\S+)(?:\s+(?:"[^"]*"|'[^']*'|\([^()]*\)))?\s*$`),
		divider:    regexp.MustCompile(`^\s*:?-+:?\s*(?:\|\s*(?::?-+:?)?\s*)+$`),
		link:       regexp.MustCompile(`!?\[((?:[^\[\]]|\[[^\[\]]*\])*)\]\((?:<[^<>]*>|(?:[^()\s]|\([^()\s]*\))*)(?:\s+(?:"[^"]*"|'[^']*'))?\)`),
		reference:  regexp.MustCompile(`!?\[([^\[\]]*)\]\[[^\[\]]*\]`),
		auto:       regexp.MustCompile(`<[a-zA-Z][a-zA-Z0-9+.-]+:[^<>\s]*>`),
		address:    regexp.MustCompile(`https?://[^\s<>"` + "`" + `]*[^\s<>"` + "`" + `.,;:!?)\]]`),
		codeSpan:   codeSpanPattern(),
		// A code block may open on the line of a list marker.
		opening: regexp.MustCompile("^\\s*(?:(?:[-*+]|\\d{1,9}[.)])\\s+(?:\\[[ xX]\\]\\s+)?)*(`{3,}|~{3,})(.*)$"),
		fence:   fenceLinePattern(),
	}
}

// escapedPipe holds a pipe that does not separate table cells.
const escapedPipe = "\ue000"

// maskSpan holds the characters of a code span that are not Markdown there as private-use
// characters, one for one.
func maskSpan(span string) string {
	return strings.NewReplacer("[", "\ue001", "<", "\ue002", "|", escapedPipe, "://", "\ue003//").Replace(span)
}

// withoutGenerated returns the lines, those of each closed generated block blanked, and the
// characters of the other lines.
func (r ruleReader) withoutGenerated(text string) ([]string, int) {
	lines := strings.SplitAfter(text, "\n")
	chars := utf8.RuneCountInString(text)
	matches := func(pattern spec.Pattern, line string) bool {
		return pattern.MatchString(strings.TrimRight(line, "\r\n"))
	}
	begin := -1
	for i := 0; r.generated != nil && i < len(lines); i++ {
		switch {
		case begin < 0:
			if matches(r.generated.Begin, lines[i]) {
				begin = i
			}
		case matches(r.generated.End, lines[i]):
			for ; begin <= i; begin++ {
				chars -= utf8.RuneCountInString(lines[begin])
				lines[begin] = ""
			}
			begin = -1
		}
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r\n")
	}
	return lines, chars
}

// ruleParser is the state between the lines of one document.
type ruleParser struct {
	reader ruleReader
	rules  []rule
	// open holds the lines of the rule being read, from line start.
	open  []string
	start int
	// listed marks an open rule that is a list item.
	listed bool
	// offsets are the content columns of the enclosing list items.
	offsets []int
	// outer holds the offsets around the open quote.
	outer   []int
	depth   int
	blank   bool
	table   bool
	comment bool
}

func (r ruleReader) read(text string) ruleDocument {
	lines, chars := r.withoutGenerated(text)
	// margins are the columns of the quote markers.
	depths, margins := make([]int, len(lines)), make([]int, len(lines))
	for i, line := range lines {
		line = strings.ReplaceAll(line, "\t", "    ")
		marker := r.quote.FindString(line)
		depths[i], lines[i] = strings.Count(marker, ">"), line[len(marker):]
		margins[i] = len(marker) - len(strings.TrimLeft(marker, " "))
	}
	if len(lines) > 0 && lines[0] == "---" {
		for i := 1; i < len(lines); i++ {
			if lines[i] == "---" {
				clear(lines[:i+1])
				break
			}
		}
	}
	unfenced := linesOutsideFences(strings.Join(lines, "\n"), r.opening, r.fence)
	p := &ruleParser{reader: r, blank: true}
	for i := range lines {
		line, ok := unfenced[i+1]
		if !ok {
			p.close()
			p.table = false
			continue
		}
		p.enterQuote(depths[i], margins[i])
		p.add(i+1, depths[i], line)
	}
	p.close()
	return ruleDocument{rules: p.rules, chars: chars}
}

// stripComments removes the HTML comments of a line, outside its code spans.
func (p *ruleParser) stripComments(line string) string {
	var kept strings.Builder
	for {
		if p.comment {
			_, after, found := strings.Cut(line, "-->")
			if !found {
				return kept.String()
			}
			line, p.comment = after, false
		}
		masked := p.reader.codeSpan.ReplaceAllStringFunc(line, func(span string) string {
			return strings.Repeat("_", len(span))
		})
		at := strings.Index(masked, "<!--")
		if at < 0 {
			kept.WriteString(line)
			return kept.String()
		}
		kept.WriteString(line[:at])
		line, p.comment = line[at+len("<!--"):], true
	}
}

// enterQuote sets the list items apart on entering a quote, whose indentation is its own, and
// takes them back on leaving it.
func (p *ruleParser) enterQuote(depth, margin int) {
	switch {
	case p.depth == 0 && depth > 0:
		p.popOffsets(margin)
		p.outer, p.offsets = p.offsets, nil
	case p.depth > 0 && depth == 0:
		p.offsets = p.outer
	}
}

// popOffsets drops the list items whose content starts right of the column.
func (p *ruleParser) popOffsets(column int) {
	for len(p.offsets) > 0 && p.offsets[len(p.offsets)-1] > column {
		p.offsets = p.offsets[:len(p.offsets)-1]
	}
}

// indentedCode reports whether a line after a blank one is in an indented code block.
func (p *ruleParser) indentedCode(indent int) bool {
	p.popOffsets(indent)
	base := 0
	if len(p.offsets) > 0 {
		base = p.offsets[len(p.offsets)-1]
	}
	const codeIndent = 4
	return indent >= base+codeIndent
}

func (p *ruleParser) add(number, depth int, raw string) {
	line := p.stripComments(raw)
	text := strings.TrimSpace(line)
	deeper := depth > p.depth
	p.depth = depth
	if text == "" {
		p.close()
		// A line holding a comment only is not a blank line: it starts no code block.
		p.blank, p.table = p.blank || strings.TrimSpace(raw) == "", false
		return
	}
	if deeper {
		p.close()
		p.blank, p.table = true, false
	}
	afterBlank := p.blank
	p.blank = false
	if afterBlank && p.indentedCode(len(line)-len(strings.TrimLeft(line, " "))) {
		p.blank = true
		return
	}
	if !p.tableLine(number, line) {
		p.textLine(number, line)
	}
}

// tableLine reads a line of a table, and reports whether it is one. A table without leading
// pipes starts at the divider under its header.
func (p *ruleParser) tableLine(number int, line string) bool {
	text := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(text, "|") || p.table && strings.Contains(text, "|"):
		p.close()
		if !tableDividerPattern().MatchString(line) {
			p.cells(number, text)
		}
	case len(p.open) == 1 && strings.Contains(p.open[0], "|") && strings.Contains(text, "|") && p.reader.divider.MatchString(text):
		header, at := p.open[0], p.start
		p.open, p.listed = nil, false
		p.cells(at, header)
	default:
		p.table = false
		return false
	}
	p.table = true
	return true
}

func (p *ruleParser) textLine(number int, line string) {
	r := p.reader
	switch {
	case len(p.open) > 0 && !p.listed && r.underline.MatchString(line):
		p.open = nil // The open paragraph is a heading.
		return
	case r.heading.MatchString(line) || r.thematic.MatchString(line) || r.definition.MatchString(line):
		p.close()
		return
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), `\`))
	if match := r.item.FindStringSubmatch(line); match != nil && p.startsItem(match[2]) {
		p.close()
		p.popOffsets(len(match[1]))
		p.offsets = append(p.offsets, len(match[1])+len(match[2])+1)
		first := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[len(match[0]):]), `\`))
		p.open, p.start, p.listed = []string{first}, number, true
		return
	}
	if len(p.open) == 0 {
		p.start = number
	}
	p.open = append(p.open, text)
}

// startsItem reports whether the marker starts a list item here: an ordered list not starting
// at 1 does not interrupt a paragraph.
func (p *ruleParser) startsItem(marker string) bool {
	number, err := strconv.Atoi(strings.TrimRight(marker, ".)"))
	return err != nil || number == 1 || len(p.open) == 0 || p.listed
}

// cells adds each cell of a table row as a rule.
func (p *ruleParser) cells(number int, row string) {
	row = p.reader.codeSpan.ReplaceAllStringFunc(strings.ReplaceAll(row, `\|`, escapedPipe), maskSpan)
	for cell := range strings.SplitSeq(row, "|") {
		p.emit(number, cell)
	}
}

func (p *ruleParser) close() {
	if len(p.open) > 0 {
		p.emit(p.start, strings.Join(p.open, " "))
	}
	p.open, p.listed = nil, false
}

// emit adds a rule with the addresses of its links removed.
func (p *ruleParser) emit(number int, text string) {
	r := p.reader
	text = r.codeSpan.ReplaceAllStringFunc(text, maskSpan)
	// Twice, for an image inside a link.
	for range 2 {
		text = r.link.ReplaceAllString(text, "$1")
	}
	text = r.reference.ReplaceAllString(text, "$1")
	text = r.address.ReplaceAllString(r.auto.ReplaceAllString(text, ""), "")
	if text = strings.Join(strings.Fields(text), " "); text != "" {
		p.rules = append(p.rules, rule{number, text})
	}
}
