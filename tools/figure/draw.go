package main

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
)

// The measures of a figure, in pixels. The width fits the text column of a GitHub page.
const (
	columns     = 5
	width       = 980
	labelWidth  = 112
	gap         = 8
	stepGap     = 14
	inset       = 8
	fieldInset  = 18
	panelGap    = 24
	framePad    = 6
	startHeight = 34
	startGap    = 44
	rowGap      = 26
	laneGap     = 9
	boxGap      = 16
	rail        = 12
	zoneHead    = 26
	pad         = 10
	labelGap    = 28
	markHeight  = 20
	titleSize   = 13
	noteSize    = 12
	lineHeight  = 17
)

const style = `<style>
text{font:12px -apple-system,Pretendard,system-ui,sans-serif;fill:#475569}.t{font-size:13px;font-weight:600;fill:#0f172a}
.bg{fill:#fff}.band{fill:#eef1f5}.zone{fill:#d9e2ec}.box{stroke-width:1.5}.bar{fill:#64748b}
.exists{fill:#fff;stroke:#64748b}.partial{fill:#fef3c7;stroke:#b45309;stroke-dasharray:6 3}.planned{fill:#ede9fe;stroke:#6d28d9;stroke-dasharray:2 3}
.ln{fill:none;stroke:#64748b;stroke-width:1.5}.go{stroke-dasharray:5 4}.frame{fill:none;stroke:#94a3b8}.ah{fill:#64748b}
@media (prefers-color-scheme: dark){text{fill:#cbd5e1}.t{fill:#f1f5f9}.bg{fill:#0d1117}.band{fill:#1b2230}.zone{fill:#2b3648}.exists{fill:#0d1117;stroke:#94a3b8}.partial{fill:#3b2a06;stroke:#f59e0b}.planned{fill:#2a1f4d;stroke:#a78bfa}.ln{stroke:#94a3b8}.ah,.bar{fill:#94a3b8}}
</style>
`

// line is one line of the text of a box.
type line struct {
	class string
	text  string
}

// shape is one box with its place.
type shape struct {
	id    string
	state string
	kind  string
	lines []line
	marks []mark
	// markRows is the number of the lines of marks.
	markRows int
	x, y     int
	w, h     int
}

// mark is a small box in a box with its place in it: an entity or a field that belongs to it.
type mark struct {
	kind  string
	state string
	text  string
	x, y  int
	w     int
}

// canvas collects the elements of one SVG.
type canvas struct {
	strings.Builder
	lang   language
	fields map[string][]belonging
}

