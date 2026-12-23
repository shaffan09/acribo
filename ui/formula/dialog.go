package formula

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/keymap"
	"looz.ws/typstify/typst"
	"looz.ws/typstify/typst/mathtree"
	"looz.ws/typstify/utils"
	"looz.ws/typstify/widgets"
)

var DialogViewID = view.NewViewID("FormulaDialogView")

const (
	renderDebounce = 350 * time.Millisecond
	renderTimeout  = 20 * time.Second
)

// Result is the formula which is returned by the dialog. Source has no dollar signs.
type Result struct {
	Source  string
	Display bool
}

// Intent opens the dialog for a formula. An empty one is created if source is empty.
func Intent(formula Result, onConfirm func(Result) error) view.Intent {
	return view.Intent{
		Target:      DialogViewID,
		ShowAsModal: true,
		Params:      map[string]any{"formula": formula, "onConfirm": onConfirm},
	}
}

// Dialog edits a formula. It can be changed directly, or as source code.
type Dialog struct {
	*view.BaseView
	queue     utils.UIQueue
	onConfirm func(Result) error
	isNew     bool

	canvas  Canvas
	palette Palette
	code    widget.Editor
	display widget.Bool
	// source is the current source code. It is not changed by opening the dialog, so that
	// the formatting of the user is kept.
	source string
	// revision of the canvas for source.
	revision int
	// parseErr is set if the source can't be edited in the canvas.
	parseErr error
	opened   bool

	inlineBtn, displayBtn                            widget.Clickable
	addRowBtn, addColBtn, deleteRowBtn, deleteColBtn widget.Clickable
	cancelBtn, confirmBtn                            widget.Clickable
	confirmErr                                       error

	render rendering
}

// rendering is the output of Typst for the source.
type rendering struct {
	debouncer utils.Debouncer
	cancel    context.CancelFunc
	key       renderKey
	image     paint.ImageOp
	hasImage  bool
	err       error
}

type renderKey struct {
	source  string
	display bool
	size    float32
	color   color.NRGBA
}

// NewDialog returns the dialog. invalidate requests a new frame.
func NewDialog(invalidate func()) view.View {
	d := &Dialog{BaseView: &view.BaseView{}}
	d.queue.Invalidate = invalidate
	d.render.debouncer.Debounce = renderDebounce
	return d
}

func (d *Dialog) ID() view.ViewID { return DialogViewID }

func (d *Dialog) Title() string {
	if d.isNew {
		return i18n.Translate("Insert Formula")
	}
	return i18n.Translate("Edit Formula")
}

func (d *Dialog) OnNavTo(intent view.Intent) error {
	d.BaseView.OnNavTo(intent)
	formula, ok := intent.Params["formula"].(Result)
	onConfirm, ok2 := intent.Params["onConfirm"].(func(Result) error)
	if !ok || !ok2 || onConfirm == nil {
		return errors.New("missing mandatory params")
	}
	d.onConfirm = onConfirm
	d.source = strings.TrimSpace(formula.Source)
	d.isNew = d.source == ""
	d.display.Value = formula.Display
	d.code.SetText(d.source)
	d.parse()
	return nil
}

func (d *Dialog) OnFinish() {
	d.BaseView.OnFinish()
	d.render.debouncer.Stop()
	if d.render.cancel != nil {
		d.render.cancel()
	}
}

// parse shows the source in the canvas.
func (d *Dialog) parse() {
	row, err := mathtree.Parse(d.source)
	d.parseErr = err
	if err != nil {
		return
	}
	if d.opened {
		d.canvas.Editor().Replace(row)
	} else {
		d.canvas.SetFormula(row)
	}
	d.revision = d.canvas.Editor().Revision()
}

func (d *Dialog) insert(source string, n *mathtree.Node) {
	if d.parseErr != nil {
		// Only the code can be edited.
		d.code.Insert(source + " ")
		d.source = d.code.Text()
		d.parse()
		return
	}

	e := d.canvas.Editor()
	switch {
	case n != nil:
		e.Insert(n)
	case source == `"text"`:
		e.StartText()
	case strings.HasPrefix(source, `""`):
		// The scripts belong to the symbol before the caret.
		e.AddScripts(strings.Contains(source, "_"), strings.Contains(source, "^"))
	default:
		row, err := mathtree.Parse(source)
		if err != nil {
			return
		}
		e.InsertStructure(row)
	}
	d.canvas.Focus()
}

func (d *Dialog) confirm() {
	source := strings.TrimSpace(d.source)
	if source == "" {
		d.OnFinish()
		return
	}
	if d.confirmErr = d.onConfirm(Result{Source: source, Display: d.display.Value}); d.confirmErr == nil {
		d.OnFinish()
	}
}

