package references

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst"
	"acribo/typst/bibtex"
	"acribo/utils"
	"acribo/widgets"
)

const (
	renderDebounce = 400 * time.Millisecond
	renderTimeout  = 20 * time.Second
)

// Preview displays a reference as it is printed in the document.
type Preview struct {
	queue     utils.UIQueue
	debouncer utils.Debouncer
	cancel    context.CancelFunc
	key       previewKey
	image     paint.ImageOp
	hasImage  bool
	err       error
}

type previewKey struct {
	source, key, style, root string
	width, size              float32
	color                    color.NRGBA
}

// NewPreview returns a preview. invalidate requests a new frame.
func NewPreview(invalidate func()) *Preview {
	p := &Preview{}
	p.queue.Invalidate = invalidate
	p.debouncer.Debounce = renderDebounce
	return p
}

// Close stops the rendering.
func (p *Preview) Close() {
	p.debouncer.Stop()
	if p.cancel != nil {
		p.cancel()
	}
}

// previewSource returns a file with only this entry. Values which can't be read are left out.
func previewSource(e *bibtex.Entry) string {
	values := slices.DeleteFunc(e.Values(), func(v bibtex.Value) bool {
		return !bibtex.IsValidValue(v.Name, v.Text) || slices.Contains([]string{"crossref", "xdata", "xref"}, v.Name)
	})
	return bibtex.Format(e.Type, e.Key, values)
}

func (p *Preview) update(gtx C, th *theme.Theme, e *bibtex.Entry, style, root string) {
	p.queue.Run()
	// The width is rounded, as it changes in every frame while the window is resized.
	const step = 16
	want := previewKey{
		source: previewSource(e), key: e.Key, style: style, root: root, color: th.Fg,
		width: float32(max(gtx.Constraints.Max.X/step*step, step)), size: float32(gtx.Sp(th.TextSize)),
	}
	if want == p.key {
		return
	}
	if want.key != p.key.key {
		p.hasImage = false
	}
	p.key = want
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), renderTimeout)
	p.cancel = cancel
	p.debouncer.Run(func() {
		defer cancel()
		data, err := typst.RenderReference(ctx, want.source, want.key, typst.ReferenceOptions{
			Style: want.style, Root: want.root, Width: want.width, Size: want.size, Color: want.color,
		})
		var img image.Image
		if err == nil {
			img, err = png.Decode(bytes.NewReader(data))
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		p.queue.Post(func() {
			if p.key != want {
				return
			}
			p.err = err
			if p.hasImage = err == nil; p.hasImage {
				p.image = paint.NewImageOp(img)
			}
		})
	})
}

// Layout lays out the reference with the width of the constraints.
func (p *Preview) Layout(gtx C, th *theme.Theme, e *bibtex.Entry, style, root string) D {
	p.update(gtx, th, e, style, root)
	if p.hasImage {
		size := p.image.Size()
		scale := min(1, float32(gtx.Constraints.Max.X)/float32(size.X))
		defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale))).Push(gtx.Ops).Pop()
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		p.image.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, int(float32(size.Y)*scale))}
	}
	// The text has about the same height as the reference.
	r := e.Reference()
	text := strings.Join(slices.DeleteFunc([]string{r.AuthorText(), r.Title, r.Container, r.Year}, func(s string) bool { return s == "" }), ". ")
	if p.err != nil {
		text = i18n.Translate("The reference can't be displayed: %s", p.err.Error())
	}
	lb := mutedLabel(th, text)
	lb.TextSize = th.TextSize
	return lb.Layout(gtx)
}

// LayoutPreviewCard lays out a reference in the style of the document.
func LayoutPreviewCard(gtx C, th *theme.Theme, srv *service.ServiceFacade, p *Preview, e *bibtex.Entry) D {
	card := widgets.CardStyle{Fill: th.Bg2, Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(12))}
	return card.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		style, root := srv.References().StyleArgument()
		return p.Layout(gtx, th, e, style, root)
	})
}
