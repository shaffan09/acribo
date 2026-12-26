// Package problems lists the errors and warnings of the compiler.
package problems

import (
	"cmp"
	"image/color"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/lsp"
	"acribo/lsp/protocol"
	"acribo/service"
	"acribo/widgets"
	"acribo/widgets/icons"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

var (
	errorIcon   = icons.NewSvgIcon(icons.CircleX)
	warningIcon = icons.NewSvgIcon(icons.TriangleAlert)
	infoIcon    = icons.NewSvgIcon(icons.Info)
	closeIcon   = icons.NewSvgIcon(icons.X)

	warningColor = color.NRGBA{R: 0xd0, G: 0x8a, B: 0x1e, A: 0xff}
)

// Problem is an error, a warning or a hint at a position of a file.
type Problem struct {
	// File is the path of the file, and Name is relative to the project.
	File, Name string
	Position   protocol.Position
	Severity   protocol.DiagnosticSeverity
	Message    string

	click widget.Clickable
}

// Panel is the list of all problems of the project.
type Panel struct {
	srv  *service.ServiceFacade
	open func(file string, resolve func(text string) (line, col int))
	// Title lays out the title in the header.
	Title func(gtx C, th *theme.Theme) D
	// Close hides the panel.
	Close func()

	client   *lsp.Client
	revision int
	problems []*Problem
	errors   int
	warnings int

	list     widget.List
	closeBtn widgets.IconButton
}

// NewPanel returns the panel. The function open shows a position of a file.
func NewPanel(srv *service.ServiceFacade, open func(file string, resolve func(text string) (line, col int))) *Panel {
	p := &Panel{srv: srv, open: open}
	p.list.Axis = layout.Vertical
	return p
}

// Counts returns the numbers of errors and warnings.
func (p *Panel) Counts() (errors, warnings int) { return p.errors, p.warnings }

// Problems returns the displayed problems.
func (p *Panel) Problems() []*Problem { return p.problems }

// Update reads the problems if they have changed. It has to be called in every frame.
func (p *Panel) Update(gtx C) {
	project := p.srv.CurrentProjectDir()
	client := lsp.GetLspClient(project, p.srv.Settings())
	if client == nil {
		p.client, p.problems, p.errors, p.warnings = nil, nil, 0, 0
		return
	}
	if client != p.client || client.DiagnosticsRevision() != p.revision {
		files, revision := client.AllDiagnostics()
		p.client, p.revision = client, revision
		p.set(collect(project, files))
	}
	for _, problem := range p.problems {
		if problem.click.Clicked(gtx) {
			p.Open(problem)
		}
	}
	if p.closeBtn.Clicked(gtx) && p.Close != nil {
		p.Close()
	}
}

// Open shows the position of a problem.
func (p *Panel) Open(problem *Problem) {
	p.open(problem.File, func(text string) (line, col int) { return lsp.ResolvePosition(text, problem.Position) })
}

func (p *Panel) set(problems []*Problem) {
	p.problems, p.errors, p.warnings = problems, 0, 0
	for _, problem := range problems {
		switch problem.Severity {
		case protocol.SeverityError:
			p.errors++
		case protocol.SeverityWarning:
			p.warnings++
		}
	}
}

// collect returns the problems of all files. The files with errors come first.
func collect(project string, files []protocol.PublishDiagnosticsParams) []*Problem {
	var problems []*Problem
	worst := map[string]protocol.DiagnosticSeverity{}
	for _, f := range files {
		path := f.URI.Path()
		name := path
		if rel, err := filepath.Rel(project, path); err == nil && filepath.IsLocal(rel) {
			name = rel
		}
		for _, d := range f.Diagnostics {
			severity := d.Severity
			if severity == 0 {
				severity = protocol.SeverityError
			}
			if w := worst[path]; w == 0 || severity < w {
				worst[path] = severity
			}
			problems = append(problems, &Problem{File: path, Name: name, Position: d.Range.Start, Severity: severity, Message: strings.TrimSpace(d.Message)})
		}
	}
	slices.SortStableFunc(problems, func(a, b *Problem) int {
		return cmp.Or(
			cmp.Compare(worst[a.File], worst[b.File]),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Severity, b.Severity),
			cmp.Compare(a.Position.Line, b.Position.Line),
			cmp.Compare(a.Position.Character, b.Position.Character),
		)
	})
	return slices.CompactFunc(problems, func(a, b *Problem) bool {
		return a.File == b.File && a.Position == b.Position && a.Severity == b.Severity && a.Message == b.Message
	})
}

func (p *Panel) Layout(gtx C, th *theme.Theme) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return widgets.PanelHeader(gtx, th, th.Bg2, layout.Inset{Left: unit.Dp(14), Right: unit.Dp(8)}, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return p.Title(gtx, th) }),
					layout.Rigid(func(gtx C) D {
						return p.closeBtn.Layout(gtx, th, widgets.IconButtonStyle{Icon: closeIcon, Tip: i18n.Translate("Close"), TipSide: layout.W, Size: unit.Dp(24)})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			if len(p.problems) == 0 {
				return layout.Inset{Top: unit.Dp(8), Left: unit.Dp(14)}.Layout(gtx, func(gtx C) D {
					lb := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("No problems were found."))
					lb.Color = widgets.MutedColor(th)
					return lb.Layout(gtx)
				})
			}
			return layout.Inset{Top: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
				return material.List(th.Theme, &p.list).Layout(gtx, len(p.problems), func(gtx C, i int) D { return p.layoutProblem(gtx, th, i) })
			})
		}),
	)
}

func (p *Panel) layoutProblem(gtx C, th *theme.Theme, i int) D {
	problem := p.problems[i]
	icon, fg := errorIcon, widgets.DangerColor
	switch problem.Severity {
	case protocol.SeverityWarning:
		icon, fg = warningIcon, warningColor
	case protocol.SeverityInformation, protocol.SeverityHint:
		icon, fg = infoIcon, widgets.MutedColor(th)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			if i > 0 && p.problems[i-1].File == problem.File {
				return D{}
			}
			return layout.Inset{Left: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx C) D {
				lb := material.Label(th.Theme, th.TextSize*0.9, problem.Name)
				lb.Font.Weight = font.SemiBold
				lb.MaxLines = 1
				return lb.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return widgets.Row(gtx, th, &problem.click, false, layout.UniformInset(unit.Dp(6)), func(gtx C) D {
				return layout.Flex{Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return icon.Layout(gtx, fg, th.TextSize*1.1) }),
					layout.Flexed(1, func(gtx C) D { return material.Label(th.Theme, th.TextSize*0.95, problem.Message).Layout(gtx) }),
					layout.Rigid(func(gtx C) D {
						lb := material.Label(th.Theme, th.TextSize*0.85, i18n.Translate("Line %s", strconv.Itoa(int(problem.Position.Line)+1)))
						lb.Color = widgets.FaintColor(th)
						return lb.Layout(gtx)
					}),
				)
			})
		}),
	)
}
