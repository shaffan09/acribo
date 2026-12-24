package visual

import (
	"path"
	"strings"

	"acribo/i18n"
	"acribo/service"
	"acribo/typst/markup"
	"acribo/typst/richdoc"
	"acribo/ui/references"
	"acribo/widgets"
)

// noReferences is used if the host has none.
var noReferences = new(service.References)

// updateReferences takes over changes of the bibliography. The citations are displayed with
// the author and the year, so they have to be laid out again.
func (v *View) updateReferences() {
	refs := noReferences
	if v.host.References != nil {
		refs = v.host.References()
	}
	if refs == v.refs {
		return
	}
	v.refs = refs
	v.refsVersion++
	v.shaper.cite = v.citationLabel
	if v.suggest.trigger == "@" {
		v.suggest.all = v.references()
		v.updateSuggest()
	}
}

// citationVersion returns a number which changes with the labels of the citations in a source
// code, or 0 if it has none.
func (v *View) citationVersion(source string) int {
	if strings.Contains(source, "@") || strings.Contains(source, "cite(") || strings.Contains(source, "bibliography(") {
		return v.refsVersion
	}
	return 0
}

// citationLabel returns the text which is displayed for a citation. missing is set if its key
// is not known. It fails for references to labels and other elements.
func (v *View) citationLabel(source string) (label string, missing, ok bool) {
	c, ok := markup.ParseCitation(source)
	if !ok {
		return "", false, false
	}
	r, _ := v.refs.Find(c.Key)
	if r == nil {
		_, isLabel := v.doc.FindLabel(c.Key)
		return source, !isLabel && v.refs.Document != "" && v.refs.IsUnknown(c.Key), !isLabel
	}
	switch label = r.Label(); {
	case c.Form == "prose" && r.Year != "" && r.AuthorText() != "":
		label = r.AuthorText() + " (" + r.Year + ")"
	case c.Form == "author" && r.AuthorText() != "":
		label = r.AuthorText()
	case c.Form == "year" && r.Year != "":
		label = r.Year
	}
	if text := strings.TrimSpace(c.Supplement); text != "" {
		label += ", " + strings.NewReplacer(`\`, "", "~", " ").Replace(text)
	}
	return label, false, true
}

// EditCitation changes the citation between two offsets, or inserts new ones if they are the
// same or a selection.
func (v *View) EditCitation(start, end int, citations []markup.Citation) bool {
	v.sync()
	v.focus = true
	if len(citations) == 1 {
		if _, ok := markup.ParseCitation(v.doc.Text(start, end)); ok {
			for _, source := range citations[0].Sources() {
				if v.apply(v.doc.ReplaceInline(start, end, source)) {
					return true
				}
			}
			return false
		}
	}
	return v.apply(v.doc.InsertCitations(start, end, citations))
}

// citationIn returns the citation in an item. References to labels are none.
func (v *View) citationIn(it richdoc.Item) (markup.Citation, bool) {
	c, ok := markup.ParseCitation(it.Text)
	if !ok || it.IsText() {
		return c, false
	}
	if r, _ := v.refs.Find(c.Key); r == nil && !v.refs.IsUnknown(c.Key) {
		return c, false
	}
	_, isLabel := v.doc.FindLabel(c.Key)
	c.Start, c.End = it.Start, it.End
	return c, !isLabel
}

// insertCitation opens the dialog for new citations, or for the selected one.
func (v *View) insertCitation() {
	at := v.doc.PosAt(min(v.caret, v.anchor))
	if v.host.Cite == nil || !v.editor.CanEdit() || !v.doc.Blocks[at.Block].Kind.IsText() {
		return
	}
	if v.caret != v.anchor && at.Index < v.doc.Len(at.Block) {
		if c, ok := v.citationIn(v.doc.Items(at.Block)[at.Index]); ok && c.End == max(v.caret, v.anchor) {
			v.host.Cite(c.Start, c.End, &c)
			return
		}
	}
	v.host.Cite(min(v.caret, v.anchor), max(v.caret, v.anchor), nil)
}

// citationSuggestions are the entries of the list which is opened with @.
func (v *View) citationSuggestions() []suggestion {
	var list []suggestion
	for i, file := range v.refs.Files {
		for j, r := range file.References {
			if v.refs.IsDuplicate(i, j) {
				continue
			}
			title := r.Label()
			if r.AuthorText() != "" && r.Title != "" {
				title += ", " + r.Title
			}
			list = append(list, suggestion{title: title, detail: "@" + r.Key, keywords: "citation " + r.Text(), icon: citationIcon, apply: func(start, end int) {
				if v.apply(v.doc.InsertCitations(start, end, []markup.Citation{{Key: r.Key}})) && v.host.Cited != nil {
					v.host.Cited()
				}
			}})
		}
	}
	return list
}

// bibliographyLabel describes the list of references.
func (v *View) bibliographyLabel(b *markup.Bibliography) string {
	names := make([]string, len(b.Paths))
	for i, name := range b.Paths {
		names[i] = path.Base(name)
	}
	return i18n.Translate("References") + " · " + references.StyleTitle(b.Style) + " · " + strings.Join(names, ", ")
}

// openBibliography opens the first file of a list of references.
func (v *View) openBibliography(b *markup.Bibliography) {
	if len(b.Paths) > 0 && v.host.OpenLink != nil {
		v.host.OpenLink(v.resolve(b.Paths[0]))
	}
}

func (v *View) bibliographyItems(b *markup.Bibliography) []widgets.MenuItem {
	var items []widgets.MenuItem
	for _, name := range b.Paths {
		items = append(items, widgets.MenuItem{Label: name, Icon: citationIcon, OnClick: func() { v.host.OpenLink(v.resolve(name)) }})
	}
	return items
}
