// Package visual displays Typst documents like a word processor, and edits them in place.
//
// The source code in the text editor is the only state. It is parsed after every change, and
// every edit is a small change of it, see the package richdoc.
package visual

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"

	"acribo/typst/markup"
	"acribo/typst/mathtree"
	"acribo/typst/richdoc"
	"acribo/ui/formula"
)

const codeFace = "Hack, monospace"

// blockLayout is a block with a fixed width. All positions are relative to its top left.
type blockLayout struct {
	kind   richdoc.Kind
	height float32
	lines  []line
	// formula is displayed at origin, unless there is an image of it.
	formula *formula.Layout
	image   *paint.ImageOp
	origin  f32.Point
	size    f32.Point
	// scale is the size of the pixels of the image, or 0 for its original size.
	scale float32
	// label is displayed instead of an image, or in a divider.
	label     string
	isDivider bool
	// prefix is displayed before the first line.
	prefix []text.Glyph
	// card is the area of code.
	cardTop, cardBottom float32
	// marker is the position of the marker of a list.
	markerX float32
}

// line is a line of text. It has a stop for every position of the caret.
type line struct {
	y, ascent, descent float32
	from               int
	stops              []float32
	pieces             []piece
}

func (l *line) to() int { return l.from + len(l.stops) - 1 }

// shift moves the content to the right.
func (l *line) shift(dx float32) {
	if dx <= 0 {
		return
	}
	for i := range l.stops {
		l.stops[i] += dx
	}
	for i := range l.pieces {
		l.pieces[i].x += dx
	}
}

// piece is a part of a line with the same style.
type piece struct {
	from, to int
	x, width float32
	style    markup.Style
	kind     markup.SpanKind
	glyphs   []text.Glyph
	formula  *formula.Layout
	// chip is set for code which is displayed as it is.
	chip bool
	// cite is set for a citation, and missing if its key is not known.
	cite, missing bool
}

// textStyle is the font of a block.
type textStyle struct {
	face  font.Typeface
	size  float32
	bold  bool
	code  bool
	width float32
	left  float32
	// chip is the size of code in the text, which does not grow with a heading.
	chip float32
	// align is the position of short lines: 0 for left, and 1 for right.
	align float32
	// indent is the space before the first line.
	indent float32
}

// cell is an item before it is assigned to a line.
type cell struct {
	width           float32
	glyphs          []text.Glyph
	group           int
	ascent, descent float32
	formula         *formula.Layout
	chip            bool
	cite, missing   bool
}

type shaper struct {
	*text.Shaper
	fonts formula.Fonts
	// cite returns the text for a citation. It is described at citationLabel.
	cite func(source string) (label string, missing, ok bool)
}

func px(v fixed.Int26_6) float32 { return float32(v) / 64 }

func (s *shaper) shape(f font.Font, size float32, str string) []text.Glyph {
	s.LayoutString(text.Parameters{Font: f, PxPerEm: fixed.Int26_6(size * 64), MaxWidth: 1e6, DisableSpaceTrim: true}, str)
	var glyphs []text.Glyph
	for {
		g, ok := s.NextGlyph()
		if !ok {
			return glyphs
		}
		if g.Flags&text.FlagParagraphBreak == 0 {
			glyphs = append(glyphs, g)
		}
	}
}

func (ts textStyle) font(style markup.Style, code bool) (font.Font, float32) {
	f := font.Font{Typeface: ts.face}
	size := ts.size
	if ts.code || code || style&markup.Code != 0 {
		f.Typeface = codeFace
		size *= 0.92
	}
	if ts.bold || style&markup.Bold != 0 {
		f.Weight = font.Bold
	}
	if style&markup.Italic != 0 {
		f.Style = font.Italic
	}
	if style&(markup.Super|markup.Sub) != 0 {
		size *= 0.65
	}
	return f, size
}

const maxChipLength = 48

// chipText shortens code which is displayed inside of text.
func chipText(source string) string {
	source = strings.Join(strings.Fields(source), " ")
	if runes := []rune(source); len(runes) > maxChipLength {
		return string(runes[:maxChipLength-1]) + "…"
	}
	return source
}

// cells shapes all items. Text with the same font is shaped together.
func (s *shaper) cells(items []richdoc.Item, ts textStyle) []cell {
	cells := make([]cell, len(items))
	isText := func(it richdoc.Item) bool {
		return it.IsText() || it.Kind == markup.SoftBreak
	}
	const fontStyles = markup.Bold | markup.Italic | markup.Code | markup.Super | markup.Sub
	for i := 0; i < len(items); {
		it := items[i]
		switch {
		case it.Kind == markup.LineBreak:
			i++
			continue
		case !isText(it):
			cells[i] = s.atom(it, ts)
			cells[i].group = i
			i++
			continue
		}

		end := i
		var str strings.Builder
		for end < len(items) && isText(items[end]) && items[end].Style&fontStyles == it.Style&fontStyles {
			str.WriteString(strings.Map(func(r rune) rune {
				if r == '\n' || r == '\t' || r == '\r' {
					return ' '
				}
				return r
			}, items[end].Text))
			end++
		}
		f, size := ts.font(it.Style, false)
		glyphs := s.shape(f, size, str.String())
		s.assign(cells[i:end], items[i:end], glyphs, i)
		i = end
	}
	return cells
}

