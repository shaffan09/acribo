package richdoc

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"acribo/typst/markup"
)

// writer creates the source code for items.
type writer struct {
	strings.Builder
	// escape adds a backslash to all characters with a meaning.
	escape bool
	// functions uses functions like #strong for the styles, which work inside of words too.
	functions bool
	// oneLine writes no line breaks.
	oneLine bool
	// indent is the indentation of further lines, if they have to be created.
	indent  int
	newLine bool

	open []openStyle
	// next is the text of the next item.
	next string
	// lineStart is the offset of the current line.
	lineStart int
	// afterFunction is set directly after the end of a function, and afterReference after one.
	afterFunction, afterReference bool
}

type openStyle struct {
	style    markup.Style
	url      string
	function bool
}

var styleOrder = []markup.Style{markup.Link, markup.Bold, markup.Italic, markup.Underline, markup.Strike, markup.Highlight, markup.Super, markup.Sub, markup.Code}

var styleFunctions = map[markup.Style]string{
	markup.Bold: "strong", markup.Italic: "emph", markup.Underline: "underline", markup.Strike: "strike",
	markup.Highlight: "highlight", markup.Super: "super", markup.Sub: "sub",
}

func hasStyle(it Item, o openStyle) bool {
	return it.Style&o.style != 0 && (o.style != markup.Link || it.URL == o.url)
}

func (w *writer) items(items []Item) {
	for i, it := range items {
		w.closeUntil(func() bool {
			return !slices.ContainsFunc(w.open, func(o openStyle) bool { return !hasStyle(it, o) })
		})
		// Styles which last longer are opened first.
		var missing []openStyle
		length := func(o openStyle) int {
			end := i
			for end < len(items) && hasStyle(items[end], o) {
				end++
			}
			return end
		}
		for _, style := range styleOrder {
			o := openStyle{style: style, url: it.URL}
			if it.Style&style != 0 && !slices.ContainsFunc(w.open, func(open openStyle) bool { return open.style == style }) {
				missing = append(missing, o)
			}
		}
		slices.SortStableFunc(missing, func(a, b openStyle) int {
			if a.style == markup.Code || b.style == markup.Code {
				return int(a.style&markup.Code) - int(b.style&markup.Code) // It is always the innermost.
			}
			return length(b) - length(a)
		})
		for _, o := range missing {
			w.openStyle(o)
		}
		w.next = ""
		if i+1 < len(items) {
			w.next = items[i+1].Text
		}
		w.item(it)
	}
	w.closeUntil(func() bool { return len(w.open) == 0 })
}

func (w *writer) openStyle(o openStyle) {
	marker := ""
	switch o.style {
	case markup.Code:
		marker = "`"
	case markup.Link:
		o.function = true
		marker = `#link("` + o.url + `")[`
		if labelPattern.MatchString(o.url) {
			marker = "#link(" + o.url + ")["
		}
	default:
		o.function = w.functions || o.style != markup.Bold && o.style != markup.Italic
		marker = map[markup.Style]string{markup.Bold: "*", markup.Italic: "_"}[o.style]
		if o.function {
			marker = "#" + styleFunctions[o.style] + "["
		}
	}
	w.WriteString(marker)
	w.afterFunction = false
	w.open = append(w.open, o)
}

func (w *writer) closeUntil(done func() bool) {
	for !done() {
		o := w.open[len(w.open)-1]
		w.open = w.open[:len(w.open)-1]
		switch {
		case o.function:
			w.WriteByte(']')
		case o.style == markup.Code:
			w.WriteByte('`')
		case o.style == markup.Bold:
			w.WriteByte('*')
		default:
			w.WriteByte('_')
		}
		w.afterFunction = o.function
	}
}

func (w *writer) item(it Item) {
	first := w.Len() == w.lineStart
	afterFunction, afterReference := w.afterFunction, w.afterReference
	w.afterFunction, w.afterReference = false, false
	switch {
	case it.Kind == markup.SoftBreak || it.Kind == markup.LineBreak:
		source := it.source
		if w.oneLine || source == "" || w.newLine {
			source = "\n" + strings.Repeat(" ", w.indent)
			if w.oneLine {
				source = " "
			}
			if it.Kind == markup.LineBreak {
				source = `\` + source
			}
		}
		w.WriteString(source)
		w.lineStart = w.Len()
	case it.Style&markup.Code != 0:
		w.WriteString(it.Text)
	case it.Kind == markup.Comment:
		w.WriteString(it.source)
		// The text after it is still the first one.
		w.afterFunction, w.afterReference = afterFunction, afterReference
		if first {
			w.lineStart = w.Len()
		}
	case !it.IsText():
		w.WriteString(it.source)
		w.afterFunction = strings.HasPrefix(it.source, "#")
		w.afterReference = strings.HasPrefix(it.source, "@")
	case it.Kind == markup.Escape && it.source != "":
		w.WriteString(it.source)
	case it.Text == "\u00a0":
		w.WriteByte('~')
	default:
		r, _ := utf8.DecodeRuneInString(it.Text)
		isSpecial := strings.ContainsRune("\\*_`$#<>@~[]/", r) || first && strings.ContainsRune("=-+", r) || r == '.' && w.isNumber()
		if w.escape && isSpecial && !it.auto || afterFunction && (strings.ContainsRune("([;", r) || r == '.' && w.isName()) ||
			afterReference && (r == '[' || w.escape && (r == '.' || r == ':')) {
			w.WriteByte('\\')
		}
		w.WriteString(it.Text)
	}
}

// isName reports whether the next text could be the name of a field or a method.
func (w *writer) isName() bool {
	r, _ := utf8.DecodeRuneInString(w.next)
	return r == '_' || unicode.IsLetter(r)
}

// isNumber reports whether the text is only a number, which would start a list.
func (w *writer) isNumber() bool {
	line := w.String()[w.lineStart:]
	return line != "" && strings.TrimFunc(line, unicode.IsDigit) == ""
}
