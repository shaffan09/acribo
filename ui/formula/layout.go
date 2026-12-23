// Package formula displays and edits formulas.
package formula

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"

	"looz.ws/typstify/typst/mathtree"
)

// Style configures how a formula is displayed.
type Style struct {
	// Size is the font size in pixels.
	Size float32
	// Display uses larger operators and fractions, as for formulas in an own line.
	Display bool
	// Editing shows elements which are invisible in the document.
	Editing bool
}

// Colors are used to paint a formula.
type Colors struct {
	Text  color.NRGBA
	Muted color.NRGBA
	// Accent is for empty slots.
	Accent color.NRGBA
	Fill   color.NRGBA
}

type tone uint8

const (
	textTone tone = iota
	mutedTone
	accentTone
	fillTone
)

func (c Colors) of(t tone) color.NRGBA {
	return [...]color.NRGBA{c.Text, c.Muted, c.Accent, c.Fill}[t]
}

// item is a shape at a position. The position is on the baseline for glyphs.
type item struct {
	pos    f32.Point
	tone   tone
	glyphs []text.Glyph
	// scale stretches the glyphs.
	scale f32.Point
	// size is set for rectangles. They are stroked if stroke is not zero.
	size   f32.Point
	stroke float32
	path   []segment
}

// segment is a part of a path: a line to p, or a curve with the control points c1 and c2.
type segment struct {
	move, curve bool
	c1, c2, p   f32.Point
}

// Line contains the positions of the caret in a part of a row.
type Line struct {
	Row *mathtree.Row
	// From is the index of the first node in this line.
	From int
	// Stops are the horizontal positions before each node, and after the last one.
	Stops []float32
	// Y is the baseline.
	Y, Ascent, Descent float32
}

// box is a part of the formula. Its origin is at the left end of the baseline.
type box struct {
	width, ascent, descent float32
	items                  []item
	lines                  []Line
	class                  class
	// limits is set if scripts are above and below.
	limits bool
	// slant moves the upper script to the right.
	slant float32
	// word is set for texts, which have visible spaces around them.
	word bool
}

func (b *box) add(child box, x, y float32) {
	offset := f32.Pt(x, y)
	for _, it := range child.items {
		it.pos = it.pos.Add(offset)
		b.items = append(b.items, it)
	}
	for _, line := range child.lines {
		line.Y += y
		line.Stops = slices.Clone(line.Stops)
		for i := range line.Stops {
			line.Stops[i] += x
		}
		b.lines = append(b.lines, line)
	}
	b.width = max(b.width, x+child.width)
	b.ascent = max(b.ascent, child.ascent-y)
	b.descent = max(b.descent, child.descent+y)
}

func (b *box) rect(x, y, w, h float32, t tone) {
	b.items = append(b.items, item{pos: f32.Pt(x, y), size: f32.Pt(w, h), tone: t})
}

func (b *box) line(width float32, path ...segment) {
	b.items = append(b.items, item{path: path, stroke: width})
}

func (b box) height() float32 { return b.ascent + b.descent }

// Layout is a formula which is ready to be painted.
type Layout struct {
	box
	// margin is the space around the formula for parts which exceed it, like the caret.
	margin float32
}

// Size returns the size in pixels.
func (l *Layout) Size() image.Point {
	return image.Pt(int(math.Ceil(float64(l.width+2*l.margin))), int(math.Ceil(float64(l.height()+2*l.margin))))
}

// Baseline returns the distance of the baseline from the top.
func (l *Layout) Baseline() int { return int(math.Round(float64(l.ascent + l.margin))) }

// level is the size of a part of the formula.
type level uint8

const (
	displayLevel level = iota
	textLevel
	scriptLevel
	scriptScriptLevel
)

var levelScale = [...]float32{1, 1, 0.7, 0.55}

func (l level) script() level { return min(max(l, textLevel)+1, scriptScriptLevel) }

func (l level) fraction() level {
	if l == displayLevel {
		return textLevel
	}
	return l.script()
}

// context is inherited by the slots of a node.
type context struct {
	level   level
	variant variant
}

type engine struct {
	fonts  *Fonts
	shaper *text.Shaper
	style  Style
}

