package dialog

import (
	"bytes"
	"context"
	stdimage "image"
	"image/color"
	"slices"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"
	_ "golang.org/x/image/webp"

	"acribo/i18n"
	"acribo/typst/pkg"
	"acribo/utils"
	"acribo/widgets"
	"acribo/widgets/icons"
)

const (
	galleryHeight  = unit.Dp(216)
	templateWidth  = unit.Dp(150)
	pictureHeight  = unit.Dp(170)
	maxPictures    = 150
	pictureLoaders = 4
)

var (
	blankIcon    = icons.NewSvgIcon(icons.FileText)
	templateIcon = icons.NewSvgIcon(icons.Package)
)

// picture is the preview of a template. It has no image while it is loaded, or if that failed.
type picture struct {
	image    *paint.ImageOp
	lastUsed time.Time
}

// gallery shows the templates with their pictures.
type gallery struct {
	service *pkg.TypstPkgService
	queue   *utils.UIQueue
	ctx     context.Context
	cancel  context.CancelFunc

	started, loading, online bool
	err                      error
	templates, shown         []pkg.TypstPkg
	// selected is nil for a blank document.
	selected *pkg.TypstPkg

	search     widget.Editor
	category   string
	categories []widget.Clickable
	cards      []widget.Clickable
	list       widget.List

	pictures map[string]*picture
	loaders  chan struct{}
}

func newGallery(service *pkg.TypstPkgService, queue *utils.UIQueue) *gallery {
	g := &gallery{
		service: service, queue: queue, pictures: map[string]*picture{}, loaders: make(chan struct{}, pictureLoaders),
		categories: make([]widget.Clickable, len(pkg.TemplateCategories)+1),
	}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	g.search.SingleLine = true
	g.list.Axis = layout.Vertical
	return g
}

func (g *gallery) close() { g.cancel() }

func (g *gallery) load() {
	if g.started {
		return
	}
	g.started, g.loading = true, true
	go func() {
		templates, online, err := g.service.Templates(g.ctx)
		g.queue.Post(func() {
			g.loading, g.templates, g.online, g.err = false, templates, online, err
			g.filter()
		})
	}()
}

// filter updates the templates which are shown.
func (g *gallery) filter() {
	g.shown = g.shown[:0]
	for _, p := range g.templates {
		if p.Matches(g.category, g.search.Text()) {
			g.shown = append(g.shown, p)
		}
	}
	g.cards = make([]widget.Clickable, len(g.shown)+1)
	g.list.Position = layout.Position{}
}

// picture returns the picture of a template, and starts to load it.
func (g *gallery) picture(p pkg.TypstPkg, now time.Time) *paint.ImageOp {
	if !g.online || !p.HasPicture() {
		return nil
	}
	name := p.ImportPath()
	if found := g.pictures[name]; found != nil {
		found.lastUsed = now
		return found.image
	}
	if len(g.pictures) >= maxPictures {
		oldest := ""
		for name, other := range g.pictures {
			if oldest == "" || other.lastUsed.Before(g.pictures[oldest].lastUsed) {
				oldest = name
			}
		}
		delete(g.pictures, oldest)
	}
	loaded := &picture{lastUsed: now}
	g.pictures[name] = loaded
	go func() {
		select {
		case g.loaders <- struct{}{}:
			defer func() { <-g.loaders }()
		case <-g.ctx.Done():
			return
		}
		data, err := g.service.Picture(g.ctx, p)
		if err != nil {
			return // The name is shown without a picture.
		}
		config, _, err := stdimage.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width*config.Height > 4<<20 {
			return
		}
		img, _, err := stdimage.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		op := paint.NewImageOp(img)
		g.queue.Post(func() { loaded.image = &op })
	}()
	return nil
}

func (g *gallery) isSelected(p *pkg.TypstPkg) bool {
	if g.selected == nil || p == nil {
		return g.selected == nil && p == nil
	}
	return g.selected.ImportPath() == p.ImportPath()
}

func (g *gallery) update(gtx C) {
	g.load()
	changed := false
	for {
		evt, ok := g.search.Update(gtx)
		if !ok {
			break
		}
		if _, ok := evt.(widget.ChangeEvent); ok {
			changed = true
		}
	}
	for i := range g.categories {
		if g.categories[i].Clicked(gtx) {
			g.category, changed = "", true
			if i > 0 {
				g.category = pkg.TemplateCategories[i-1]
			}
		}
	}
	if changed || g.cards == nil {
		g.filter()
	}
	for i := range g.cards {
		if g.cards[i].Clicked(gtx) {
			if g.selected = nil; i > 0 {
				p := g.shown[i-1]
				g.selected = &p
			}
		}
	}
}

// categoryName returns the translated name of a category.
func categoryName(category string) string {
	switch category {
	case "thesis":
		return i18n.Translate("Thesis")
	case "paper":
		return i18n.Translate("Paper")
	case "report":
		return i18n.Translate("Report")
	case "book":
		return i18n.Translate("Book")
	case "presentation":
		return i18n.Translate("Presentation")
	case "cv":
		return i18n.Translate("CV")
	case "poster":
		return i18n.Translate("Poster")
	case "office":
		return i18n.Translate("Office")
	case "flyer":
		return i18n.Translate("Flyer")
	}
	return i18n.Translate("All")
}