// assign distributes the glyphs to the items with their characters.
func (s *shaper) assign(cells []cell, items []richdoc.Item, glyphs []text.Glyph, group int) {
	index, runes := 0, 0 // runes of the current item which have been used
	start, width := 0, float32(0)
	for i, g := range glyphs {
		width += px(g.Advance)
		if g.Flags&text.FlagClusterBreak == 0 {
			continue
		}
		first := index
		for left := int(g.Runes); left > 0 && index < len(items); {
			size := len([]rune(items[index].Text)) - runes
			if left < size {
				runes += left
				break
			}
			left -= size
			runes = 0
			index++
		}
		last := max(index-1, first)
		if first >= len(items) {
			break
		}
		for n := first; n <= last; n++ {
			c := &cells[n]
			c.group = group
			c.width += width / float32(last-first+1)
			c.ascent, c.descent = max(c.ascent, px(g.Ascent)), max(c.descent, px(g.Descent))
		}
		if c := &cells[first]; c.glyphs == nil {
			c.glyphs = glyphs[start : i+1]
		} else {
			c.glyphs = append(c.glyphs[:len(c.glyphs):len(c.glyphs)], glyphs[start:i+1]...)
		}
		start, width = i+1, 0
	}
}

// atom shapes an element which is not text.
func (s *shaper) atom(it richdoc.Item, ts textStyle) cell {
	if it.Kind == markup.InlineMath {
		runes := []rune(it.Text)
		if row, err := mathtree.Parse(strings.TrimSpace(string(runes[1 : len(runes)-1]))); err == nil && len(row.Nodes) > 0 {
			l := s.fonts.Layout(s.Shaper, row, formula.Style{Size: ts.size * 1.08})
			size := l.Size()
			return cell{width: float32(size.X), ascent: float32(l.Baseline()), descent: float32(size.Y - l.Baseline()), formula: l}
		}
	}
	if it.Kind == markup.Comment {
		// Only a marker is displayed. It has a color if it is listed in the sidebar.
		return cell{chip: true, cite: markup.IsNote(it.Text), width: ts.size * 1.15}
	}
	label, cite, missing := it.Text, false, false
	if s.cite != nil {
		if text, unknown, ok := s.cite(it.Text); ok {
			label, cite, missing = text, true, unknown
		}
	}
	f, size := ts.font(0, it.Kind != markup.Reference && !cite)
	if ts.chip > 0 {
		size = ts.chip
	}
	size *= 0.9
	if note, ok := footnoteText(label); ok {
		label = "† " + note
	}
	c := cell{chip: true, cite: cite, missing: missing, glyphs: s.shape(f, size, chipText(label))}
	for _, g := range c.glyphs {
		c.width += px(g.Advance)
		c.ascent, c.descent = max(c.ascent, px(g.Ascent)), max(c.descent, px(g.Descent))
	}
	c.width += ts.size * 0.6 // the padding
	return c
}

func breaksAfter(it richdoc.Item) bool {
	if it.Kind == markup.SoftBreak {
		return true
	}
	if !it.IsText() || it.Text == "\u00a0" {
		return false
	}
	r := []rune(it.Text)[0]
	return unicode.IsSpace(r) || r == '-' || r == '–' || r == '/' || isIdeographic(r)
}

