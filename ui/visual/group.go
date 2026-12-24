package visual

import (
	"math"
	"os"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/unit"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
)

// group is a block, or all blocks of an element. It is an item of the list.
type group struct{ first, count int }

// groupLayout is a group with a fixed width. All positions are relative to its top left.
type groupLayout struct {
	height float32
	blocks []placed
	// columns and rows are the positions of the borders of a table.
	columns, rows []float32
	// bar is the area of the line next to a quote, and card the one of code.
	bar, card rect
}

// placed is a block at a position. It is selected with a click in its area.
type placed struct {
	*blockLayout
	x, y float32
	area rect
}

type rect struct{ x0, y0, x1, y1 float32 }

func (r rect) contains(p f32.Point) bool {
	return p.X >= r.x0 && p.X < r.x1 && p.Y >= r.y0 && p.Y < r.y1
}

func (r rect) empty() bool { return r.x1 <= r.x0 || r.y1 <= r.y0 }

// distance returns the squared distance of a point, with more weight for vertical ones.
func (r rect) distance(p f32.Point) float32 {
	dx := max(r.x0-p.X, p.X-r.x1, 0)
	dy := max(r.y0-p.Y, p.Y-r.y1, 0)
	return dx*dx + 9*dy*dy
}

// setGroups assigns the blocks to groups, and counts the figures.
func (v *View) setGroups() {
	v.groups, v.groupOf, v.figures = v.groups[:0], make([]int, len(v.doc.Blocks)), nil
	counts := map[markup.ElementKind]int{}
	for i := 0; i < len(v.doc.Blocks); {
		g := group{i, 1}
		if e := v.doc.Blocks[i].Element; e != nil {
			g.count = len(e.Parts)
			if e.Figure && e.Caption.End > 0 {
				counts[e.Kind]++
				if v.figures == nil {
					v.figures = map[int]int{}
				}
				v.figures[i] = counts[e.Kind]
			}
		}
		for n := range g.count {
			v.groupOf[i+n] = len(v.groups)
		}
		v.groups = append(v.groups, g)
		i += g.count
	}
}

// layoutGroup returns the layout of a group for the current width.
func (v *View) layoutGroup(gtx C, th *theme.Theme, index int) *groupLayout {
	g := v.groups[index]
	b := &v.doc.Blocks[g.first]
	key := layoutKey{width: v.width, size: float32(gtx.Sp(th.TextSize * 1.15)), face: string(th.Face)}
	if e := b.Element; e != nil {
		key.element = true
		key.source = v.doc.Text(e.Start, e.End)
		key.number = v.figures[g.first]
		for _, p := range e.Parts {
			if p.Path != "" {
				key.stamp += v.render.stamp(v.resolve(p.Path))
			}
		}
	} else {
		key.kind, key.source, key.level = b.Kind, v.doc.Source(g.first), b.Level
		key.afterHeading = g.first > 0 && v.doc.Blocks[g.first-1].Kind == richdoc.Heading
		if b.Kind == richdoc.Math {
			key.hasImage = v.formulaImage(th, key.source, b, key.size) != nil
		}
	}
	key.citations = v.citationVersion(key.source)
	if l, ok := v.layouts[key]; ok {
		return l
	}
	l, ok := v.old[key]
	switch {
	case ok:
	case b.Element != nil:
		l = v.layoutElement(gtx, th, g, key)
	default:
		block := v.newLayout(gtx, th, g.first, key)
		l = &groupLayout{height: block.height, blocks: []placed{{blockLayout: block, area: rect{0, 0, float32(v.width), block.height}}}}
	}
	if len(v.layouts) > 400 || v.layouts == nil {
		v.old, v.layouts = v.layouts, make(map[layoutKey]*groupLayout)
	}
	v.layouts[key] = l
	return l
}

// layoutBlock returns the layout of a block in its group.
func (v *View) layoutBlock(gtx C, th *theme.Theme, block int) placed {
	g := v.groupOf[block]
	return v.layoutGroup(gtx, th, g).blocks[block-v.groups[g].first]
}

