package formula

import (
	"cmp"
	"image"
	"slices"
	"sync"

	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/typst/mathtree"
	"looz.ws/typstify/typst/symbols"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets"
)

// structure is a button of the palette. Its preview is the source code itself, unless it is
// set.
type structure struct {
	name    string
	source  string
	preview string
}

// structures are the elements which are filled in by the user. The names are translated
// when they are displayed.
var structures = []structure{
	{"Fraction", `()/()`, ""},
	{"Superscript", `""^()`, ""},
	{"Subscript", `""_()`, ""},
	{"Subscript and Superscript", `""_()^()`, ""},
	{"Square Root", `sqrt("")`, ""},
	{"Root", `root("", "")`, ""},
	{"Parentheses", `()`, ""},
	{"Brackets", `[]`, ""},
	{"Braces", `{}`, ""},
	{"Absolute Value", `abs("")`, ""},
	{"Norm", `norm("")`, ""},
	{"Sum", `sum_()^()`, ""},
	{"Product", `product_()^()`, ""},
	{"Integral", `integral_()^()`, ""},
	{"Limit", `lim_()`, ""},
	{"Matrix", `mat("", ""; "", "")`, ""},
	{"Vector", `vec("", "")`, ""},
	{"Cases", `cases("", "")`, ""},
	{"Binomial", `binom("", "")`, ""},
	{"Hat", `hat("")`, ""},
	{"Vector Arrow", `arrow("")`, ""},
	{"Bar", `overline("")`, ""},
	{"Dot Accent", `dot("")`, ""},
	{"Brace Below", `underbrace("", "")`, ""},
	{"Brace Above", `overbrace("", "")`, ""},
	{"Blackboard Bold", `bb("")`, `bb(R)`},
	{"Calligraphic", `cal("")`, `cal(L)`},
	{"Bold", `bold("")`, `bold(v)`},
	{"Text", `"text"`, ""},
}

// recent are the symbols which were inserted last. They are shared by all windows.
var recent struct {
	sync.Mutex
	symbols []symbols.Symbol
}

const maxRecent = 24

func addRecent(s symbols.Symbol) {
	recent.Lock()
	defer recent.Unlock()
	list := slices.DeleteFunc(slices.Clone(recent.symbols), func(r symbols.Symbol) bool { return r.Char == s.Char })
	recent.symbols = slices.Insert(list, 0, s)
	if len(recent.symbols) > maxRecent {
		recent.symbols = recent.symbols[:maxRecent]
	}
}

func recentSymbols() []symbols.Symbol {
	recent.Lock()
	defer recent.Unlock()
	return slices.Clone(recent.symbols)
}

const maxFoundSymbols = 120

// Palette offers structures and symbols.
type Palette struct {
	fonts      Fonts
	previews   []*Layout
	previewKey float32
	structures []tipButton

	search   widget.Editor
	category int // -1 for the recent symbols
	tabs     []widget.Clickable
	list     widget.List
	symbols  []tipButton
	shown    []symbols.Symbol
}

// tipButton is a button with a tooltip.
type tipButton struct {
	widget.Clickable
	tip widgets.TipArea
}

// Update calls insert for a clicked element.
func (p *Palette) Update(gtx C, insert func(source string, n *mathtree.Node)) {
	if p.structures == nil {
		p.structures = make([]tipButton, len(structures))
		p.tabs = make([]widget.Clickable, len(symbols.Categories())+1)
		p.search.SingleLine = true
		p.search.Submit = true
		p.list.Axis = layout.Vertical
		p.show()
	}

	for i := range p.structures {
		if p.structures[i].Clicked(gtx) {
			insert(structures[i].source, nil)
		}
	}
	for i := range p.tabs {
		if p.tabs[i].Clicked(gtx) {
			p.category = i - 1
			p.search.SetText("")
			p.show()
		}
	}
	insertSymbol := func(s symbols.Symbol) {
		addRecent(s)
		insert(s.Name, mathtree.NewSymbol(s.Name, s.Char))
	}
	for i := range min(len(p.symbols), len(p.shown)) {
		if p.symbols[i].Clicked(gtx) {
			insertSymbol(p.shown[i])
		}
	}
	for {
		evt, ok := p.search.Update(gtx)
		if !ok {
			break
		}
		switch evt.(type) {
		case widget.ChangeEvent:
			p.show()
		case widget.SubmitEvent:
			if len(p.shown) > 0 && p.search.Text() != "" {
				insertSymbol(p.shown[0])
				p.search.SetText("")
				p.show()
			}
		}
	}
}

// show selects the displayed symbols.
func (p *Palette) show() {
	p.list.Position = layout.Position{}
	switch query := p.search.Text(); {
	case query != "":
		p.shown = symbols.Search(query, maxFoundSymbols)
	case p.category < 0:
		p.shown = recentSymbols()
	default:
		p.shown = symbols.Categories()[p.category].Symbols
	}
	if len(p.symbols) < len(p.shown) {
		p.symbols = append(p.symbols, make([]tipButton, len(p.shown)-len(p.symbols))...)
	}
}