// draw returns the SVG of the figure. The fields are those of each type in all the figures.
func (f *figure) draw(l language, fields map[string][]belonging) string {
	c := &canvas{lang: l, fields: fields}
	var height int
	switch {
	case f.Sketch != nil:
		height = c.sketch(f.Sketch)
	case len(f.Panels) > 0:
		height = c.legend(c.panels(f), true, len(f.Start.To) > 0)
	default:
		height = c.legend(c.flow(f), false, len(f.Start.To) > 0)
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[2]d" width="%[1]d" height="%[2]d" role="img" aria-label="%[3]s">%[4]s<rect class="bg" width="%[1]d" height="%[2]d"/>
%[5]s</svg>
`, width, height, escape(f.Title.in(l)), style, c.String())
}

// placed is a panel with its place, its heading and its boxes.
type placed struct {
	panel
	x, y, w, h int
	head       []line
	shapes     []shape
	// outside is the top of the zone of the external boxes, 0 when there is none.
	outside int
}

// panels draws the panels on a grid of rows as high as their content and returns the height.
func (c *canvas) panels(f *figure) int {
	panels := f.Panels
	names := make(map[string]string)
	titles := make(map[string]string)
	rows := 0
	for _, p := range panels {
		rows = max(rows, p.endRow())
		titles[p.ID] = p.Label.in(c.lang)
		for _, b := range p.Boxes {
			names[b.ID] = b.Label.in(c.lang)
		}
	}
	column := (width - 2*gap - (columns-1)*panelGap) / columns
	list := make([]placed, len(panels))
	high := make([]int, rows+1)
	for i, p := range panels {
		span := p.endCol() - p.Col + 1
		list[i] = placed{panel: p, x: gap + (p.Col-1)*(column+panelGap), w: span*column + (span-1)*panelGap}
		c.fill(&list[i], names, titles)
	}
	for i := range list {
		list[i].lower(list)
	}
	for i, p := range panels {
		if p.endRow() == p.Row {
			high[p.Row] = max(high[p.Row], list[i].h)
		}
	}
	// A panel of several rows that is higher than them makes the last of them higher.
	drawn := joined(list, f.Frames)
	lines := routes(drawn)
	gaps := make([]int, rows+1)
	for r := range gaps {
		gaps[r] = rowGap + laneGap*lines.lanes[r]
	}
	for _, p := range list {
		have := 0
		for r := p.Row; r <= p.endRow(); r++ {
			have += high[r]
			if r < p.endRow() {
				have += gaps[r]
			}
		}
		high[p.endRow()] += max(0, p.h-have)
	}
	top := make([]int, rows+2)
	top[1] = gap
	if len(f.Start.To) > 0 {
		top[1] += startHeight + startGap
	}
	for r := 1; r <= rows; r++ {
		top[r+1] = top[r] + high[r] + gaps[r]
	}
	for i := range list {
		list[i].y = top[list[i].Row]
		list[i].h = top[list[i].endRow()+1] - gaps[list[i].endRow()] - list[i].y
	}
	for i := len(list); i < len(drawn); i++ {
		first := list[slices.IndexFunc(list, func(p placed) bool { return p.ID == f.Frames[i-len(list)][0] })]
		drawn[i].y, drawn[i].h = first.y, first.h+framePad
		fmt.Fprintf(&c.Builder, `<rect class="frame" x="%d" y="%d" width="%d" height="%d" rx="11"/>`+"\n", drawn[i].x-framePad, first.y-framePad, drawn[i].w+2*framePad, first.h+2*framePad)
	}
	c.start(f.Start, list)
	for _, l := range lines.list {
		from, to := drawn[l.from], list[l.to]
		if l.from < len(list) {
			from = list[l.from]
		}
		y := from.y + from.h
		if l.lane == 0 {
			c.down(l.x, y, to.y)
			continue
		}
		fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dV%dH%dV%d"/><path class="ah" d="M%d %dl-4 -6h8z"/>`+"\n", from.busX(), y, y+laneGap*l.lane, l.x, to.y-6, l.x, to.y)
	}
	for _, p := range list {
		c.panel(p)
		for _, o := range list {
			if slices.Contains(p.Uses, o.ID) && p.beside(o.panel) {
				c.side(p, o)
			}
		}
	}
	return top[rows+1] - gaps[rows] + gap/2
}

// joined is the list with one more panel for each frame, which has the lines its panels share.
func joined(list []placed, frames [][]string) []placed {
	out := slices.Clone(list)
	for _, ids := range frames {
		var in []int
		for i, p := range list {
			if slices.Contains(ids, p.ID) {
				in = append(in, i)
			}
		}
		first, last := list[in[0]], list[in[0]]
		shared := slices.Clone(first.Uses)
		for _, i := range in {
			if list[i].x < first.x {
				first = list[i]
			}
			if list[i].x > last.x {
				last = list[i]
			}
			shared = slices.DeleteFunc(shared, func(id string) bool { return !slices.Contains(list[i].Uses, id) })
		}
		for _, i := range in {
			out[i].Uses = slices.DeleteFunc(slices.Clone(out[i].Uses), func(id string) bool { return slices.Contains(shared, id) })
		}
		frame := panel{Col: first.Col, Row: first.Row, Rows: first.Rows, Span: last.endCol() - first.Col + 1, Uses: shared}
		out = append(out, placed{panel: frame, x: first.x, w: last.x + last.w - first.x})
	}
	return out
}