func (v *View) resolve(path string) string {
	if v.host.ResolvePath == nil {
		return path
	}
	return v.host.ResolvePath(path)
}

// pt returns the number of pixels for a point of the document, whose text has 11 points.
func pt(size float32) float32 { return size / 11 }

// parseLength returns a length in pixels. Relative ones refer to the available width.
func parseLength(value string, size, available float32) (float32, bool) {
	for _, u := range []struct {
		name   string
		factor float32
	}{{"pt", pt(size)}, {"cm", pt(size) * 72 / 2.54}, {"mm", pt(size) * 72 / 25.4}, {"in", pt(size) * 72}, {"em", size}, {"%", available / 100}} {
		if number, ok := strings.CutSuffix(value, u.name); ok {
			n, err := strconv.ParseFloat(number, 32)
			return float32(n) * u.factor, err == nil && n >= 0
		}
	}
	return 0, false
}

func (v *View) layoutElement(gtx C, th *theme.Theme, g group, key layoutKey) *groupLayout {
	e := v.doc.Blocks[g.first].Element
	dp := func(v unit.Dp) float32 { return float32(gtx.Dp(v)) }
	l := &groupLayout{blocks: make([]placed, g.count)}
	width := float32(v.width)
	style := textStyle{face: th.Face, size: key.size, chip: key.size, width: width}
	y := dp(8)
	put := func(i int, b *blockLayout, x, y, w float32) {
		l.blocks[i] = placed{blockLayout: b, x: x, y: y, area: rect{x, y, x + w, y + b.height}}
	}

	if e.Kind == markup.TableElement {
		y = v.layoutTable(gtx, l, e, style, y)
	}
	for i := range e.Parts {
		p := &e.Parts[i]
		b := &blockLayout{kind: v.doc.Blocks[g.first+i].Kind}
		switch p.Kind {
		case markup.ObjectPart:
			if p.RowSpan > 0 {
				continue
			}
			switch e.Kind {
			case markup.BibliographyElement:
				b.label = v.bibliographyLabel(e.Bibliography)
				b.size = f32.Pt(width, key.size*3)
				b.height = b.size.Y
			case markup.DividerElement:
				b.origin, b.size = f32.Pt(0, dp(4)), f32.Pt(width, dp(22))
				b.label = dividerName(e.Name)
				b.isDivider = true
				b.height = dp(30)
			default:
				v.layoutImage(b, p, key.size, width)
				if e.Figure {
					b.origin.X = (width - b.size.X) / 2
				}
			}
			put(i, b, 0, y, width)
			y += b.height
		case markup.CodePart:
			pad := dp(10)
			code := style
			code.code = true
			code.width -= 2 * pad
			b.height = v.shaper.layoutText(b, codeItems(v.doc.Text(p.Start, p.End)), code, 0)
			l.card = rect{0, y, width, y + b.height + 2*pad}
			put(i, b, pad, y+pad, width-2*pad)
			y = l.card.y1
		case markup.QuotePart:
			indent := dp(18)
			quote := style
			quote.width -= indent
			b.height = v.shaper.layoutText(b, v.doc.Items(g.first+i), quote, 0)
			l.bar = rect{dp(3), y, dp(6), y + b.height}
			put(i, b, indent, y, quote.width)
			y += b.height
		}
	}
	// The captions are displayed below, wherever they are in the source code.
	for i := range e.Parts {
		p := &e.Parts[i]
		b := &blockLayout{kind: richdoc.Caption}
		switch p.Kind {
		case markup.CaptionPart:
			caption := style
			caption.size *= 0.92
			caption.align = 0.5
			if key.number > 0 {
				f, size := caption.font(0, false)
				b.prefix = v.shaper.shape(f, size, figureName(e.Kind, key.number)+" ")
				for _, glyph := range b.prefix {
					caption.indent += px(glyph.Advance)
				}
			}
			y += dp(6)
			b.height = v.shaper.layoutText(b, v.doc.Items(g.first+i), caption, 0)
			put(i, b, 0, y, width)
			y += b.height
		case markup.AttributionPart:
			indent := dp(18)
			author := style
			author.width -= indent
			f, size := author.font(0, false)
			b.prefix = v.shaper.shape(f, size, "— ")
			for _, glyph := range b.prefix {
				author.indent += px(glyph.Advance)
			}
			b.height = v.shaper.layoutText(b, v.doc.Items(g.first+i), author, 0)
			put(i, b, indent, y, author.width)
			y += b.height
			l.bar.y1 = y
		}
	}
	l.height = y + dp(8)
	return l
}

