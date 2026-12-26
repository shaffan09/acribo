package editors

import (
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/misc"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/widgets"
)

const (
	// wordDelay is the pause while typing after which the words are counted in the source editor.
	wordDelay = 400 * time.Millisecond
	// maxCountedFile is the size of an included file which is still counted.
	maxCountedFile = 10 << 20
	maxWordGoal    = 9_999_999
)

// WordCount are the numbers of words in the parts of a document.
type WordCount struct {
	// Selection is zero if nothing is selected.
	Selection int
	// Section has the title SectionTitle. HasSection is not set before the first heading.
	Section      int
	SectionTitle string
	HasSection   bool
	File         int
	// Document counts the main file and all files which are included, and is only known while
	// the panel is open.
	Document    int
	HasDocument bool
	// Goal is the number of words to reach in the file, or zero.
	Goal int
}

type parsedText struct {
	doc      *richdoc.Doc
	revision int
}

// wordCounter counts the words, and lets the user set a goal.
type wordCounter struct {
	WordCount

	// parsed is the text of the source editor. The visual editor has its own document.
	parsed    atomic.Pointer[parsedText]
	parsing   atomic.Bool
	seen      int
	changedAt time.Time

	// doc, caret and anchor belong to the current numbers.
	doc           *richdoc.Doc
	caret, anchor int

	// total is the number of words of the whole document for totalDoc.
	total    atomic.Pointer[int]
	totaling atomic.Bool
	totalDoc *richdoc.Doc

	button     widget.Clickable
	panel      widgets.DropPanel
	goal       widget.Editor
	goalLoaded bool
	focus      bool
}

// ShowWords opens or closes the panel with the numbers of words and the goal.
func (te *TypstEditor) ShowWords() {
	w := &te.words
	w.panel.Toggle()
	w.focus = w.panel.IsOpen()
	w.totalDoc = nil
	te.srv.RefreshWindow()
}

// Words returns the current numbers.
func (te *TypstEditor) Words() WordCount { return te.words.WordCount }

func (te *TypstEditor) updateWords(gtx C) {
	w := &te.words
	if !w.goalLoaded {
		w.goalLoaded = true
		w.seen = -1
		w.Goal = te.srv.Workspace().WordGoal(te.targetFile)
		w.goal.SingleLine, w.goal.Submit, w.goal.Filter = true, true, "0123456789"
		if w.Goal > 0 {
			w.goal.SetText(strconv.Itoa(w.Goal))
		}
	}
	for {
		evt, ok := w.goal.Update(gtx)
		if !ok {
			break
		}
		switch evt.(type) {
		case widget.ChangeEvent:
			words, _ := strconv.Atoi(w.goal.Text())
			w.Goal = min(words, maxWordGoal)
			te.srv.Workspace().SetWordGoal(te.targetFile, w.Goal)
		case widget.SubmitEvent:
			te.ShowWords()
			te.focus = true
		}
	}
	if w.button.Clicked(gtx) {
		te.ShowWords()
	}

	doc := te.parsedDocument(gtx)
	if doc == nil {
		return
	}
	if caret, anchor := te.srcEditor.Selection(); doc != w.doc || caret != w.caret || anchor != w.anchor {
		if doc != w.doc {
			w.File = doc.Words()
		}
		w.doc, w.caret, w.anchor = doc, caret, anchor
		w.Selection = 0
		if caret != anchor {
			w.Selection = doc.WordsIn(min(caret, anchor), max(caret, anchor))
		}
		var start, end int
		w.SectionTitle, start, end, w.HasSection = doc.Section(min(caret, anchor))
		w.Section = 0
		if w.HasSection {
			w.Section = doc.WordsIn(start, end)
		}
	}

	if total := w.total.Load(); total != nil {
		w.Document, w.HasDocument = *total, true
	}
	if w.panel.IsOpen() && w.totalDoc != doc && !w.totaling.Swap(true) {
		w.totalDoc = doc
		file := te.srv.EntryFile()
		if file == "" {
			file = te.targetFile
		}
		project, texts := te.srv.CurrentProjectDir(), te.srv.OpenTexts()
		go func() {
			words := documentWords(project, filepath.Clean(file), texts, map[string]bool{})
			w.total.Store(&words)
			w.totaling.Store(false)
			te.srv.RefreshWindow()
		}()
	}
}

// parsedDocument returns the last parsed text. In the source editor it is parsed in the
// background after a pause while typing.
func (te *TypstEditor) parsedDocument(gtx C) *richdoc.Doc {
	if te.visualMode && te.visual.Doc() != nil {
		return te.visual.Doc()
	}
	if !te.srcEditor.IsReady() {
		return nil
	}
	w := &te.words
	parsed, revision := w.parsed.Load(), te.srcEditor.Revision()
	if parsed != nil && parsed.revision == revision {
		return parsed.doc
	}
	if revision != w.seen {
		w.seen, w.changedAt = revision, gtx.Now
	}
	if next := w.changedAt.Add(wordDelay); parsed != nil && gtx.Now.Before(next) {
		gtx.Execute(op.InvalidateCmd{At: next})
	} else if !w.parsing.Swap(true) {
		src := []rune(te.srcEditor.Text())
		go func() {
			w.parsed.Store(&parsedText{richdoc.New(src), revision})
			w.parsing.Store(false)
			te.srv.RefreshWindow()
		}()
	}
	// The offsets of the selection don't belong to the old text, and are only used to count.
	if parsed == nil {
		return nil
	}
	return parsed.doc
}