// start draws the user over the panels and the lines to the ones the user works with.
func (c *canvas) start(s start, list []placed) {
	if len(s.To) == 0 {
		return
	}
	label := s.Label.in(c.lang)
	fmt.Fprintf(&c.Builder, `<rect class="band" x="%d" y="%d" width="%d" height="%d" rx="17"/><text class="t" x="%d" y="%d" text-anchor="middle">%s</text>`+"\n", gap, gap, width-2*gap, startHeight, width/2, gap+22, escape(label))
	for _, l := range s.To {
		p := list[slices.IndexFunc(list, func(p placed) bool { return p.ID == l.Panel })]
		x, y := p.x+p.w/2, gap+startHeight
		fmt.Fprintf(&c.Builder, `<path class="ln go" d="M%d %dV%d"/><path class="ah" d="M%d %dl-4 -6h8z"/><text x="%d" y="%d">%s</text>`+"\n", x, y, p.y-6, x, p.y, x+10, y+startGap/2+1, escape(l.Label.in(c.lang)))
	}
}

// side draws the line to the panel right beside it.
func (c *canvas) side(from, to placed) {
	y := (max(from.y, to.y) + min(from.y+from.h, to.y+to.h)) / 2
	if from.x < to.x {
		fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dH%d"/><path class="ah" d="M%d %dl-6 -4v8z"/>`+"\n", from.x+from.w, y, to.x-6, to.x, y)
		return
	}
	x := to.x + to.w
	fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dH%d"/><path class="ah" d="M%d %dl6 -4v8z"/>`+"\n", from.x, y, x+6, x, y)
}

// way is the line from a panel down to one it uses. A lane of 0 is straight down; another one
// is the place of the horizontal part in the gap below the panel.
type way struct {
	from, to int
	x        int
	lane     int
}

// ways are the lines between the panels and the number of lanes below each row.
type ways struct {
	list  []way
	lanes []int
}

func (p placed) busX() int { return p.x + p.w/2 + 9 }

// routes finds the lines whose way down to the target is free. The others are in the heading.
func routes(list []placed) ways {
	rows := 0
	for _, p := range list {
		rows = max(rows, p.endRow())
	}
	out := ways{lanes: make([]int, rows+1)}
	for t, to := range list {
		var from []int
		for i, p := range list {
			if to.ID != "" && slices.Contains(p.Uses, to.ID) && to.Row > p.endRow() && free(list, p, to) != [2]int{} {
				from = append(from, i)
			}
		}
		slices.SortStableFunc(from, func(a, b int) int { return list[a].x + list[a].w/2 - list[b].x - list[b].w/2 })
		same := make(map[[2]int]int)
		for _, i := range from {
			same[free(list, list[i], to)]++
		}
		seen := make(map[[2]int]int)
		for _, i := range from {
			part := free(list, list[i], to)
			seen[part]++
			out.list = append(out.list, way{from: i, to: t, x: part[0] + (part[1]-part[0])*seen[part]/(same[part]+1)})
		}
	}
	for i, p := range list {
		lane := 0
		for k := range out.list {
			l := &out.list[k]
			if l.from != i || (l.x > p.x+pad && l.x < p.x+p.w-pad) {
				continue
			}
			if lane == 0 {
				out.lanes[p.endRow()]++
				lane = out.lanes[p.endRow()]
			}
			l.lane = lane
		}
	}
	return out
}

// free is the widest part of the target, from left to right, with no panel in the rows between the
// two. It is empty when there is none.
func free(list []placed, from, to placed) [2]int {
	var best [2]int
	left := to.x
	for col := to.Col; col <= to.endCol()+1; col++ {
		x := to.x + (col-to.Col)*(to.w+gap)/(to.endCol()-to.Col+1)
		blocked := col > to.endCol() || slices.ContainsFunc(list, func(p placed) bool {
			return p.endRow() > from.endRow() && p.Row < to.Row && p.Col <= col && col <= p.endCol()
		})
		if !blocked {
			continue
		}
		if x-gap-left > best[1]-best[0] {
			best = [2]int{left, x - gap}
		}
		left = x + (to.w+gap)/(to.endCol()-to.Col+1)
	}
	return best
}

// needs is the text of the panels a panel depends on.
func (c *canvas) needs(p panel, titles map[string]string) string {
	list := slices.Clone(p.Uses)
	if len(list) == 0 {
		return ""
	}
	for i, id := range list {
		list[i] = titles[id]
	}
	return text{EN: "Depends on: ", KO: "의존: "}.in(c.lang) + strings.Join(list, ", ")
}