func (b *tipButton) layout(gtx C, th *theme.Theme, tip string, size image.Point, w layout.Widget) D {
	gtx.Constraints.Min = image.Point{}
	b.tip.Direction = layout.S
	return widgets.TipIconButton(th, &b.tip, tip).Layout(gtx, func(gtx C) D {
		gtx.Constraints = layout.Exact(size)
		return b.Clickable.Layout(gtx, func(gtx C) D {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(tip).Add(gtx.Ops)
			if b.Hovered() {
				widgets.FillRounded(gtx, size, widgets.Radius, widgets.HoverColor(th))
			}
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				return w(gtx)
			})
		})
	})
}

// layoutStructures displays the buttons for fractions, roots etc.
func (p *Palette) layoutStructures(gtx C, th *theme.Theme) D {
	size := float32(gtx.Sp(th.TextSize * 1.05))
	if p.previews == nil || p.previewKey != size {
		p.previewKey, p.previews = size, nil
		for _, s := range structures {
			row, err := mathtree.Parse(cmp.Or(s.preview, s.source))
			if err != nil {
				panic(err) // checked by the tests
			}
			p.previews = append(p.previews, p.fonts.Layout(th.Shaper, row, Style{Size: size, Editing: true}))
		}
	}

	height := gtx.Dp(unit.Dp(42))
	buttons := make([]layout.Widget, len(structures))
	for i := range structures {
		preview := p.previews[i]
		buttons[i] = func(gtx C) D {
			width := max(gtx.Dp(unit.Dp(36)), preview.Size().X+gtx.Dp(unit.Dp(6)))
			return p.structures[i].layout(gtx, th, i18n.Translate(structures[i].name), image.Pt(width, height), func(gtx C) D {
				return p.layoutPreview(gtx, th, preview, height)
			})
		}
	}
	return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx, buttons...)
}

func (p *Palette) layoutPreview(gtx C, th *theme.Theme, preview *Layout, height int) D {
	size := preview.Size()
	if size.Y > height {
		// Large ones like matrices are scaled down.
		scale := float32(height) / float32(size.Y)
		defer op.Affine(scaled(scale)).Push(gtx.Ops).Pop()
		size = image.Pt(int(float32(size.X)*scale), height)
	}
	colors := ThemeColors(th)
	colors.Text = widgets.MutedColor(th)
	preview.Paint(gtx.Ops, th.Shaper, colors)
	return D{Size: size}
}

func (p *Palette) layoutTabs(gtx C, th *theme.Theme) D {
	var tabs []layout.Widget
	for i := range p.tabs {
		title := i18n.Translate("Recent")
		if i > 0 {
			title = i18n.Translate(symbols.Categories()[i-1].Title)
		} else if len(recentSymbols()) == 0 {
			continue
		}
		active := p.category == i-1 && p.search.Len() == 0
		tabs = append(tabs, func(gtx C) D {
			inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}
			return widgets.Row(gtx, th, &p.tabs[i], active, inset, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, title)
				lb.MaxLines = 1
				lb.Color = widgets.MutedColor(th)
				if active {
					lb.Color = th.ContrastBg
				}
				return lb.Layout(gtx)
			})
		})
	}

	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(12))}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return widgets.Flow{Gap: unit.Dp(2)}.Layout(gtx, tabs...) }),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(180))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layoutInput(gtx, th, func(gtx C) D {
				ed := material.Editor(th.Theme, &p.search, i18n.Translate("Search symbols"))
				ed.TextSize = th.TextSize * 0.95
				ed.HintColor = widgets.FaintColor(th)
				ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				return ed.Layout(gtx)
			})
		}),
	)
}

func layoutInput(gtx C, th *theme.Theme, w layout.Widget) D {
	card := widgets.CardStyle{
		Fill: th.Bg, Border: widgets.LineColor(th), Radius: widgets.Radius,
		Inset: layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(9), Right: unit.Dp(9)},
	}
	return card.Layout(gtx, w)
}

// layoutSymbols displays the symbols of the selected category in several rows.
func (p *Palette) layoutSymbols(gtx C, th *theme.Theme) D {
	if len(p.shown) == 0 {
		return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize, i18n.Translate("No results"))
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		})
	}

	size := gtx.Dp(unit.Dp(34))
	columns := max(1, (gtx.Constraints.Max.X-gtx.Dp(unit.Dp(12)))/size)
	rows := (len(p.shown) + columns - 1) / columns
	list := material.List(th.Theme, &p.list)
	list.AnchorStrategy = material.Overlay
	list.ScrollbarStyle = utils.MakeScrollbar(th.Theme, &p.list.Scrollbar, misc.WithAlpha(th.Fg, 0x30))
	return list.Layout(gtx, rows, func(gtx C, row int) D {
		for col := range columns {
			i := row*columns + col
			if i >= len(p.shown) {
				break
			}
			stack := op.Offset(image.Pt(col*size, 0)).Push(gtx.Ops)
			p.layoutSymbol(gtx, th, i, size)
			stack.Pop()
		}
		return D{Size: image.Pt(gtx.Constraints.Max.X, size)}
	})
}

func (p *Palette) layoutSymbol(gtx C, th *theme.Theme, i, size int) {
	s := p.shown[i]
	p.symbols[i].layout(gtx, th, s.Name, image.Pt(size, size), func(gtx C) D {
		defer clip.Rect{Max: image.Pt(size, size)}.Push(gtx.Ops).Pop()
		lb := material.Label(th.Theme, th.TextSize*1.35, symbols.Plain(s.Char))
		lb.Font = mathFont
		lb.Alignment = text.Middle
		lb.MaxLines = 1
		return lb.Layout(gtx)
	})
}