func (g *gallery) Layout(gtx C, th *theme.Theme) D {
	g.update(gtx)
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(8))}
			return card.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				ed := material.Editor(th.Theme, &g.search, i18n.Translate("Search templates, for example: thesis, IEEE, letter"))
				ed.HintColor = widgets.FaintColor(th)
				ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
				return ed.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			var chips []layout.Widget
			for i := range g.categories {
				category := ""
				if i > 0 {
					category = pkg.TemplateCategories[i-1]
				}
				chips = append(chips, func(gtx C) D {
					return widgets.Choice(gtx, th, &g.categories[i], categoryName(category), g.category == category)
				})
			}
			return widgets.Flow{Gap: unit.Dp(4)}.Layout(gtx, chips...)
		}),
		layout.Rigid(func(gtx C) D { return g.layoutCards(gtx, th) }),
		layout.Rigid(func(gtx C) D {
			lb := material.Label(th.Theme, th.TextSize*0.9, g.status())
			lb.Color, lb.MaxLines = widgets.MutedColor(th), 2
			return lb.Layout(gtx)
		}),
	)
}

// status describes the selected template.
func (g *gallery) status() string {
	switch {
	case g.loading:
		return i18n.Translate("Loading the templates…")
	case g.err != nil:
		return i18n.Translate("Error: %s", g.err.Error())
	case !g.online:
		return i18n.Translate("The templates can't be loaded without a connection. Only the ones on this computer are shown.")
	case g.selected != nil:
		return g.selected.ImportPath() + "  " + g.selected.Description
	case len(g.shown) == 0:
		return i18n.Translate("No packages/templates found")
	}
	return i18n.Translate("A blank document has only an empty file.")
}

func (g *gallery) layoutCards(gtx C, th *theme.Theme) D {
	size := stdimage.Pt(gtx.Constraints.Max.X, gtx.Dp(galleryHeight))
	gtx.Constraints = layout.Exact(size)
	gap := gtx.Dp(unit.Dp(10))
	width := gtx.Dp(templateWidth)
	columns := max((size.X-gap)/(width+gap), 1)
	rows := (len(g.cards) + columns - 1) / columns
	return material.List(th.Theme, &g.list).Layout(gtx, rows, func(gtx C, row int) D {
		var cards []layout.FlexChild
		for i := row * columns; i < min((row+1)*columns, len(g.cards)); i++ {
			cards = append(cards, layout.Rigid(func(gtx C) D {
				gtx.Constraints = layout.Constraints{Min: stdimage.Pt(width, 0), Max: stdimage.Pt(width, gtx.Constraints.Max.Y)}
				return g.layoutCard(gtx, th, i)
			}))
		}
		return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Gap: gap}.Layout(gtx, cards...)
		})
	})
}

func (g *gallery) layoutCard(gtx C, th *theme.Theme, i int) D {
	var template *pkg.TypstPkg
	name, icon := i18n.Translate("Blank document"), blankIcon
	if i > 0 {
		template = &g.shown[i-1]
		name, icon = template.Name, templateIcon
	}
	return widgets.Row(gtx, th, &g.cards[i], g.isSelected(template), layout.UniformInset(unit.Dp(6)), func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(unit.Dp(6))}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				size := stdimage.Pt(gtx.Constraints.Max.X, gtx.Dp(pictureHeight))
				gtx.Constraints = layout.Exact(size)
				defer clip.UniformRRect(stdimage.Rectangle{Max: size}, gtx.Dp(unit.Dp(4))).Push(gtx.Ops).Pop()
				var preview *paint.ImageOp
				if template != nil {
					preview = g.picture(*template, gtx.Now)
				}
				if preview == nil {
					fill := widgets.HoverColor(th)
					if template == nil {
						fill = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff} // like paper
					}
					paint.Fill(gtx.Ops, fill)
					layout.Center.Layout(gtx, func(gtx C) D {
						return icon.Layout(gtx, color.NRGBA{R: 0x90, G: 0x90, B: 0x90, A: 0xff}, unit.Sp(28))
					})
				} else {
					widget.Image{Src: *preview, Fit: widget.Cover, Position: layout.N}.Layout(gtx)
				}
				widgets.StrokeRounded(gtx, size, unit.Dp(4), unit.Dp(1), widgets.LineColor(th))
				return D{Size: size}
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				lb := material.Label(th.Theme, th.TextSize*0.9, name)
				lb.MaxLines, lb.Alignment = 1, text.Middle
				if g.isSelected(template) {
					lb.Font.Weight = font.SemiBold
				}
				return lb.Layout(gtx)
			}),
		)
	})
}

// selectTemplate selects a template which is shown.
func (g *gallery) selectTemplate(name string) bool {
	i := slices.IndexFunc(g.shown, func(p pkg.TypstPkg) bool { return p.Name == name })
	if i >= 0 {
		p := g.shown[i]
		g.selected = &p
	}
	return i >= 0
}