// fill makes the heading and the boxes of a panel, with places that start at 0, and its height.
func (c *canvas) fill(p *placed, names, titles map[string]string) {
	p.head = c.lines(p.w, p.Label.in(c.lang), p.Note.in(c.lang), c.needs(p.panel, titles))
	y := pad + len(p.head)*lineHeight + 2
	across := p.across()
	w := (p.w - 2*inset - rail - (across-1)*gap) / across
	for i := 0; i < len(p.Boxes); i += across {
		if p.Boxes[i].External && p.outside == 0 && !p.external() {
			p.outside = y
			y += zoneHead
		}
		var row []shape
		for j, b := range p.Boxes[i:min(i+across, len(p.Boxes))] {
			s := shape{id: b.ID, state: b.State, kind: b.Kind, x: inset + j*(w+gap), y: y, w: w}
			if b.In != "" {
				s.x += inset
				s.w -= 2*inset + rail
			}
			if b.Owner != "" {
				s.x += fieldInset
				s.w -= fieldInset
			}
			for _, id := range b.Owns {
				s.marks = append(s.marks, mark{text: names[id], state: stateExists})
			}
			s.marks = append(s.marks, c.belong(b, p.panel)...)
			s.place()
			s.lines = c.lines(s.w, b.Label.in(c.lang)+c.mark(b.State), b.Note.in(c.lang), c.makes(b), c.refs(b, p.panel, names))
			row = append(row, s)
		}
		y += level(row) + boxGap
		p.shapes = append(p.shapes, row...)
		if i+across >= len(p.Boxes) {
			break
		}
		next := p.Boxes[i+across]
		if slices.ContainsFunc(next.Refs, func(r ref) bool { return r.To == p.Boxes[i].ID && r.Label.EN != "" }) {
			y += labelGap - boxGap
		}
		if in := p.Boxes[i].In; in != "" && next.In != in {
			y = p.hold(in, y)
		}
	}
	if in := p.Boxes[len(p.Boxes)-1].In; in != "" {
		y = p.hold(in, y)
	}
	p.h = y - boxGap + inset
}

// belong are the marks of the fields of the box that the panel does not draw below it.
func (c *canvas) belong(b box, p panel) []mark {
	var out []mark
	for _, t := range append([]string{b.Type}, b.With...) {
		for _, f := range c.fields[t] {
			if !slices.ContainsFunc(p.Boxes, func(o box) bool { return o.ID == f.id && o.Owner == b.ID }) {
				out = append(out, mark{kind: f.kind, state: f.state, text: f.label.in(c.lang) + c.mark(f.state)})
			}
		}
	}
	return out
}

// place puts the marks side by side in as many rows as they need.
func (s *shape) place() {
	x, y := pad, 0
	for i := range s.marks {
		m := &s.marks[i]
		m.w = measure(m.text, noteSize) + 2*inset
		if x > pad && x+m.w > s.w-pad {
			x, y = pad, y+markHeight+4
		}
		m.x, m.y = x, y
		x += m.w + 6
		s.markRows = y/(markHeight+4) + 1
	}
}

// hold makes the box as high as the boxes in it, which end a gap above y, and returns the place of
// the next box.
func (p *placed) hold(id string, y int) int {
	i := slices.IndexFunc(p.shapes, func(s shape) bool { return s.id == id })
	p.shapes[i].h = y - boxGap + inset - p.shapes[i].y
	return y + inset
}

// external is true when every box is external, so that the whole panel is the zone.
func (p panel) external() bool {
	return !slices.ContainsFunc(p.Boxes, func(b box) bool { return !b.External })
}

// lower moves the external boxes down to the lowest zone of the panels of the same row.
func (p *placed) lower(list []placed) {
	if p.outside == 0 {
		return
	}
	by := 0
	for _, o := range list {
		if o.Row == p.Row && o.outside > 0 {
			by = max(by, o.outside-p.outside)
		}
	}
	for i := range p.shapes {
		if p.Boxes[i].External {
			p.shapes[i].y += by
		}
	}
	p.outside += by
	p.h += by
}