// Layout lays out a formula.
func (f *Fonts) Layout(shaper *text.Shaper, row *mathtree.Row, style Style) *Layout {
	e := &engine{fonts: f, shaper: shaper, style: style}
	ctx := context{level: textLevel}
	if style.Display {
		ctx.level = displayLevel
	}

	var lines [][]*mathtree.Node
	start := 0
	for i, n := range row.Nodes {
		if n.Kind == mathtree.Break {
			lines = append(lines, row.Nodes[start:i])
			start = i + 1
		}
	}
	lines = append(lines, row.Nodes[start:])

	aligned := e.aligned(row, lines, ctx)
	l := &Layout{margin: float32(math.Ceil(float64(style.Size * 0.1)))}
	var y float32
	for i, line := range aligned {
		line.ascent = max(line.ascent, 0.7*style.Size)
		line.descent = max(line.descent, 0.2*style.Size)
		if i > 0 {
			y += aligned[i-1].descent + line.ascent + 0.45*style.Size
		}
		aligned[i] = line
		x := float32(0)
		l.add(line, x, y)
	}
	// Lines without alignment points are centered in a displayed formula.
	if len(lines) > 1 && style.Display && !slices.ContainsFunc(row.Nodes, func(n *mathtree.Node) bool { return n.Kind == mathtree.Align }) {
		width := l.width
		l.box = box{}
		y = 0
		for i, line := range aligned {
			if i > 0 {
				y += aligned[i-1].descent + line.ascent + 0.45*style.Size
			}
			l.add(line, (width-line.width)/2, y)
		}
	}
	return l
}

func (e *engine) size(ctx context) float32 { return e.style.Size * levelScale[ctx.level] }

// axis is the height of the center of fractions and operators.
func (e *engine) axis(ctx context) float32 { return 0.25 * e.size(ctx) }

func (e *engine) rule(ctx context) float32 { return max(1, 0.05*e.size(ctx)) }

func (e *engine) text(s string, size float32) box {
	r := e.fonts.shape(e.shaper, s, size, false)
	return box{
		width: r.width, ascent: r.ascent, descent: r.descent,
		items: []item{{glyphs: r.glyphs}}, slant: max(0, r.right-r.width),
	}
}

// aligned lays out lines of a row with the same positions of their alignment points.
func (e *engine) aligned(row *mathtree.Row, lines [][]*mathtree.Node, ctx context) []box {
	rows := make([]*mathtree.Row, len(lines))
	for i := range rows {
		rows[i] = row
	}
	return e.alignedRows(rows, lines, false, ctx)
}

// alignedRows is like aligned for rows of a grid. All parts are left-aligned if left is set.
func (e *engine) alignedRows(rows []*mathtree.Row, lines [][]*mathtree.Node, left bool, ctx context) []box {
	segments := make([][]box, len(lines))
	var widths []float32
	for i, nodes := range lines {
		from := 0
		if len(nodes) > 0 {
			from = slices.Index(rows[i].Nodes, nodes[0])
		} else if i > 0 && rows[i] == rows[i-1] {
			last := segments[i-1][len(segments[i-1])-1].lines[0]
			from = last.From + len(last.Stops)
		}
		for {
			end := slices.IndexFunc(nodes, func(n *mathtree.Node) bool { return n.Kind == mathtree.Align })
			part := nodes
			if end >= 0 {
				part = nodes[:end]
			}
			segments[i] = append(segments[i], e.nodes(rows[i], part, from, ctx))
			if end < 0 {
				break
			}
			from += end + 1
			nodes = nodes[end+1:]
		}
		for col, segment := range segments[i] {
			if col == len(widths) {
				widths = append(widths, 0)
			}
			widths[col] = max(widths[col], segment.width)
		}
	}

	result := make([]box, len(lines))
	for i, parts := range segments {
		x := float32(0)
		for col, part := range parts {
			shift := float32(0)
			if col%2 == 0 && len(widths) > 1 && !left {
				shift = widths[col] - part.width // right-aligned
			}
			result[i].add(part, x+shift, 0)
			x += widths[col]
			if col < len(parts)-1 && e.style.Editing {
				mark := e.rule(ctx)
				result[i].rect(x-mark/2, 0.15*e.size(ctx), mark, 0.25*e.size(ctx), accentTone)
				result[i].descent = max(result[i].descent, 0.4*e.size(ctx))
			}
		}
	}
	return result
}

// slot lays out a row, or a placeholder if it is empty.
func (e *engine) slot(row *mathtree.Row, ctx context) box {
	if len(row.Nodes) == 0 {
		return e.placeholder(row, ctx)
	}
	return e.alignedRows([]*mathtree.Row{row}, [][]*mathtree.Node{row.Nodes}, false, ctx)[0]
}