func (d *Dialog) update(gtx C) {
	d.queue.Run()
	if !d.opened {
		d.opened = true
		if d.parseErr != nil {
			gtx.Execute(key.FocusCmd{Tag: &d.code})
		} else {
			d.canvas.Focus()
		}
	}

	for {
		// It works with every focused button.
		evt, ok := gtx.Event(key.Filter{Name: key.NameReturn, Required: key.ModShortcut})
		if !ok {
			break
		}
		if evt, ok := evt.(key.Event); ok && evt.State == key.Press {
			d.canvas.Update(gtx)
			d.syncCanvas()
			d.confirm()
			return
		}
	}

	d.palette.Update(gtx, d.insert)
	e := d.canvas.Editor()
	for _, action := range []struct {
		btn *widget.Clickable
		run func() bool
	}{
		{&d.addRowBtn, e.AddRow}, {&d.addColBtn, e.AddColumn}, {&d.deleteRowBtn, e.DeleteRow}, {&d.deleteColBtn, e.DeleteColumn},
	} {
		if action.btn.Clicked(gtx) {
			action.run()
			d.canvas.Focus()
		}
	}
	if d.inlineBtn.Clicked(gtx) {
		d.display.Value = false
	}
	if d.displayBtn.Clicked(gtx) {
		d.display.Value = true
	}

	for {
		evt, ok := d.code.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.ChangeEvent); ok && d.code.Text() != d.source {
			d.source = d.code.Text()
			d.parse()
		}
	}
	if d.parseErr == nil {
		d.canvas.Update(gtx)
		d.syncCanvas()
	}

	if d.cancelBtn.Clicked(gtx) {
		d.OnFinish()
	} else if d.confirmBtn.Clicked(gtx) {
		d.confirm()
	}
}

// syncCanvas shows the code of a formula which was changed in the canvas.
func (d *Dialog) syncCanvas() {
	e := d.canvas.Editor()
	if d.parseErr != nil || e.Revision() == d.revision {
		return
	}
	d.revision = e.Revision()
	d.source = e.Root().String()
	d.code.SetText(d.source)
	d.code.SetCaret(d.code.Len(), d.code.Len())
}

// updateRendering lets Typst check and render the source in the background.
func (d *Dialog) updateRendering(gtx C, th *theme.Theme) {
	r := &d.render
	want := renderKey{source: d.source, display: d.display.Value, size: float32(gtx.Sp(th.TextSize * 1.9)), color: th.Fg}
	if want == r.key {
		return
	}
	r.key = want
	if r.cancel != nil {
		r.cancel()
	}
	if strings.TrimSpace(want.source) == "" {
		r.debouncer.Stop()
		r.err, r.hasImage = nil, false
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), renderTimeout)
	r.cancel = cancel
	r.debouncer.Run(func() {
		defer cancel()
		data, err := typst.RenderFormula(ctx, want.source, typst.FormulaOptions{Display: want.display, Size: want.size, Color: want.color})
		var img image.Image
		if err == nil {
			img, err = png.Decode(bytes.NewReader(data))
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		d.queue.Post(func() {
			if r.key != want {
				return
			}
			r.err = err
			if r.hasImage = err == nil; r.hasImage {
				r.image = paint.NewImageOp(img)
			}
		})
	})
}

func (d *Dialog) Layout(gtx C, th *theme.Theme) D {
	d.update(gtx)
	d.updateRendering(gtx, th)

	gap := func(size unit.Dp) layout.FlexChild { return layout.Rigid(layout.Spacer{Height: size}.Layout) }
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return d.palette.layoutStructures(gtx, th) }),
		gap(6),
		layout.Rigid(func(gtx C) D { return widgets.HLine(gtx, th) }),
		gap(8),
		layout.Rigid(func(gtx C) D { return d.palette.layoutTabs(gtx, th) }),
		gap(6),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, min(gtx.Dp(unit.Dp(104)), gtx.Constraints.Max.Y/4)))
			return d.palette.layoutSymbols(gtx, th)
		}),
		gap(8),
		layout.Flexed(1, func(gtx C) D {
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(220)))
			gtx.Constraints.Min = gtx.Constraints.Max
			return d.layoutFormula(gtx, th)
		}),
		gap(8),
		layout.Rigid(func(gtx C) D { return d.layoutCode(gtx, th) }),
		layout.Rigid(func(gtx C) D { return d.layoutMessage(gtx, th) }),
		gap(10),
		layout.Rigid(func(gtx C) D { return d.layoutButtons(gtx, th) }),
	)
}