func (c *canvas) panel(p placed) {
	class := "band"
	if p.external() {
		class = "zone"
	}
	fmt.Fprintf(&c.Builder, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="8"/>`+"\n", class, p.x, p.y, p.w, p.h)
	for i, l := range p.head {
		fmt.Fprintf(&c.Builder, `<text class="%s" x="%d" y="%d">%s</text>`+"\n", l.class, p.x+pad, p.y+pad+9+i*lineHeight, escape(l.text))
	}
	if p.outside > 0 {
		y := p.y + p.outside
		fmt.Fprintf(&c.Builder, `<path class="zone" d="M%d %dh%dv%da8 8 0 0 1 -8 8h%da8 8 0 0 1 -8 -8z"/>`+"\n", p.x, y, p.w, p.y+p.h-y-8, 16-p.w)
		fmt.Fprintf(&c.Builder, `<text class="t" x="%d" y="%d">%s</text>`+"\n", p.x+pad, y+17, text{EN: "External", KO: "외부"}.in(c.lang))
	}
	at := make(map[string]int)
	for i := range p.shapes {
		p.shapes[i].x += p.x
		p.shapes[i].y += p.y
		at[p.shapes[i].id] = i
		c.shape(p.shapes[i])
	}
	if p.across() > 1 {
		return
	}
	for i, b := range p.Boxes {
		if j, ok := at[b.Owner]; ok {
			from, to := p.shapes[j], p.shapes[i]
			fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dV%dH%d"/>`+"\n", to.x-fieldInset/2, from.y+from.h, to.y+to.h/2, to.x)
		}
		for _, r := range b.Refs {
			j, ok := at[r.To]
			switch {
			case b.In == r.To:
			case ok && r.Member:
				c.join(p.shapes[j], p.shapes[i], i-j)
				if l := r.Label.in(c.lang); l != "" && i-j == 1 {
					to := p.shapes[i]
					fmt.Fprintf(&c.Builder, `<text x="%d" y="%d">%s</text>`+"\n", to.x+to.w/2+8, to.y-labelGap/2+4, escape(l))
				}
			case ok:
				c.join(p.shapes[i], p.shapes[j], j-i)
			}
		}
	}
}

// join draws the line from a box down to one below it in the same column: straight to the next
// one (apart is 1), and beside the boxes to one further away.
func (c *canvas) join(from, to shape, apart int) {
	if apart == 1 {
		c.down(to.x+to.w/2, from.y+from.h, to.y)
		return
	}
	x1, y1, x2, y2 := from.x+from.w, from.y+from.h/2, to.x+to.w, to.y+to.h/2
	fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dH%dV%dH%d"/><path class="ah" d="M%d %dl6 -4v8z"/>`+"\n", x1, y1, max(x1, x2)+rail-1, y2, x2+6, x2, y2)
}

func (c *canvas) down(x, y1, y2 int) {
	fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dV%d"/><path class="ah" d="M%d %dl-4 -6h8z"/>`+"\n", x, y1, y2-6, x, y2)
}

// flow draws a band for each lane and the steps from left to right, and returns the height.
func (c *canvas) flow(f *figure) int {
	stepWidth := (width-labelWidth-gap)/len(f.Steps) - stepGap
	shapes := make([]shape, len(f.Steps))
	for i, st := range f.Steps {
		s := shape{id: st.ID, state: st.State, x: labelWidth + i*(stepWidth+stepGap), w: stepWidth}
		s.lines = c.lines(s.w, fmt.Sprintf("%d. %s%s", i+1, st.Label.in(c.lang), c.mark(st.State)), st.Note.in(c.lang), c.result(st))
		shapes[i] = s
	}
	high := level(shapes)
	y := gap
	for _, l := range f.Lanes {
		c.band(l.Label.in(c.lang), y, high+2*gap)
		for i, st := range f.Steps {
			if st.Lane == l.ID {
				shapes[i].y = y + gap
			}
		}
		y += high + 2*gap + gap/2
	}
	for i, s := range shapes {
		if i > 0 {
			c.arrow(shapes[i-1], s)
		}
		c.shape(s)
	}
	return y
}