func (e *engine) placeholder(row *mathtree.Row, ctx context) box {
	size := e.size(ctx)
	b := box{width: 0.6 * size, ascent: 0.65 * size, descent: 0.1 * size}
	b.items = []item{{pos: f32.Pt(0.05*size, -0.62*size), size: f32.Pt(0.5*size, 0.69*size), stroke: max(1, 0.04*size), tone: accentTone}}
	if row != nil {
		b.lines = []Line{{Row: row, Stops: []float32{b.width / 2}, Ascent: b.ascent, Descent: b.descent}}
	}
	return b
}

// nodes lays out a part of a row without line breaks and alignment points.
func (e *engine) nodes(row *mathtree.Row, nodes []*mathtree.Node, from int, ctx context) box {
	size := e.size(ctx)
	var b box
	line := Line{Row: row, From: from, Stops: []float32{0}}
	last := opening // so that a first minus has no space
	lastWord := false

	x := float32(0)
	for i := 0; i < len(nodes); i++ {
		n := nodes[i]
		var part box
		var script *mathtree.Node
		if n.Kind == mathtree.Script {
			script = n
			if e.style.Editing {
				part = e.placeholder(nil, ctx)
				part.items[0].tone = mutedTone
			}
		} else {
			part = e.node(n, ctx)
			if i+1 < len(nodes) && nodes[i+1].Kind == mathtree.Script {
				script = nodes[i+1]
			}
		}

		c := part.class
		if c == binary && (last == binary || last == relation || last == opening || last == punctuation || last == largeOperator) {
			c = ordinary // a sign
		}
		if c != binary && last == binary && i == 0 {
			last = ordinary
		}
		if x > 0 || i > 0 {
			gap := spaceBetween(last, c, ctx.level >= scriptLevel) * size
			if last == largeOperator && n.Kind == mathtree.Fence {
				gap = 0
			}
			if n.Space && (part.word || lastWord) {
				gap = max(gap, 0.25*size)
			}
			x += gap
			// The caret is in the middle of the space.
			line.Stops[len(line.Stops)-1] += gap / 2
		} else if part.word && from > 0 && (n.Space || row.Nodes[from-1].Space) {
			x = 0.25 * size // after an alignment point
		}

		if script != nil {
			whole, afterBase := e.script(part, script, ctx)
			b.add(whole, x, 0)
			if n != script {
				line.Stops = append(line.Stops, x+afterBase)
				i++
			}
			x += whole.width
		} else {
			b.add(part, x, 0)
			x += part.width
		}
		line.Stops = append(line.Stops, x)
		last, lastWord = c, part.word && script == nil
	}

	line.Ascent, line.Descent = max(b.ascent, 0.7*size), max(b.descent, 0.2*size)
	b.lines = append([]Line{line}, b.lines...)
	b.width = max(b.width, x)
	return b
}

func (e *engine) node(n *mathtree.Node, ctx context) box {
	size := e.size(ctx)
	switch n.Kind {
	case mathtree.Symbol:
		return e.symbol(n.Text, ctx)
	case mathtree.Text:
		if n.Text == "" {
			b := box{word: true, width: 0.2 * size}
			if e.style.Editing {
				b = e.quoted(b, ctx)
			}
			return b
		}
		b := e.text(ctx.variantText(n.Text), size)
		b.word = true
		if e.style.Editing {
			b = e.quoted(b, ctx)
		}
		return b
	case mathtree.Operator:
		b := e.text(n.Text, size)
		b.class = largeOperator
		b.limits = n.Limits() && ctx.level == displayLevel
		return b
	case mathtree.Spacing:
		b := box{width: map[string]float32{"thin": 1. / 6, "med": 2. / 9, "thick": 5. / 18, "quad": 1, "wide": 2}[n.Src] * size}
		if e.style.Editing {
			t := e.rule(ctx)
			b.rect(0, 0, b.width, t, accentTone)
			b.rect(0, -0.1*size, t, 0.1*size, accentTone)
			b.rect(b.width-t, -0.1*size, t, 0.1*size, accentTone)
		}
		return b
	case mathtree.Break, mathtree.Align:
		return box{}
	case mathtree.Opaque:
		return e.opaque(n.Src, ctx)
	case mathtree.Frac:
		return e.fraction(n, ctx, true)
	case mathtree.Binom:
		return e.enclose("(", ")", e.fraction(n, ctx, false), ctx)
	case mathtree.Root:
		return e.root(n, ctx)
	case mathtree.Fence:
		b := e.enclose(n.Open, n.Close, e.slot(n.Slots[0], ctx), ctx)
		return b
	case mathtree.Grid:
		return e.grid(n, ctx)
	case mathtree.Accent:
		return e.accent(n, ctx)
	case mathtree.Over:
		return e.over(n, ctx)
	case mathtree.Style:
		return e.styled(n, ctx)
	}
	return box{}
}

