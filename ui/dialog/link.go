package dialog

import (
	"errors"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	"github.com/oligo/gioview/view"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
)

var LinkDialogViewID = view.NewViewID("LinkDialogView")
var _ Dialog = (*LinkDialog)(nil)

// LinkDialog asks for the address of a link, or for another text in one line.
type LinkDialog struct {
	*DialogModal
	input     widget.Editor
	focused   bool
	hint      string
	onConfirm func(text string)
}

func NewLinkDialog() view.View {
	d := &LinkDialog{}
	d.DialogModal = NewDialogModal(LinkDialogViewID, i18n.Translate("Link"), i18n.Translate("Apply"))
	d.DialogModal.Dialog = d
	d.input.SingleLine = true
	d.input.Submit = true
	return d.DialogModal
}

// LinkIntent opens the dialog. An empty address removes the link.
func LinkIntent(url string, onConfirm func(url string)) view.Intent {
	return TextIntent(i18n.Translate("Link"), i18n.Translate("https://example.com, or empty to remove the link"), url, onConfirm)
}

// TextIntent opens the dialog for another text in one line.
func TextIntent(title, hint, text string, onConfirm func(text string)) view.Intent {
	return view.Intent{Target: LinkDialogViewID, ShowAsModal: true, Params: map[string]any{"title": title, "hint": hint, "text": text, "onConfirm": onConfirm}}
}

func (d *LinkDialog) OnInit(intent view.Intent) error {
	text, ok := intent.Params["text"].(string)
	onConfirm, ok2 := intent.Params["onConfirm"].(func(string))
	if !ok || !ok2 {
		return errors.New("missing mandatory params")
	}
	d.input.SetText(text)
	d.name, _ = intent.Params["title"].(string)
	d.hint, _ = intent.Params["hint"].(string)
	d.input.SetCaret(d.input.Len(), 0)
	d.onConfirm = onConfirm
	return nil
}

func (d *LinkDialog) OnConfirm() error {
	d.onConfirm(d.input.Text())
	return nil
}

func (d *LinkDialog) LayoutBody(gtx C, th *theme.Theme) D {
	if !d.focused {
		d.focused = true
		gtx.Execute(key.FocusCmd{Tag: &d.input})
	}
	for {
		evt, ok := d.input.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.SubmitEvent); ok {
			// A click of the button would be dropped by its layout in this frame.
			if d.err = d.OnConfirm(); d.err == nil {
				d.OnFinish()
			}
		}
	}
	card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(8))}
	return card.Layout(gtx, func(gtx C) D {
		ed := material.Editor(th.Theme, &d.input, d.hint)
		ed.HintColor = widgets.FaintColor(th)
		ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
		return ed.Layout(gtx)
	})
}
