package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lablup/devflow/lint/layers"

	"github.com/lablup/backend.ai/tools/internal/codemap"
)

// The measures of a code figure, in pixels.
const (
	codeAcross  = 4
	railGap     = 14
	portGap     = 9
	sourceWidth = 380
	targetX     = 440
	rowSpace    = 12
)

// deprecatedStyle is the state the entity figures do not have.
const deprecatedStyle = `<style>
.deprecated{fill:#fee2e2;stroke:#b91c1c;stroke-dasharray:8 3}
@media (prefers-color-scheme: dark){.deprecated{fill:#3f1515;stroke:#f87171}}
</style>
`

// drawCode returns the SVG files of the data files of the configuration file config, relative to
// root, by path: the figure of a server shows its layers and the lines between them, the figure
// of a layer the lines of each of its boxes.
func drawCode(root, config string) (map[string]string, error) {
	m, err := codemap.Load(root, config)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, f := range m.Files {
		for end, l := range map[string]language{".svg": english, ".ko.svg": korean} {
			c := &codeCanvas{canvas: canvas{lang: l}, data: m}
			var height int
			if f.Server != "" {
				height = c.server(f.Server)
			} else {
				height = c.layer(f.Layer)
			}
			height = c.key(height)
			out[filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(f.Path, ".yaml"))+end)] = fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %[1]d %[2]d" width="%[1]d" height="%[2]d" role="img" aria-label="%[3]s">%[4]s<rect class="bg" width="%[1]d" height="%[2]d"/>
%[5]s</svg>
`, width, height, escape(c.in(f.Title)), style+deprecatedStyle, c.String())
		}
	}
	return out, nil
}

type codeCanvas struct {
	canvas
	data *layers.Map
}

func (c *codeCanvas) in(t map[string]string) string {
	return text{EN: t["en"], KO: t["ko"]}.in(c.lang)
}

// name is the label of a box with its state.
func (c *codeCanvas) name(b layers.Box) string {
	switch b.State {
	case layers.Planned:
		return c.in(b.Label) + c.mark(statePlanned)
	case layers.Deprecated:
		return c.in(b.Label) + text{EN: " (deprecated)", KO: " (폐기 예정)"}.in(c.lang)
	default:
		return c.in(b.Label)
	}
}

func (c *codeCanvas) box(b layers.Box, s shape) {
	s.id, s.state = b.ID, b.State
	if s.state == "" {
		s.state = stateExists
	}
	c.shape(s)
}

// link is a line from the boxes of one layer to the boxes of another.
type link struct {
	from string
	port bool
}

// server draws one band for each layer the server has, with its boxes, and the lines between the
// layers on rails at the right.
func (c *codeCanvas) server(server string) int {
	uses := func(b layers.Box) bool {
		return slices.Contains(b.Servers, server) && b.Layer != c.data.Config.TestLayer
	}
	var links []link
	targets := make(map[link][]string)
	for _, b := range c.data.Boxes {
		if !uses(b) {
			continue
		}
		for port, ids := range [][]string{b.Imports, b.Calls} {
			for _, id := range ids {
				to, _ := c.data.Box(id)
				k := link{from: b.Layer, port: port == 1}
				if !uses(to) || to.Layer == b.Layer || slices.Contains(targets[k], to.Layer) {
					continue
				}
				if len(targets[k]) == 0 {
					links = append(links, k)
				}
				targets[k] = append(targets[k], to.Layer)
			}
		}
	}
	// ends are the lines that touch each band, in the order of their ports.
	ends := make(map[string][]int)
	for i, k := range links {
		for _, layer := range append([]string{k.from}, targets[k]...) {
			ends[layer] = append(ends[layer], i)
		}
	}
	bandWidth := width - 2*gap - railGap*(len(links)+1)
	boxWidth := (bandWidth - 2*pad - (codeAcross-1)*gap) / codeAcross
	top := make(map[string]int)
	y := gap
	for _, layer := range c.data.Config.Layers {
		var boxes []layers.Box
		for _, b := range c.data.Boxes {
			if b.Layer == layer && uses(b) {
				boxes = append(boxes, b)
			}
		}
		if len(boxes) == 0 {
			continue
		}
		var shapes []shape
		h := zoneHead
		for i := 0; i < len(boxes); i += codeAcross {
			var row []shape
			for j, b := range boxes[i:min(i+codeAcross, len(boxes))] {
				s := shape{x: gap + pad + j*(boxWidth+gap), y: y + h, w: boxWidth}
				s.lines = c.lines(s.w, c.name(b))
				row = append(row, s)
			}
			h += level(row) + gap
			shapes = append(shapes, row...)
		}
		h = max(h, portGap*(len(ends[layer])+1))
		top[layer] = y
		fmt.Fprintf(&c.Builder, `<rect class="band" x="%d" y="%d" width="%d" height="%d" rx="8"/><text class="t" x="%d" y="%d">%s</text>`+"\n",
			gap, y, bandWidth, h, gap+pad, y+17, escape(c.layerTitle(layer)))
		for i, s := range shapes {
			c.box(boxes[i], s)
		}
		y += h + rowSpace
	}
	right := gap + bandWidth
	port := func(layer string, i int) int { return top[layer] + portGap*(slices.Index(ends[layer], i)+1) }
	for i, k := range links {
		x, class := right+railGap*(i+1), "ln"
		if k.port {
			class = "ln go"
		}
		from := port(k.from, i)
		low, high := from, from
		for _, layer := range targets[k] {
			to := port(layer, i)
			low, high = min(low, to), max(high, to)
			fmt.Fprintf(&c.Builder, `<path class="%s" d="M%d %dH%d"/><path class="ah" d="M%d %dl6 -4v8z"/>`+"\n", class, x, to, right+6, right, to)
		}
		fmt.Fprintf(&c.Builder, `<path class="%s" d="M%d %dH%dM%d %dV%d"/><circle class="ah" cx="%d" cy="%d" r="3.5"/>`+"\n", class, right, from, x, x, low, high, right, from)
	}
	return y
}

func (c *codeCanvas) layerTitle(layer string) string {
	for _, f := range c.data.Files {
		if f.Layer == layer {
			return c.in(f.Title)
		}
	}
	return layer
}

// layer draws one row for each box of the layer: the box with its packages, a solid line to the
// boxes it may import and a dotted line to those it calls through a port.
func (c *codeCanvas) layer(layer string) int {
	y := gap
	for _, b := range c.data.Boxes {
		if b.Layer != layer {
			continue
		}
		source := shape{x: gap, y: y, w: sourceWidth}
		source.lines = c.lines(source.w, c.name(b), strings.Join(b.Packages, ", "),
			text{EN: "Servers: ", KO: "서버: "}.in(c.lang)+strings.Join(b.Servers, ", "))
		var targets []shape
		var classes []string
		at := y
		for i, ids := range [][]string{b.Imports, b.Calls} {
			if len(ids) == 0 {
				continue
			}
			names := make([]string, len(ids))
			for j, id := range ids {
				to, _ := c.data.Box(id)
				names[j] = c.name(to)
			}
			head := []text{{EN: "Imports", KO: "import"}, {EN: "Calls through a port", KO: "포트 호출"}}[i].in(c.lang)
			s := shape{x: targetX, y: at, w: width - gap - targetX, state: stateExists}
			s.lines = c.lines(s.w, head, strings.Join(names, ", "))
			one := []shape{s}
			level(one)
			targets = append(targets, one[0])
			classes = append(classes, []string{"ln", "ln go"}[i])
			at += one[0].h + gap
		}
		one := []shape{source}
		high := max(level(one), at-gap-y)
		one[0].h = high
		c.box(b, one[0])
		for i, t := range targets {
			t.id = b.ID + "-to-" + fmt.Sprint(i)
			c.shape(t)
			// Each line leaves the source at its own height and turns in the space between.
			from, to := y+min(high, t.y-y+t.h/2), t.y+t.h/2
			x := gap + sourceWidth
			fmt.Fprintf(&c.Builder, `<path class="%s" d="M%d %dH%dV%dH%d"/><path class="ah" d="M%d %dl-6 -4v8z"/>`+"\n",
				classes[i], x, from, (x+targetX)/2+4*i, to, targetX-6, targetX, to)
		}
		y += high + rowSpace
	}
	return y
}

// key draws the meaning of the states and the lines and returns the height of the whole.
func (c *codeCanvas) key(y int) int {
	x := gap + pad
	for _, s := range []struct {
		class string
		text  text
	}{
		{stateExists, text{EN: "Exists", KO: "있음"}},
		{layers.Planned, text{EN: "Planned", KO: "예정"}},
		{layers.Deprecated, text{EN: "Deprecated", KO: "폐기 예정"}},
	} {
		fmt.Fprintf(&c.Builder, `<rect class="box %s" x="%d" y="%d" width="22" height="14" rx="3"/><text x="%d" y="%d">%s</text>`+"\n", s.class, x, y+4, x+30, y+15, escape(s.text.in(c.lang)))
		x += 120
	}
	for _, s := range []struct {
		class string
		text  text
	}{
		{"ln", text{EN: "Allowed import", KO: "허용하는 import"}},
		{"ln go", text{EN: "Call through a port, not an import", KO: "포트 호출(import 아님)"}},
	} {
		label := s.text.in(c.lang)
		fmt.Fprintf(&c.Builder, `<path class="%s" d="M%d %dh20"/><path class="ah" d="M%d %dl-6 -4v8z"/><text x="%d" y="%d">%s</text>`+"\n", s.class, x, y+11, x+26, y+11, x+34, y+15, escape(label))
		x += measure(label, noteSize) + 60
	}
	return y + 28
}