// level gives the shapes of a row the height of the highest one and returns it.
func level(shapes []shape) int {
	high := 0
	for _, s := range shapes {
		h := len(s.lines)*lineHeight + 2*pad - 4
		h += s.markRows * (markHeight + 4)
		high = max(high, h)
	}
	for i := range shapes {
		shapes[i].h = high
	}
	return high
}

// lines wraps the title and the notes to the width of a box.
func (c *canvas) lines(w int, title string, notes ...string) []line {
	var out []line
	for _, t := range wrap(title, w-2*pad, titleSize) {
		out = append(out, line{class: "t", text: t})
	}
	for _, note := range notes {
		for _, t := range wrap(note, w-2*pad, noteSize) {
			out = append(out, line{class: "s", text: t})
		}
	}
	return out
}

// refs is the text of the boxes a box refers to and has no line to.
func (c *canvas) refs(b box, p panel, names map[string]string) string {
	var list []string
	for _, r := range b.Refs {
		inside := slices.ContainsFunc(p.Boxes, func(o box) bool { return o.ID == r.To })
		if !r.Member && (!inside || p.across() > 1) {
			list = append(list, names[r.To])
		}
	}
	if len(list) == 0 {
		return ""
	}
	return text{EN: "Refers to: ", KO: "참조: "}.in(c.lang) + strings.Join(list, ", ")
}

// makes is the text of what the entity makes outside.
func (c *canvas) makes(b box) string {
	if b.Makes.in(c.lang) == "" {
		return ""
	}
	return text{EN: "Makes outside: ", KO: "외부에 생성: "}.in(c.lang) + b.Makes.in(c.lang)
}

// result is the text of the state the entity has after a step.
func (c *canvas) result(st step) string {
	if st.Result == "" {
		return ""
	}
	return text{EN: "State: ", KO: "상태: "}.in(c.lang) + strings.ToLower(st.Result)
}

// mark is the state in the title of a box, so that it does not depend on the color.
func (c *canvas) mark(state string) string {
	if state == stateExists {
		return ""
	}
	return " (" + stateText(state).in(c.lang) + ")"
}

func stateText(state string) text {
	switch state {
	case statePartial:
		return text{EN: "partial", KO: "일부"}
	case statePlanned:
		return text{EN: "planned", KO: "예정"}
	default:
		return text{EN: "exists", KO: "있음"}
	}
}

func (c *canvas) band(label string, y, h int) {
	fmt.Fprintf(&c.Builder, `<rect class="band" x="4" y="%d" width="%d" height="%d" rx="6"/>`+"\n", y, width-8, h)
	lines := wrap(label, labelWidth-24, titleSize)
	for i, t := range lines {
		fmt.Fprintf(&c.Builder, `<text class="t" x="16" y="%d">%s</text>`+"\n", y+h/2+5+i*lineHeight-(len(lines)-1)*lineHeight/2, escape(t))
	}
}

func (c *canvas) shape(s shape) {
	fmt.Fprintf(&c.Builder, `<g id="%s">`, escape(s.id))
	c.outline("box "+s.state, s.kind, area{x: s.x, y: s.y, w: s.w, h: s.h})
	for i, l := range s.lines {
		fmt.Fprintf(&c.Builder, `<text class="%s" x="%d" y="%d">%s</text>`, l.class, s.x+pad, s.y+pad+11+i*lineHeight, escape(l.text))
	}
	for _, m := range s.marks {
		x, y := s.x+m.x, s.y+pad+len(s.lines)*lineHeight+1+m.y
		c.outline(m.state, m.kind, area{x: x, y: y, w: m.w, h: markHeight})
		fmt.Fprintf(&c.Builder, `<text x="%d" y="%d">%s</text>`, x+inset, y+14, escape(m.text))
	}
	c.WriteString("</g>\n")
}

// area is a place in a figure.
type area struct{ x, y, w, h int }