func dividerName(name string) string {
	switch name {
	case "pagebreak":
		return i18n.Translate("Page Break")
	case "outline":
		return i18n.Translate("Table of Contents")
	}
	return ""
}

func figureName(kind markup.ElementKind, number int) string {
	switch kind {
	case markup.TableElement:
		return i18n.Translate("Table %d:", number)
	case markup.CodeElement:
		return i18n.Translate("Listing %d:", number)
	}
	return i18n.Translate("Figure %d:", number)
}

// layoutImage calculates the size of an image in the available width.
func (v *View) layoutImage(b *blockLayout, p *markup.Part, size, available float32) {
	img := v.render.file(v.resolve(p.Path))
	if img == nil || img.op == nil {
		b.label = p.Path
		if img != nil {
			b.label = i18n.Translate("%s can't be displayed", p.Path)
		}
		b.size = f32.Pt(min(available, size*22), size*5)
		b.height = b.size.Y
		return
	}
	b.image = img.op
	pixels := layout.FPt(img.op.Size())
	width := min(pixels.X*img.points*pt(size), available)
	if w, ok := parseLength(p.Width, size, available); ok && w > 0 {
		width = min(w, available)
	}
	b.scale = width / max(pixels.X, 1)
	b.size = pixels.Mul(b.scale)
	b.height = b.size.Y
}

// horizontal returns the position of a cell: 0 for left, 0.5 for center, and 1 for right.
func horizontal(align string) float32 {
	switch {
	case strings.Contains(align, "center"):
		return 0.5
	case strings.Contains(align, "right") || strings.Contains(align, "end"):
		return 1
	}
	return 0
}

// cellKey contains everything the layout of a cell depends on.
type cellKey struct {
	kind               richdoc.Kind
	source, face       string
	size, width, align float32
	citations          int
}

