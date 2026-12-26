package editors

import (
	"errors"
	"strings"
	"time"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/ui/dialog"
	"acribo/ui/notes"
)

// AddNote asks for a comment to the selected text, or to the word at the caret. If the caret is in
// a comment, it is edited.
func (te *TypstEditor) AddNote() {
	if !te.srcEditor.CanEdit() {
		notifyError(te.srv, errors.New(i18n.Translate("The document is read-only.")))
		return
	}
	caret, anchor := te.srcEditor.Selection()
	if n, ok := markup.NoteAt([]rune(te.srcEditor.Text()), caret); ok {
		te.editNote(n.Start)
		return
	}
	start, end, old := min(caret, anchor), max(caret, anchor), te.srcEditor.Text()
	insert := func(text string) (markup.Change, bool) {
		return markup.InsertNote([]rune(old), start, end, markup.Note{Author: te.srv.Settings().General().Author, Date: time.Now().Format(time.DateOnly), Text: text})
	}
	if _, ok := insert("text"); !ok {
		notifyError(te.srv, errors.New(i18n.Translate("A comment can't be added here. Select some words of the text.")))
		return
	}
	te.srv.RequestSwitch(dialog.TextIntent(i18n.Translate("Add Comment"), i18n.Translate("Your comment"), "", func(text string) {
		te.focus = true
		if strings.TrimSpace(text) == "" {
			return
		}
		c, ok := insert(text)
		switch {
		case te.srcEditor.Text() != old:
			notifyError(te.srv, errors.New(i18n.Translate("The document was changed by another program.")))
		case !ok || !te.ApplyChange(c):
			notifyError(te.srv, errors.New(i18n.Translate("The document can't be changed.")))
		}
	}))
}

// editNote opens the dialog for the comment which starts at an offset.
func (te *TypstEditor) editNote(start int) {
	src := []rune(te.srcEditor.Text())
	if n, ok := markup.NoteAt(src, start+1); ok && te.srcEditor.CanEdit() {
		notes.Edit(te.srv, service.NoteUse{File: te.File(), Note: n, Source: string(src[n.Start:n.End])})
	}
}