func (ctx context) variantText(s string) string { return strings.ReplaceAll(s, "\n", " ") }

// quoted marks a text while editing.
func (e *engine) quoted(b box, ctx context) box {
	size := e.size(ctx)
	bg := box{}
	bg.rect(0, -0.8*size, b.width, 1.05*size, fillTone)
	bg.add(b, 0, 0)
	bg.word, bg.width = true, b.width
	return bg
}

func (e *engine) symbol(char string, ctx context) box {
	size := e.size(ctx)
	c := classOf(char)
	if c == largeOperator {
		integral := strings.Contains(integrals, char)
		scale := float32(1)
		if ctx.level == displayLevel {
			scale = 1.45
			if integral {
				scale = 1.7
			}
		}
		b := e.text(char, size*scale)
		// The center is on the axis.
		shift := (b.ascent-b.descent)/2 - e.axis(ctx)
		var centered box
		centered.add(b, 0, shift)
		centered.class = c
		centered.limits = !integral && ctx.level == displayLevel
		if integral {
			centered.slant = 0.15 * size * scale
		}
		return centered
	}

	b := e.text(ctx.variant.styled(char), size)
	b.class = c
	return b
}

func (e *engine) opaque(src string, ctx context) box {
	size := e.size(ctx)
	src = strings.Join(strings.Fields(src), " ")
	if runes := []rune(src); len(runes) > 40 {
		src = string(runes[:39]) + "…"
	}
	r := e.fonts.shape(e.shaper, src, 0.8*size, true)
	pad := 0.2 * size
	b := box{width: r.width + 2*pad, ascent: 0.75 * size, descent: 0.25 * size, word: false}
	b.rect(0, -0.75*size, b.width, size, fillTone)
	b.items = append(b.items, item{pos: f32.Pt(pad, 0), glyphs: r.glyphs})
	return b
}

func (e *engine) fraction(n *mathtree.Node, ctx context, bar bool) box {
	size, axis, rule := e.size(ctx), e.axis(ctx), e.rule(ctx)
	inner := ctx
	inner.level = ctx.level.fraction()
	num, den := e.slot(n.Slots[0], inner), e.slot(n.Slots[1], inner)

	gap := 0.12 * size
	if ctx.level == displayLevel {
		gap = 0.22 * size
	}
	width := max(num.width, den.width) + 0.2*size
	var b box
	b.width = width + 0.1*size
	x := 0.05 * size
	b.add(num, x+(width-num.width)/2, -axis-rule/2-gap-num.descent)
	b.add(den, x+(width-den.width)/2, -axis+rule/2+gap+den.ascent)
	if bar {
		b.rect(x, -axis-rule/2, width, rule, textTone)
	}
	return b
}

// script adds the scripts to a base. It also returns the end of the base.
func (e *engine) script(base box, n *mathtree.Node, ctx context) (box, float32) {
	size := e.size(ctx)
	inner := ctx
	inner.level = ctx.level.script()
	small := e.size(inner)

	var sup, sub box
	if n.Slots[mathtree.Sup] != nil {
		sup = e.slot(n.Slots[mathtree.Sup], inner)
	}
	if n.Slots[mathtree.Sub] != nil {
		sub = e.slot(n.Slots[mathtree.Sub], inner)
	}
	primes := box{}
	if n.Primes > 0 {
		primes = e.text(strings.Repeat("′", n.Primes), size)
	}

	b := box{class: base.class, word: false}
	if base.limits {
		width := max(base.width, sup.width, sub.width)
		x := (width - base.width) / 2
		b.add(base, x, 0)
		b.width = width
		if n.Slots[mathtree.Sup] != nil {
			b.add(sup, (width-sup.width)/2, -base.ascent-0.15*size-sup.descent)
		}
		if n.Slots[mathtree.Sub] != nil {
			b.add(sub, (width-sub.width)/2, base.descent+0.15*size+sub.ascent)
		}
		if n.Primes > 0 {
			b.add(primes, x+base.width, 0)
		}
		return b, x + base.width
	}

	b.add(base, 0, 0)
	b.width = base.width
	x := base.width
	b.add(primes, x+base.slant, 0)
	up := max(0.38*size, base.ascent-0.4*small)
	down := max(0.18*size, base.descent+0.05*size)
	if n.Slots[mathtree.Sup] != nil && n.Slots[mathtree.Sub] != nil {
		// Keep a gap between both.
		if gap := (up - sup.descent) - (sub.ascent - down); gap < 0.15*size {
			down += 0.15*size - gap
		}
	}
	if n.Slots[mathtree.Sup] != nil {
		up = max(up, sup.descent+0.12*size)
		b.add(sup, x+base.slant+primes.width+0.03*size, -up)
	}
	if n.Slots[mathtree.Sub] != nil {
		b.add(sub, x+0.03*size, max(down, sub.ascent-0.4*size))
	}
	b.width += 0.05 * size
	return b, base.width
}