// layoutTable places the cells of a table, and returns its end.
func (v *View) layoutTable(gtx C, l *groupLayout, e *richdoc.Element, style textStyle, y float32) float32 {
	t := e.Table
	padX, padY := float32(gtx.Dp(unit.Dp(8))), float32(gtx.Dp(unit.Dp(4)))
	minWidth := float32(gtx.Dp(unit.Dp(44)))
	available := float32(v.width)

	cell := func(i int, width float32) *blockLayout {
		p := &e.Parts[i]
		block := e.First + i
		b := &blockLayout{kind: v.doc.Blocks[block].Kind}
		if b.kind == richdoc.Object {
			v.layoutImage(b, p, style.size, width)
			return b
		}
		cellStyle := style
		cellStyle.width = width
		cellStyle.align = horizontal(p.Align)
		if p.Align == "" {
			cellStyle.align = horizontal(e.Align(p.Col))
		}
		key := cellKey{b.kind, v.doc.Source(block), string(style.face), style.size, width, cellStyle.align, v.citationVersion(v.doc.Source(block))}
		if known, ok := v.cells[key]; ok {
			return known
		}
		if known, ok := v.oldCells[key]; ok {
			b = known
		} else if b.kind == richdoc.Code {
			cellStyle.code = true
			b.height = v.shaper.layoutText(b, codeItems(key.source), cellStyle, 0)
		} else {
			b.height = v.shaper.layoutText(b, v.doc.Items(block), cellStyle, 0)
		}
		if v.cells == nil || len(v.cells) > 10000 {
			v.oldCells, v.cells = v.cells, make(map[cellKey]*blockLayout)
		}
		v.cells[key] = b
		return b
	}

	// The widths of columns without a width depend on their content.
	natural := make([]float32, t.Columns)
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.RowSpan == 0 || p.ColSpan > 1 {
			continue
		}
		width := minWidth
		if v.doc.Blocks[e.First+i].Kind == richdoc.Object {
			width = available
			if p.Width == "" || !strings.HasSuffix(p.Width, "%") {
				width = cell(i, available).size.X + 2*padX
			}
		} else {
			for _, line := range cell(i, 1e5).lines {
				width = max(width, line.stops[len(line.stops)-1]-line.stops[0]+2*padX+1)
			}
		}
		natural[p.Col] = max(natural[p.Col], width)
	}
	widths := columnWidths(t.Tracks, natural, style.size, available, minWidth)

	total := float32(0)
	for _, w := range widths {
		total += w
	}
	x := float32(0)
	if e.Figure {
		x = max((available-total)/2, 0)
	}
	l.columns = []float32{x}
	for _, w := range widths {
		x += w
		l.columns = append(l.columns, x)
	}

	layouts := make([]*blockLayout, len(e.Parts))
	heights := make([]float32, t.Rows)
	for i := range heights {
		heights[i] = style.size*lineSpacing + 2*padY
	}
	for _, spanning := range []bool{false, true} {
		for i := range e.Parts {
			p := &e.Parts[i]
			if p.RowSpan == 0 || p.RowSpan > 1 != spanning {
				continue
			}
			layouts[i] = cell(i, max(l.columns[p.Col+p.ColSpan]-l.columns[p.Col]-2*padX, 1))
			missing := layouts[i].height + 2*padY
			for row := p.Row; row < p.Row+p.RowSpan; row++ {
				missing -= heights[row]
			}
			if missing > 0 {
				heights[p.Row+p.RowSpan-1] += missing
			}
		}
	}
	l.rows = []float32{y}
	for _, h := range heights {
		y += float32(math.Ceil(float64(h)))
		l.rows = append(l.rows, y)
	}
	for i := range e.Parts {
		if p := &e.Parts[i]; p.RowSpan > 0 {
			area := rect{l.columns[p.Col], l.rows[p.Row], l.columns[p.Col+p.ColSpan], l.rows[p.Row+p.RowSpan]}
			l.blocks[i] = placed{blockLayout: layouts[i], x: area.x0 + padX, y: area.y0 + padY, area: area}
		}
	}
	return y
}

// columnWidths distributes the available width like Typst: columns with a fixed width first,
// then the ones with the width of their content, and the rest to the fractions.
func columnWidths(tracks []string, natural []float32, size, available, minWidth float32) []float32 {
	widths := make([]float32, len(tracks))
	rest, fractions := available, float32(0)
	var auto []int
	for i, track := range tracks {
		if n, ok := strings.CutSuffix(track, "fr"); ok {
			if f, err := strconv.ParseFloat(n, 32); err == nil {
				fractions += float32(f)
				continue
			}
		}
		if w, ok := parseLength(track, size, available); ok {
			widths[i] = w
			rest -= w
			continue
		}
		auto = append(auto, i)
	}
	// Wide columns share the width which is left by the narrow ones.
	for changed := true; changed && len(auto) > 0; {
		changed = false
		share := max(rest/float32(len(auto)), minWidth)
		var wide []int
		for _, i := range auto {
			if natural[i] <= share {
				widths[i] = natural[i]
				rest -= natural[i]
				changed = true
			} else {
				wide = append(wide, i)
			}
		}
		auto = wide
	}
	for _, i := range auto {
		widths[i] = max(rest/float32(len(auto)), minWidth)
	}
	if len(auto) > 0 {
		rest = 0
	}
	for i, track := range tracks {
		if n, ok := strings.CutSuffix(track, "fr"); ok && fractions > 0 {
			f, _ := strconv.ParseFloat(n, 32)
			widths[i] = max(rest*float32(f)/fractions, minWidth)
		}
	}
	return widths
}

// modTime returns the time of the last change of a file, or 0 if there is none.
func modTime(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}