func (d *Dialog) layoutFormula(gtx C, th *theme.Theme) D {
	size := gtx.Constraints.Max
	widgets.FillRounded(gtx, size, widgets.RadiusLarge, th.Bg2)
	defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(widgets.RadiusLarge)).Push(gtx.Ops).Pop()

	if d.parseErr == nil {
		d.canvas.Size = th.TextSize * 2
		d.canvas.Display = d.display.Value
		d.canvas.Hint = i18n.Translate("Type a formula, for example x^2, 1/2, or alpha and a space.")
		d.canvas.Layout(gtx, th)
	} else if d.render.hasImage {
		d.layoutImage(gtx)
	} else {
		layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			lb := material.Label(th.Theme, th.TextSize, i18n.Translate("This formula can only be edited as code."))
			lb.Color = widgets.MutedColor(th)
			return lb.Layout(gtx)
		})
	}
	border := widgets.LineColor(th)
	if d.parseErr == nil && gtx.Focused(&d.canvas) {
		border = misc.WithAlpha(th.ContrastBg, 0xa0)
	}
	widgets.StrokeRounded(gtx, size, widgets.RadiusLarge, unit.Dp(1), border)
	return D{Size: size}
}

func (d *Dialog) layoutImage(gtx C) {
	size, img := gtx.Constraints.Max, d.render.image.Size()
	scale := min(1, float32(size.X)/float32(img.X), float32(size.Y)/float32(img.Y))
	pos := layout.FPt(size).Sub(layout.FPt(img).Mul(scale)).Mul(0.5)
	defer op.Affine(scaled(scale).Offset(pos)).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: img}.Push(gtx.Ops).Pop()
	d.render.image.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

func scaled(scale float32) f32.Affine2D {
	return f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale))
}

func (d *Dialog) layoutCode(gtx C, th *theme.Theme) D {
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(84)))
	return layoutInput(gtx, th, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		ed := material.Editor(th.Theme, &d.code, i18n.Translate("Typst code"))
		ed.Font = codeFont
		ed.TextSize = th.TextSize * 0.95
		ed.HintColor = widgets.FaintColor(th)
		ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
		return ed.Layout(gtx)
	})
}

// layoutMessage shows why the formula is not valid.
func (d *Dialog) layoutMessage(gtx C, th *theme.Theme) D {
	message, fill := "", widgets.DangerColor
	switch {
	case d.confirmErr != nil:
		message = d.confirmErr.Error()
	case d.parseErr != nil && !d.render.hasImage:
		message = d.parseErr.Error()
	case d.render.err != nil:
		message, fill = d.render.err.Error(), widgets.MutedColor(th)
		if strings.HasPrefix(message, "unknown variable") {
			message += ". " + i18n.Translate("Names which are defined in the document are not known here.")
		}
	}

	// The height is reserved, so that the buttons do not move.
	return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx C) D {
		lb := material.Label(th.Theme, th.TextSize*0.9, message)
		lb.Color = fill
		lb.MaxLines = 1
		return lb.Layout(gtx)
	})
}

func (d *Dialog) layoutButtons(gtx C, th *theme.Theme) D {
	button := func(btn *widget.Clickable, style widgets.ButtonStyle) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return style.Layout(gtx, th, btn)
		})
	}
	choice := func(btn *widget.Clickable, title string, active bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			inset := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(10), Right: unit.Dp(10)}
			return widgets.Row(gtx, th, btn, active, inset, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize, title)
				lb.MaxLines = 1
				if active {
					lb.Color = th.ContrastBg
				}
				return lb.Layout(gtx)
			})
		})
	}

	children := []layout.FlexChild{
		choice(&d.inlineBtn, i18n.Translate("In Text"), !d.display.Value),
		choice(&d.displayBtn, i18n.Translate("Own Line"), d.display.Value),
	}
	if grid, _ := d.canvas.Editor().Grid(); grid != nil && d.parseErr == nil {
		children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
			button(&d.addRowBtn, widgets.ButtonStyle{Text: i18n.Translate("+ Row")}))
		if grid.Name == "mat" {
			children = append(children, button(&d.addColBtn, widgets.ButtonStyle{Text: i18n.Translate("+ Column")}))
		}
		if grid.Rows() > 1 {
			children = append(children, button(&d.deleteRowBtn, widgets.ButtonStyle{Text: i18n.Translate("− Row")}))
		}
		if grid.Cols > 1 {
			children = append(children, button(&d.deleteColBtn, widgets.ButtonStyle{Text: i18n.Translate("− Column")}))
		}
	}

	confirm := i18n.Translate("Apply")
	if d.isNew {
		confirm = i18n.Translate("Insert")
	}
	children = append(children,
		layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} }),
		layout.Rigid(func(gtx C) D {
			return widgets.KeyCaps(gtx, th, keymap.Chord{Modifiers: key.ModShortcut, Name: key.NameReturn}.Keys())
		}),
		button(&d.cancelBtn, widgets.ButtonStyle{Text: i18n.Translate("Cancel")}),
		button(&d.confirmBtn, widgets.ButtonStyle{Text: confirm, Primary: true}),
	)
	return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx, children...)
}