func (e *engine) root(n *mathtree.Node, ctx context) box {
	size, rule := e.size(ctx), e.rule(ctx)
	body := e.slot(n.Slots[0], ctx)
	body.ascent = max(body.ascent, 0.65*size)
	gap := 0.12*size + rule
	top, bottom := body.ascent+gap, max(body.descent, 0.05*size)+0.05*size
	hook := (0.5 + 0.06*(top+bottom)/size) * size

	var b box
	x := float32(0)
	if len(n.Slots) > 1 {
		inner := ctx
		inner.level = scriptScriptLevel
		index := e.slot(n.Slots[1], inner)
		x = max(0, index.width-0.55*hook)
		b.add(index, x+0.45*hook-index.width, -max((top-bottom)*0.45, 0)-index.descent-0.15*size)
	}
	height := top + bottom
	b.line(rule,
		segment{move: true, p: f32.Pt(x+0.05*hook, -(height*0.42 - bottom))},
		segment{p: f32.Pt(x+0.25*hook, -(height*0.5 - bottom))},
		segment{p: f32.Pt(x+0.55*hook, bottom-rule)},
		segment{p: f32.Pt(x+hook, -top+rule/2)},
		segment{p: f32.Pt(x+hook+body.width+0.1*size, -top+rule/2)},
	)
	b.add(body, x+hook+0.05*size, 0)
	b.width = max(b.width, x+hook+body.width+0.12*size)
	b.ascent, b.descent = max(b.ascent, top), max(b.descent, bottom)
	return b
}

// enclose puts delimiters around a box, which are as high as it.
func (e *engine) enclose(open, close string, body box, ctx context) box {
	half := max(body.ascent-e.axis(ctx), body.descent+e.axis(ctx))
	left, right := e.delimiter(open, half, ctx), e.delimiter(close, half, ctx)
	var b box
	b.add(left, 0, 0)
	b.add(body, left.width, 0)
	b.add(right, left.width+body.width, 0)
	b.width = left.width + body.width + right.width
	return b
}

// delimiter returns a delimiter with the given distance of its ends from the axis.
func (e *engine) delimiter(char string, half float32, ctx context) box {
	if char == "" {
		return box{}
	}
	size, axis, rule := e.size(ctx), e.axis(ctx), e.rule(ctx)
	plain := e.text(char, size)
	if half <= plain.height()/2*1.15 {
		var b box
		b.add(plain, 0, (plain.ascent-plain.descent)/2-axis)
		return b
	}
	half *= 0.98

	bar := func(b *box, x float32) { b.rect(x, -axis-half, rule, 2*half, textTone) }
	b := box{ascent: axis + half, descent: half - axis}
	arm := 0.22 * size
	switch char {
	case "|":
		b.width = 0.28 * size
		bar(&b, (b.width-rule)/2)
		return b
	case "‖":
		b.width = 0.45 * size
		bar(&b, 0.13*size)
		bar(&b, 0.32*size-rule)
		return b
	case "[", "⌊", "⌈":
		b.width = 0.4 * size
		bar(&b, 0.12*size)
		if char != "⌊" {
			b.rect(0.12*size, -axis-half, arm, rule, textTone)
		}
		if char != "⌈" {
			b.rect(0.12*size, -axis+half-rule, arm, rule, textTone)
		}
		return b
	case "]", "⌋", "⌉":
		b.width = 0.4 * size
		x := 0.28 * size
		bar(&b, x-rule)
		if char != "⌋" {
			b.rect(x-arm, -axis-half, arm, rule, textTone)
		}
		if char != "⌉" {
			b.rect(x-arm, -axis+half-rule, arm, rule, textTone)
		}
		return b
	}

	// Stretch the glyph. It gets a bit wider, so that it does not look compressed.
	scaleY := 2 * half / plain.height()
	scaleX := min(float32(math.Sqrt(float64(scaleY))), 1.5)
	it := plain.items[0]
	it.scale = f32.Pt(scaleX, scaleY)
	it.pos = f32.Pt(0, -axis+(plain.ascent-plain.descent)/2*scaleY)
	b.items = append(b.items, it)
	b.width = plain.width * scaleX
	return b
}