// outline draws the shape of a kind: round corners for an entity, square ones for a field, a bar at
// the left of a dangling field, and a second line in a relation.
func (c *canvas) outline(class, kind string, a area) {
	round := min(a.h/2, 7)
	if a.h == markHeight {
		round = a.h / 2
	}
	if kind != "" {
		round = 0
	}
	fmt.Fprintf(&c.Builder, `<rect class="%s" x="%d" y="%d" width="%d" height="%d" rx="%d"/>`, class, a.x, a.y, a.w, a.h, round)
	switch kind {
	case kindDangling:
		fmt.Fprintf(&c.Builder, `<rect class="bar" x="%d" y="%d" width="4" height="%d"/>`, a.x, a.y, a.h)
	case kindRelation:
		fmt.Fprintf(&c.Builder, `<rect class="ln" x="%d" y="%d" width="%d" height="%d"/>`, a.x+3, a.y+3, a.w-6, a.h-6)
	}
}

// arrow joins the right side of a step to the left side of the next one with right angles.
func (c *canvas) arrow(from, to shape) {
	x1, y1, x2, y2 := from.x+from.w, from.y+from.h/2, to.x, to.y+to.h/2
	fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dH%dV%dH%d"/><path class="ah" d="M%d %dl-6 -4v8z"/>`+"\n", x1, y1, x1+stepGap/2-2, y2, x2-5, x2, y2)
}

// legend draws the states and the meaning of a line below the figure and returns the height of the whole.
func (c *canvas) legend(y int, line, start bool) int {
	x := labelWidth
	for _, state := range []string{stateExists, statePartial, statePlanned} {
		fmt.Fprintf(&c.Builder, `<rect class="box %s" x="%d" y="%d" width="22" height="14" rx="3"/><text x="%d" y="%d">%s</text>`+"\n", state, x, y+8, x+30, y+19, escape(stateText(state).in(c.lang)))
		x += 100
	}
	if line {
		fmt.Fprintf(&c.Builder, `<path class="ln" d="M%d %dv8"/><path class="ah" d="M%d %dl-4 -6h8z"/><text x="%d" y="%d">%s</text>`+"\n", x+6, y+8, x+6, y+22, x+20, y+19, escape(text{EN: "Depends on", KO: "의존함"}.in(c.lang)))
	}
	if start {
		x += 120
		fmt.Fprintf(&c.Builder, `<path class="ln go" d="M%d %dh20"/><path class="ah" d="M%d %dl-6 -4v8z"/><text x="%d" y="%d">%s</text>`+"\n", x, y+15, x+26, y+15, x+34, y+19, escape(text{EN: "Where a user starts", KO: "사용자가 시작하는 곳"}.in(c.lang)))
	}
	if !line {
		return y + 32
	}
	x, y = labelWidth, y+24
	for _, k := range []struct {
		kind string
		text text
	}{
		{"", text{EN: "Entity", KO: "엔티티"}},
		{kindField, text{EN: "Field", KO: "field"}},
		{kindDangling, text{EN: "Dangling field, of several entity types", KO: "dangling field. 여러 엔티티 타입의 field"}},
		{kindRelation, text{EN: "Relation", KO: "연결"}},
	} {
		c.outline(stateExists, k.kind, area{x: x, y: y + 8, w: 22, h: 14})
		label := k.text.in(c.lang)
		fmt.Fprintf(&c.Builder, `<text x="%d" y="%d">%s</text>`+"\n", x+30, y+19, escape(label))
		x += max(100, measure(label, noteSize)+50)
	}
	return y + 32
}

// wrap breaks t at the spaces into lines of at most w pixels.
func wrap(t string, w, size int) []string {
	var out []string
	for _, word := range strings.Fields(t) {
		if n := len(out); n > 0 && measure(out[n-1]+" "+word, size) <= w {
			out[n-1] += " " + word
			continue
		}
		out = append(out, word)
	}
	return slices.Clip(out)
}

// measure is a generous estimate of the width of t: a Hangul syllable is almost a square.
func measure(t string, size int) int {
	tenths := 0
	for _, r := range t {
		switch {
		case r >= 0x1100:
			tenths += 9
		case r == ' ' || r == ',' || r == '.' || r == 'i' || r == 'l':
			tenths += 3
		default:
			tenths += 6
		}
	}
	return tenths * size / 10
}

func escape(t string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(t)); err != nil {
		return ""
	}
	return b.String()
}
