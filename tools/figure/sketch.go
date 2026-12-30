package main

import (
	"fmt"
	"regexp"
	"strconv"
)

// kindNote is a box of a sketch that is a step or a question, not data.
const kindNote = "note"

// The kinds of a line of a sketch.
const (
	lineCreated = "created"
	lineRefers  = "refers"
	lineBelongs = "belongs"
	lineNext    = "next"
)

// The measures of a box of a sketch, in pixels.
const (
	sketchInset = 16
	sketchTitle = 25
	sketchNote  = 43
	sketchLine  = 17
)

const sketchStyle = `<style>
.sb{stroke-width:1}.entity{fill:#eaf0fd;stroke:#2f5fd0}.field{fill:#fff4e0;stroke:#b36b00}.dangling{fill:#e8f6ee;stroke:#1f8a4c}.edge{fill:#1f8a4c}.relation{fill:#f0ecfb;stroke:#6b4fbb}.note{fill:#f7f7f7;stroke:#777}
.sl{fill:none;stroke:#666;stroke-width:1.4}.refers{stroke-dasharray:5 4}.created{stroke:#2f5fd0;stroke-width:2.4}.belongs{stroke:#b36b00}.h{fill:#666}.hc{fill:#2f5fd0}
@media (prefers-color-scheme: dark){.entity{fill:#16233f;stroke:#7aa2f7}.field{fill:#33260b;stroke:#e0a040}.dangling{fill:#12301f;stroke:#4fc07f}.edge{fill:#4fc07f}.relation{fill:#2a1f4d;stroke:#a78bfa}.note{fill:#1b2230;stroke:#94a3b8}.sl{stroke:#94a3b8}.created{stroke:#7aa2f7}.belongs{stroke:#e0a040}.h{fill:#94a3b8}.hc{fill:#7aa2f7}}
</style>
<defs><marker id="h" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" markerUnits="userSpaceOnUse" orient="auto"><path class="h" d="M0 0L10 5L0 10z"/></marker><marker id="hc" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" markerUnits="userSpaceOnUse" orient="auto"><path class="hc" d="M0 0L10 5L0 10z"/></marker></defs>
`

// sketch is a figure of an idea and not of the schema: the data has the place of each part.
type sketch struct {
	Height int          `yaml:"height"`
	Boxes  []sketchBox  `yaml:"boxes"`
	Lines  []sketchPath `yaml:"lines"`
	Texts  []sketchText `yaml:"texts"`
}

type sketchBox struct {
	ID    string `yaml:"id"`
	Kind  string `yaml:"kind"`
	X     int    `yaml:"x"`
	Y     int    `yaml:"y"`
	W     int    `yaml:"w"`
	H     int    `yaml:"h"`
	Label text   `yaml:"label"`
	Notes []text `yaml:"notes"`
}

// sketchPath is a line. Path is SVG path data of M, H and V with absolute numbers.
type sketchPath struct {
	Kind string `yaml:"kind"`
	Path string `yaml:"path"`
}

type sketchText struct {
	X     int  `yaml:"x"`
	Y     int  `yaml:"y"`
	Title bool `yaml:"title"`
	Label text `yaml:"label"`
}

// sketch checks that every part is known, has both languages and is inside the figure, and that
// the texts of a box fit in it.
func (c *checker) sketch(s *sketch) {
	for _, b := range s.Boxes {
		c.id(b.ID)
		switch b.Kind {
		case kindEntity, kindField, kindDangling, kindRelation, kindNote:
		default:
			c.add("%s: unknown kind %q", b.ID, b.Kind)
		}
		if b.X < 0 || b.Y < 0 || b.W <= 0 || b.H <= 0 || b.X+b.W > width || b.Y+b.H > s.Height {
			c.add("%s: the box is outside the figure", b.ID)
		}
		if sketchNote+sketchLine*(len(b.Notes)-1) > b.H {
			c.add("%s: the box is too low for its notes", b.ID)
		}
		c.fits(b, b.Label, titleSize)
		for _, n := range b.Notes {
			c.fits(b, n, noteSize)
		}
	}
	path := regexp.MustCompile(`^M\d+ \d+( [HV]\d+| M\d+ \d+)+$`)
	for _, l := range s.Lines {
		switch l.Kind {
		case lineCreated, lineRefers, lineBelongs, lineNext:
		default:
			c.add("%s: unknown kind of line %q", l.Path, l.Kind)
		}
		if !path.MatchString(l.Path) {
			c.add("the path %q is not of M, H and V", l.Path)
		}
	}
	for _, t := range s.Texts {
		at := strconv.Itoa(t.X) + "," + strconv.Itoa(t.Y)
		c.text(at, t.Label)
		if t.Label.EN == "" || t.X < 0 || t.Y < 0 || t.X > width || t.Y > s.Height {
			c.add("%s: the text is empty or outside the figure", at)
		}
	}
}

// fits checks that a text of the box has both languages and is not wider than the box.
func (c *checker) fits(b sketchBox, t text, size int) {
	c.text(b.ID, t)
	for _, l := range []language{english, korean} {
		if t.in(l) == "" || measure(t.in(l), size) > b.W-sketchInset {
			c.add("%s: the text %q is empty or wider than the box", b.ID, t.in(l))
		}
	}
}

// sketch draws the figure and returns its height.
func (c *canvas) sketch(s *sketch) int {
	c.WriteString(sketchStyle)
	for _, b := range s.Boxes {
		radius := 0
		if b.Kind == kindEntity {
			radius = 10
		}
		fmt.Fprintf(&c.Builder, `<rect class="sb %s" x="%d" y="%d" width="%d" height="%d" rx="%d"/>`+"\n", b.Kind, b.X, b.Y, b.W, b.H, radius)
		switch b.Kind {
		case kindDangling:
			fmt.Fprintf(&c.Builder, `<rect class="edge" x="%d" y="%d" width="6" height="%d"/>`+"\n", b.X, b.Y, b.H)
		case kindRelation:
			fmt.Fprintf(&c.Builder, `<rect class="sb relation" x="%d" y="%d" width="%d" height="%d"/>`+"\n", b.X+4, b.Y+4, b.W-8, b.H-8)
		}
		fmt.Fprintf(&c.Builder, `<text class="t" x="%d" y="%d">%s</text>`+"\n", b.X+sketchInset, b.Y+sketchTitle, escape(b.Label.in(c.lang)))
		for i, n := range b.Notes {
			fmt.Fprintf(&c.Builder, `<text x="%d" y="%d">%s</text>`+"\n", b.X+sketchInset, b.Y+sketchNote+i*sketchLine, escape(n.in(c.lang)))
		}
	}
	for _, l := range s.Lines {
		end := ` marker-end="url(#h)"`
		switch l.Kind {
		case lineCreated:
			end = ` marker-end="url(#hc)"`
		case lineBelongs:
			end = ""
		}
		fmt.Fprintf(&c.Builder, `<path class="sl %s" d="%s"%s/>`+"\n", l.Kind, l.Path, end)
	}
	for _, t := range s.Texts {
		class := ""
		if t.Title {
			class = ` class="t"`
		}
		fmt.Fprintf(&c.Builder, `<text%s x="%d" y="%d">%s</text>`+"\n", class, t.X, t.Y, escape(t.Label.in(c.lang)))
	}
	return s.Height
}
