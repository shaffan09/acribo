package editors

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"acribo/i18n"
	"acribo/service"
	"acribo/service/bus"
	"acribo/typst/markup"
	"acribo/ui/references"
	"acribo/ui/statusbar"
	"acribo/widgets"
)

// Cite opens the dialog for the citation at the caret, or for a new one.
func (te *TypstEditor) Cite() {
	if !te.srcEditor.CanEdit() {
		return
	}
	caret, anchor := te.srcEditor.Selection()
	start, end := min(caret, anchor), max(caret, anchor)
	src := []rune(te.srcEditor.Text())
	c, ok := markup.CitationAt(src, start)
	refs := te.srv.References().Get()
	isLabel := !refs.IsUsed(c.Key) && !refs.IsUnknown(c.Key)
	// Next to a citation another one is inserted.
	inside := start == end && c.Start < start && start < c.End || start != end && c.Start == start && c.End == end
	if !ok || isLabel || !inside {
		te.cite(start, end, nil)
		return
	}
	te.cite(c.Start, c.End, &c)
}

// cite opens the dialog for the text between two offsets.
func (te *TypstEditor) cite(start, end int, c *markup.Citation) {
	if c != nil && c.HasOther {
		te.showSource(c.Start, c.End) // The dialog would remove the other arguments.
		return
	}
	old := slices.Clone([]rune(te.srcEditor.Text())[start:end])
	te.srv.RequestSwitch(references.CiteIntent(references.CiteOptions{Citation: c, Apply: func(citations []markup.Citation) error {
		current := []rune(te.srcEditor.Text())
		if end > len(current) || !slices.Equal(current[start:end], old) {
			return errors.New(i18n.Translate("The document was changed by another program."))
		}
		return te.replaceCitations(start, end, citations)
	}}))
}

// InsertCitations inserts citations at the caret.
func (te *TypstEditor) InsertCitations(citations []markup.Citation) error {
	caret, _ := te.srcEditor.Selection()
	return te.replaceCitations(caret, caret, citations)
}

func (te *TypstEditor) replaceCitations(start, end int, citations []markup.Citation) error {
	if !te.srcEditor.CanEdit() {
		return errors.New(i18n.Translate("The document is read-only."))
	}
	if te.visualMode {
		if !te.visual.EditCitation(start, end, citations) {
			return errors.New(i18n.Translate("A citation can't be inserted here."))
		}
	} else {
		text := citationSource([]rune(te.srcEditor.Text()), start, end, citations)
		te.srcEditor.ApplyEdit(start, end, text, start+len([]rune(text)))
	}
	te.focus = true
	te.cited()
	return nil
}

// citationSource returns the source code of citations for the place between two offsets.
func citationSource(src []rune, start, end int, citations []markup.Citation) string {
	var before strings.Builder
	for _, c := range citations[:len(citations)-1] {
		before.WriteString(c.Sources()[0] + " ")
	}
	text := before.String()
	at := start + len([]rune(text))
	src = slices.Concat(src[:start], []rune(text), src[end:])
	return text + citations[len(citations)-1].SourceAt(src, at, at)
}

// cited adds the list of references, without which Typst can't display a citation.
func (te *TypstEditor) cited() {
	notifyError(te.srv, te.srv.References().EnsureBibliography())
}

// addBibliography inserts the list of references at the end of the document.
func (te *TypstEditor) addBibliography() {
	if document := te.srv.References().Get().Document; document != "" {
		notifyError(te.srv, errors.New(i18n.Translate("%s already has a list of references.", filepath.Base(document))))
		return
	}
	te.cited()
}

func notifyError(srv *service.ServiceFacade, err error) {
	if err != nil {
		srv.EventBus().Emit(bus.TopicStatusbarNotifyEvent, statusbar.Notification{Content: err.Error(), Level: 2})
	}
}

// layoutWords displays the number of words. Only the visual editor knows what is text.
func (te *TypstEditor) layoutWords(gtx C, th *theme.Theme) D {
	if !te.visualMode || te.visual == nil {
		return D{}
	}
	return layout.Inset{Right: unit.Dp(12)}.Layout(gtx, func(gtx C) D {
		label := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("%d words", te.visual.Words()))
		label.Color = widgets.MutedColor(th)
		label.MaxLines = 1
		return label.Layout(gtx)
	})
}