func isIdeographic(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

func isSpace(it richdoc.Item) bool {
	return it.Kind == markup.SoftBreak || it.IsText() && strings.TrimSpace(it.Text) == "" && it.Text != "\u00a0"
}

const lineSpacing = 1.3

// layoutText breaks the items into lines, starting at y. It returns the end of the last line.
func (s *shaper) layoutText(b *blockLayout, items []richdoc.Item, ts textStyle, y float32) float32 {
	cells := s.cells(items, ts)
	f, size := ts.font(0, false)
	base := s.shape(f, size, "x")
	ascent, descent := ts.size, ts.size*0.3
	if len(base) > 0 {
		ascent, descent = px(base[0].Ascent), px(base[0].Descent)
	}

	for start := 0; ; {
		end, width := start, float32(0)
		if start == 0 {
			width = ts.indent
		}
		opportunity := -1
		for ; end < len(items); end++ {
			if items[end].Kind == markup.LineBreak {
				break
			}
			// A space at the end of a line needs no place.
			if width += cells[end].width; width > ts.width && end > start && !isSpace(items[end]) {
				if opportunity > start {
					end = opportunity
				}
				break
			}
			if breaksAfter(items[end]) || end+1 < len(items) && items[end+1].IsText() && isIdeographic([]rune(items[end+1].Text)[0]) {
				opportunity = end + 1
			}
		}

		l := line{from: start, ascent: ascent, descent: descent}
		x := ts.left
		if start == 0 {
			x += ts.indent
		}
		for i := start; i < end; i++ {
			c := cells[i]
			l.stops = append(l.stops, x)
			l.ascent, l.descent = max(l.ascent, c.ascent), max(l.descent, c.descent)
			p := piece{from: i, to: i + 1, x: x, width: c.width, style: items[i].Style, kind: items[i].Kind, glyphs: c.glyphs, formula: c.formula, chip: c.chip, cite: c.cite, missing: c.missing}
			x += c.width
			if n := len(l.pieces); n > 0 && c.formula == nil && !c.chip {
				if last := &l.pieces[n-1]; last.formula == nil && !last.chip && last.style == p.style && cells[i-1].group == c.group {
					last.glyphs = append(last.glyphs[:len(last.glyphs):len(last.glyphs)], p.glyphs...)
					last.width += p.width
					last.to = i + 1
					continue
				}
			}
			l.pieces = append(l.pieces, p)
		}
		l.stops = append(l.stops, x)
		l.shift((ts.left + ts.width - x) * ts.align)

		height := (l.ascent + l.descent) * lineSpacing
		l.y = y + (height-l.ascent-l.descent)/2 + l.ascent
		y += height
		b.lines = append(b.lines, l)

		if end >= len(items) {
			return y
		}
		start = end
		if items[end].Kind == markup.LineBreak {
			start++
			if start == len(items) {
				// The caret can be placed after the line break.
				b.lines = append(b.lines, line{from: start, y: y + (height-ascent-descent)/2 + ascent, ascent: ascent, descent: descent, stops: []float32{ts.left + ts.width*ts.align}})
				return y + (ascent+descent)*lineSpacing
			}
		}
	}
}

// caret returns the line of a position and its horizontal position. At the end of a wrapped
// line it is at the start of the next one.
func (b *blockLayout) caret(index int) (line, float32) {
	if len(b.lines) == 0 {
		x := b.origin.X
		if index > 0 {
			x += b.size.X
		}
		return line{y: b.origin.Y + b.size.Y, ascent: b.size.Y}, x
	}
	n := b.lineOf(index)
	l := b.lines[n]
	return l, l.stops[min(max(index-l.from, 0), len(l.stops)-1)]
}

func (b *blockLayout) lineOf(index int) int {
	found := 0
	for i, l := range b.lines {
		if l.from <= index {
			found = i
		}
	}
	return found
}

// indexAt returns the position in a line which is closest to x.
func (b *blockLayout) indexAt(n int, x float32) int {
	l := b.lines[n]
	best, distance := l.from, float32(math.Inf(1))
	for i, stop := range l.stops {
		if n+1 < len(b.lines) && b.lines[n+1].from == l.from+i {
			break // It is the start of the next line.
		}
		if d := float32(math.Abs(float64(stop - x))); d < distance {
			best, distance = l.from+i, d
		}
	}
	return best
}

// hit returns the position which is closest to a point.
func (b *blockLayout) hit(p f32.Point) int {
	if len(b.lines) == 0 {
		if p.X > b.origin.X+b.size.X/2 {
			return 1
		}
		return 0
	}
	for i, l := range b.lines {
		if i == len(b.lines)-1 || p.Y < (l.y+l.descent+b.lines[i+1].y-b.lines[i+1].ascent)/2 {
			return b.indexAt(i, p.X)
		}
	}
	return 0
}

// pieceAt returns the part of the text at a point.
func (b *blockLayout) pieceAt(p f32.Point) (piece, bool) {
	for _, l := range b.lines {
		if p.Y < l.y-l.ascent || p.Y > l.y+l.descent {
			continue
		}
		for _, piece := range l.pieces {
			if p.X >= piece.x && p.X < piece.x+piece.width {
				return piece, true
			}
		}
	}
	return piece{}, false
}

func fillRect(ops *op.Ops, x0, y0, x1, y1, radius float32, fill color.NRGBA) {
	rect := clip.RRect{Rect: rectangle(x0, y0, x1, y1), NW: int(radius), NE: int(radius), SW: int(radius), SE: int(radius)}
	paint.FillShape(ops, fill, rect.Op(ops))
}

func paintGlyphs(ops *op.Ops, s *text.Shaper, glyphs []text.Glyph, x, y float32, fill color.NRGBA) {
	if len(glyphs) == 0 {
		return
	}
	defer op.Affine(f32.AffineId().Offset(f32.Pt(x, y))).Push(ops).Pop()
	paint.FillShape(ops, fill, clip.Outline{Path: s.Shape(glyphs)}.Op())
	if bitmaps := s.Bitmaps(glyphs); bitmaps != (op.CallOp{}) {
		bitmaps.Add(ops)
	}
}

func rectangle(x0, y0, x1, y1 float32) image.Rectangle {
	round := func(v float32) int { return int(math.Round(float64(v))) }
	return image.Rect(round(x0), round(y0), round(x1), round(y1))
}