func (e *engine) grid(n *mathtree.Node, ctx context) box {
	size := e.size(ctx)
	inner := ctx
	inner.level = max(ctx.level, textLevel)
	open, close := gridDelimiters(n)

	rowCount := n.Rows()
	columns := make([][]box, n.Cols)
	ascents, descents := make([]float32, rowCount), make([]float32, rowCount)
	for col := range columns {
		var rows []*mathtree.Row
		var lines [][]*mathtree.Node
		for row := range rowCount {
			cell := n.Slots[row*n.Cols+col]
			rows = append(rows, cell)
			lines = append(lines, cell.Nodes)
		}
		columns[col] = e.alignedRows(rows, lines, n.Name == "cases", inner)
		for row := range rowCount {
			if len(lines[row]) == 0 {
				columns[col][row] = e.placeholder(rows[row], inner)
			}
			ascents[row] = max(ascents[row], columns[col][row].ascent, 0.7*size)
			descents[row] = max(descents[row], columns[col][row].descent, 0.2*size)
		}
	}

	rowGap, colGap := 0.3*size, 0.6*size
	total := rowGap * float32(rowCount-1)
	for row := range rowCount {
		total += ascents[row] + descents[row]
	}
	var body box
	x := float32(0)
	for col, cells := range columns {
		width := float32(0)
		for _, cell := range cells {
			width = max(width, cell.width)
		}
		if col > 0 {
			x += colGap
		}
		y := -e.axis(ctx) - total/2
		for row, cell := range cells {
			y += ascents[row]
			shift := (width - cell.width) / 2
			if n.Name == "cases" {
				shift = 0
			}
			body.add(cell, x+shift, y)
			y += descents[row] + rowGap
		}
		x += width
	}
	body.width = x
	body.ascent, body.descent = total/2+e.axis(ctx), total/2-e.axis(ctx)

	padded := box{}
	padded.add(body, 0.1*size, 0)
	padded.width += 0.1 * size
	return e.enclose(open, close, padded, ctx)
}

