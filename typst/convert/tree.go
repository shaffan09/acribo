package convert

import (
	"slices"
	"strings"
)

// element is a JSON object of Pandoc's document tree. Blocks and inlines have their type in "t"
// and their content in "c".
type element = map[string]any

func newElement(kind string, content any) element { return element{"t": kind, "c": content} }

func text(s string) element { return newElement("Str", s) }

func emptyAttr() []any { return []any{"", []any{}, []any{}} }

func kind(v any) string {
	e, _ := v.(element)
	t, _ := e["t"].(string)
	return t
}

// content returns the content of an element which consists of several parts.
func content(e element) []any {
	c, _ := e["c"].([]any)
	return c
}

func keep(e element) []any { return []any{e} }

// transform replaces the elements in v, the inner ones first. The function returns what an
// element is replaced with. It is also called for elements which are only a part of others, such
// as the alignment of a column, which must be kept.
func transform(v any, change func(e element) []any) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			item = transform(item, change)
			if kind(item) != "" {
				out = append(out, change(item.(element))...)
			} else {
				out = append(out, item)
			}
		}
		return out
	case element:
		for key, child := range v {
			v[key] = transform(child, change)
		}
	}
	return v
}

// walk calls the function for all elements in v.
func walk(v any, visit func(e element)) {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			walk(item, visit)
		}
	case element:
		if kind(v) != "" {
			visit(v)
		}
		for _, child := range v {
			walk(child, visit)
		}
	}
}

// contains reports whether there is an element of the kind in v.
func contains(v any, want string) (found bool) {
	walk(v, func(e element) { found = found || kind(e) == want })
	return found
}

// plainText returns the text in v.
func plainText(v any) string {
	var b strings.Builder
	walkText(v, &b)
	return b.String()
}

func walkText(v any, b *strings.Builder) {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			walkText(item, b)
		}
	case element:
		switch kind(v) {
		case "Str":
			s, _ := v["c"].(string)
			b.WriteString(s)
		case "Space", "SoftBreak", "LineBreak":
			b.WriteString(" ")
		case "Code", "Math":
			if c := content(v); len(c) == 2 {
				s, _ := c[1].(string)
				b.WriteString(s)
			}
		default:
			walkText(v["c"], b)
		}
	}
}

// attr returns the attributes of an element: its ID, the classes, and pairs of names and values.
func attr(e element) []any {
	index := 0
	switch kind(e) {
	case "Header":
		index = 1
	case "Div", "Span", "Link", "Image", "Code", "CodeBlock", "Figure", "Table":
	default:
		return nil
	}
	if c := content(e); len(c) > index {
		if a, _ := c[index].([]any); len(a) == 3 {
			return a
		}
	}
	return nil
}

func id(e element) string {
	if a := attr(e); a != nil {
		s, _ := a[0].(string)
		return s
	}
	return ""
}

func hasClass(e element, name string) bool {
	if a := attr(e); a != nil {
		classes, _ := a[1].([]any)
		return slices.Contains(classes, any(name))
	}
	return false
}

func value(e element, name string) string {
	if a := attr(e); a != nil {
		pairs, _ := a[2].([]any)
		for _, pair := range pairs {
			if p, _ := pair.([]any); len(p) == 2 && p[0] == name {
				s, _ := p[1].(string)
				return s
			}
		}
	}
	return ""
}

// target returns the address of a link or an image.
func target(e element) string {
	if c := content(e); len(c) == 3 {
		if t, _ := c[2].([]any); len(t) == 2 {
			s, _ := t[0].(string)
			return s
		}
	}
	return ""
}

func setTarget(e element, address string) { content(e)[2] = []any{address, ""} }

// caption returns the blocks of the caption of a figure or a table.
func caption(e element) []any {
	if c := content(e); len(c) > 1 {
		if parts, _ := c[1].([]any); len(parts) == 2 {
			blocks, _ := parts[1].([]any)
			return blocks
		}
	}
	return nil
}

// paragraphs turns tight blocks into paragraphs, which are separated from each other.
func paragraphs(blocks []any) []any {
	out := make([]any, 0, len(blocks))
	for _, block := range blocks {
		if kind(block) == "Plain" {
			block = newElement("Para", block.(element)["c"])
		}
		out = append(out, block)
	}
	return out
}

// inlines returns the content of an element with attributes and text.
func inlines(e element) []any {
	if c := content(e); len(c) > 1 {
		list, _ := c[1].([]any)
		return list
	}
	return nil
}