// documentWords counts the words of a file and of the files it includes. Every file is counted
// once. Files which can't be read are ignored, because Typst reports them.
func documentWords(project, path string, texts map[string]string, seen map[string]bool) int {
	if seen[path] {
		return 0
	}
	seen[path] = true
	text, ok := texts[path]
	if !ok {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxCountedFile {
			return 0
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return 0
		}
		text = string(data)
	}
	src := []rune(text)
	words := richdoc.New(src).Words()
	for _, name := range markup.Includes(src) {
		if !strings.HasPrefix(name, "@") { // a package
			words += documentWords(project, service.ResolvePath(project, path, name), texts, seen)
		}
	}
	return words
}

// status is the text in the status bar.
func (w WordCount) status() string {
	switch {
	case w.Selection > 0:
		return i18n.Translate("%s of %s words", strconv.Itoa(w.Selection), strconv.Itoa(w.File))
	case w.Goal > 0:
		return i18n.Translate("%s / %s words", strconv.Itoa(w.File), strconv.Itoa(w.Goal))
	}
	return i18n.Translate("%d words", w.File)
}

// layoutWords displays the number of words. A click shows more.
func (te *TypstEditor) layoutWords(gtx C, th *theme.Theme) D {
	te.updateWords(gtx)
	w := &te.words
	if w.doc == nil {
		return D{}
	}
	w.panel.Width, w.panel.AlignEnd, w.panel.Above = unit.Dp(300), true, true
	return layout.Inset{Right: unit.Dp(12)}.Layout(gtx, func(gtx C) D {
		return w.panel.Layout(gtx, th, func(gtx C) D {
			return w.button.Layout(gtx, func(gtx C) D {
				label := material.Label(th.Theme, th.TextSize*0.9, w.status())
				label.Color = widgets.MutedColor(th)
				if w.Goal > 0 && w.File >= w.Goal || w.button.Hovered() {
					label.Color = th.ContrastBg
				}
				label.MaxLines = 1
				dims := label.Layout(gtx)
				defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
				pointer.CursorPointer.Add(gtx.Ops)
				return dims
			})
		}, func(gtx C) D {
			return layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx C) D { return w.layoutPanel(gtx, th) })
		})
	})
}

func (w *wordCounter) layoutPanel(gtx C, th *theme.Theme) D {
	if w.focus {
		w.focus = false
		gtx.Execute(key.FocusCmd{Tag: &w.goal})
	}
	number := func(n int, known bool) string {
		if !known {
			return "…"
		}
		return strconv.Itoa(n)
	}
	row := func(name, detail, value string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
					layout.Rigid(material.Label(th.Theme, th.TextSize, name).Layout),
					layout.Flexed(1, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						lb := material.Label(th.Theme, th.TextSize*0.85, detail)
						lb.Color, lb.MaxLines = widgets.FaintColor(th), 1
						return lb.Layout(gtx)
					}),
					layout.Rigid(material.Label(th.Theme, th.TextSize, value).Layout),
				)
			})
		})
	}
	var rows []layout.FlexChild
	if w.Selection > 0 {
		rows = append(rows, row(i18n.Translate("Selection"), "", number(w.Selection, true)))
	}
	if w.HasSection {
		rows = append(rows, row(i18n.Translate("Section"), w.SectionTitle, number(w.Section, true)))
	}
	rows = append(rows,
		row(i18n.Translate("This file"), "", number(w.File, true)),
		row(i18n.Translate("Whole document"), "", number(w.Document, w.HasDocument)),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(unit.Dp(8))}.Layout(gtx,
				layout.Flexed(1, material.Label(th.Theme, th.TextSize, i18n.Translate("Goal for this file")).Layout),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(unit.Dp(96)), gtx.Constraints.Max.Y)}
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					card := widgets.CardStyle{Border: widgets.LineColor(th), Radius: widgets.Radius, Inset: layout.UniformInset(unit.Dp(6))}
					return card.Layout(gtx, func(gtx C) D {
						ed := material.Editor(th.Theme, &w.goal, i18n.Translate("Words"))
						ed.HintColor = widgets.FaintColor(th)
						ed.SelectionColor = misc.WithAlpha(th.ContrastBg, 0x60)
						return ed.Layout(gtx)
					})
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			if w.Goal == 0 {
				return D{}
			}
			return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx C) D {
				size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(6)))
				widgets.FillRounded(gtx, size, unit.Dp(3), widgets.LineColor(th))
				if done := size.X * min(w.File, w.Goal) / w.Goal; done > 0 {
					widgets.FillRounded(gtx, image.Pt(max(done, size.Y), size.Y), unit.Dp(3), th.ContrastBg)
				}
				return D{Size: size}
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}