// gridDelimiters returns the delimiters of a grid with its named arguments.
func gridDelimiters(n *mathtree.Node) (open, close string) {
	open, close = "(", ")"
	if n.Name == "cases" {
		open, close = "{", ""
	}
	pairs := map[string]string{"(": ")", "[": "]", "{": "}", "|": "|", "||": "||", "‖": "‖", "⟨": "⟩", "⌈": "⌉", "⌊": "⌋"}
	reversed := false
	for _, arg := range n.Args {
		name, value, _ := strings.Cut(arg, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(name) {
		case "reverse":
			reversed = strings.Contains(value, "true")
		case "delim":
			if value == "#none" {
				open, close = "", ""
			}
			parts := strings.Split(value, `"`)
			if len(parts) == 3 && n.Name == "cases" {
				open = parts[1]
			} else if len(parts) == 3 && pairs[parts[1]] != "" {
				open, close = parts[1], pairs[parts[1]]
			} else if len(parts) == 5 {
				open, close = parts[1], parts[3]
			}
		}
	}
	if reversed {
		open, close = "", pairs[open]
	}
	return strings.ReplaceAll(open, "||", "‖"), strings.ReplaceAll(close, "||", "‖")
}

func (e *engine) accent(n *mathtree.Node, ctx context) box {
	size := e.size(ctx)
	body := e.slot(n.Slots[0], ctx)
	char := n.Text
	if n.Name == "dot.triple" {
		char = "˙˙˙"
	}
	scale := float32(1)
	if strings.Contains("→←↔⇀↼", char) {
		scale = 0.6
	}
	r := e.fonts.shape(e.shaper, char, size*scale, false)
	height := r.ascent + r.descent

	var b box
	b.add(body, 0, 0)
	gap := 0.08 * size
	bottom := -max(body.ascent, 0.45*size) - gap
	x := (body.width-(r.right-r.left))/2 - r.left + min(body.slant, 0.1*size)
	b.items = append(b.items, item{pos: f32.Pt(x, bottom-r.descent), glyphs: r.glyphs})
	b.ascent = max(b.ascent, -bottom+height)
	b.class = body.class
	if len(n.Slots[0].Nodes) != 1 {
		b.class = ordinary
	}
	return b
}

func (e *engine) over(n *mathtree.Node, ctx context) box {
	size, rule := e.size(ctx), e.rule(ctx)
	body := e.slot(n.Slots[0], ctx)
	above := strings.HasPrefix(n.Name, "over")
	kind := strings.TrimPrefix(strings.TrimPrefix(n.Name, "over"), "under")

	var annotation box
	if len(n.Slots) > 1 {
		inner := ctx
		inner.level = ctx.level.script()
		annotation = e.slot(n.Slots[1], inner)
	}
	width := max(body.width, annotation.width)
	x := (width - body.width) / 2
	var b box
	b.add(body, x, 0)
	b.width = width

	// The shape is drawn from y towards the outside, which is up or down.
	y, dir := body.descent+0.1*size, float32(1)
	if above {
		y, dir = -body.ascent-0.1*size, -1
	}
	depth := rule
	at := func(fx, fy float32) f32.Point { return f32.Pt(x+fx*body.width, y+dir*fy*0.25*size) }
	switch kind {
	case "line":
		b.rect(x, min(y, y+dir*rule), body.width, rule, textTone)
	case "bracket":
		depth = 0.25 * size
		b.line(rule, segment{move: true, p: at(0, 0)}, segment{p: at(0, 1)}, segment{p: at(1, 1)}, segment{p: at(1, 0)})
	case "paren", "shell":
		depth = 0.25 * size
		b.line(rule, segment{move: true, p: at(0, 0)}, segment{curve: true, c1: at(0.15, 1.3), c2: at(0.85, 1.3), p: at(1, 0)})
	default:
		depth = 0.3 * size
		b.line(rule,
			segment{move: true, p: at(0, 0)},
			segment{curve: true, c1: at(0.02, 1), c2: at(0.48, 0.1), p: at(0.5, 1.2)},
			segment{curve: true, c1: at(0.52, 0.1), c2: at(0.98, 1), p: at(1, 0)})
	}
	if above {
		b.ascent = max(b.ascent, -y+depth)
	} else {
		b.descent = max(b.descent, y+depth)
	}
	if len(n.Slots) > 1 {
		if above {
			b.add(annotation, (width-annotation.width)/2, y-depth-0.1*size-annotation.descent)
		} else {
			b.add(annotation, (width-annotation.width)/2, y+depth+0.1*size+annotation.ascent)
		}
	}
	return b
}

func (e *engine) styled(n *mathtree.Node, ctx context) box {
	inner := ctx
	switch n.Name {
	case "bold":
		inner.variant.bold = true
	case "upright":
		inner.variant.upright = true
	case "italic":
		inner.variant.upright = false
	case "bb", "cal", "scr", "frak", "sans", "mono":
		inner.variant.alphabet = n.Name
	case "serif":
		inner.variant.alphabet = ""
	case "display":
		inner.level = displayLevel
	case "inline":
		inner.level = textLevel
	case "script":
		inner.level = scriptLevel
	case "sscript":
		inner.level = scriptScriptLevel
	}
	body := e.slot(n.Slots[0], inner)
	single := len(n.Slots[0].Nodes) == 1
	if single {
		first := e.node(n.Slots[0].Nodes[0], inner)
		body.class, body.limits, body.slant = first.class, first.limits, first.slant
	}
	switch n.Name {
	case "limits":
		body.limits = true
	case "scripts":
		body.limits = false
	case "cancel":
		body.line(e.rule(ctx), segment{move: true, p: f32.Pt(0, body.descent)}, segment{p: f32.Pt(body.width, -body.ascent)})
	}
	return body
}

// Paint draws the formula. The origin is its top left corner.
func (l *Layout) Paint(ops *op.Ops, shaper *text.Shaper, colors Colors) {
	defer op.Affine(f32.AffineId().Offset(f32.Pt(l.margin, l.ascent+l.margin))).Push(ops).Pop()
	for _, it := range l.items {
		it.paint(ops, shaper, colors.of(it.tone))
	}
}

func (it *item) paint(ops *op.Ops, shaper *text.Shaper, fill color.NRGBA) {
	switch {
	case len(it.glyphs) > 0:
		t := f32.AffineId()
		if it.scale != (f32.Point{}) {
			t = t.Scale(f32.Point{}, it.scale)
		}
		t = t.Offset(it.pos)
		defer op.Affine(t.Offset(f32.Point{})).Push(ops).Pop()
		// The outline starts at the first glyph.
		defer op.Affine(f32.AffineId().Offset(f32.Pt(px(it.glyphs[0].X), 0))).Push(ops).Pop()
		paint.FillShape(ops, fill, clip.Outline{Path: shaper.Shape(it.glyphs)}.Op())
	case len(it.path) > 0:
		var path clip.Path
		path.Begin(ops)
		for _, s := range it.path {
			switch p := s.p.Add(it.pos); {
			case s.move:
				path.MoveTo(p)
			case s.curve:
				path.CubeTo(s.c1.Add(it.pos), s.c2.Add(it.pos), p)
			default:
				path.LineTo(p)
			}
		}
		paint.FillShape(ops, fill, clip.Stroke{Path: path.End(), Width: it.stroke}.Op())
	default:
		var path clip.Path
		path.Begin(ops)
		path.MoveTo(it.pos)
		path.LineTo(it.pos.Add(f32.Pt(it.size.X, 0)))
		path.LineTo(it.pos.Add(it.size))
		path.LineTo(it.pos.Add(f32.Pt(0, it.size.Y)))
		path.Close()
		if it.stroke > 0 {
			paint.FillShape(ops, fill, clip.Stroke{Path: path.End(), Width: it.stroke}.Op())
		} else {
			paint.FillShape(ops, fill, clip.Outline{Path: path.End()}.Op())
		}
	}
}

// CaretAt returns the line and the position of the caret before a node.
func (l *Layout) CaretAt(row *mathtree.Row, pos int) (line Line, x float32, ok bool) {
	for _, line := range l.lines {
		if line.Row == row && pos >= line.From && pos < line.From+len(line.Stops) {
			line.Y += l.ascent + l.margin
			return line, line.Stops[pos-line.From] + l.margin, true
		}
	}
	return Line{}, 0, false
}

// Hit returns the position of the caret which is closest to a point.
func (l *Layout) Hit(p f32.Point) (row *mathtree.Row, pos int) {
	p = p.Sub(f32.Pt(l.margin, l.ascent+l.margin))
	best := float32(math.Inf(1))
	for _, line := range l.lines {
		left, right := line.Stops[0], line.Stops[0]
		for _, stop := range line.Stops {
			left, right = min(left, stop), max(right, stop)
		}
		dx := max(left-p.X, p.X-right, 0)
		dy := max(line.Y-line.Ascent-p.Y, p.Y-line.Y-line.Descent, 0)
		// Prefer the innermost row.
		distance := (dx+dy)*1e3 + (right-left)*0.01 + line.Ascent + line.Descent
		if distance >= best {
			continue
		}
		best, row = distance, line.Row
		nearest := float32(math.Inf(1))
		for i, stop := range line.Stops {
			if d := max(stop-p.X, p.X-stop); d < nearest {
				nearest, pos = d, line.From+i
			}
		}
	}
	return row, pos
}

// Vertical returns the position above or below the caret in another line of the formula.
func (l *Layout) Vertical(row *mathtree.Row, pos int, down bool) (int, bool) {
	line, x, ok := l.CaretAt(row, pos)
	if !ok {
		return 0, false
	}
	best, found := 0, false
	bestY, bestX := float32(math.Inf(1)), float32(math.Inf(1))
	for _, other := range l.lines {
		y := other.Y + l.ascent + l.margin
		dy := y - line.Y
		if !down {
			dy = -dy
		}
		if other.Row != row || dy <= 0 || dy > bestY {
			continue
		}
		if dy < bestY {
			bestY, bestX = dy, float32(math.Inf(1))
		}
		for i, stop := range other.Stops {
			if d := max(stop+l.margin-x, x-stop-l.margin); d < bestX {
				bestX, best, found = d, other.From+i, true
			}
		}
	}
	return best, found
}
