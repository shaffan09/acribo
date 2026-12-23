package formula

import "looz.ws/typstify/typst/symbols"

// DialogForTest gives access to the content of the dialog.
type DialogForTest struct{ *Dialog }

func (d DialogForTest) Source() string    { return d.source }
func (d DialogForTest) Code() string      { return d.code.Text() }
func (d DialogForTest) SetCode(s string)  { d.code.SetText(s); d.source = s; d.parse() }
func (d DialogForTest) IsDisplay() bool   { return d.display.Value }
func (d DialogForTest) SetDisplay(v bool) { d.display.Value = v }
func (d DialogForTest) ParseErr() error   { return d.parseErr }
func (d DialogForTest) Insert(code string) {
	d.insert(code, nil)
}

// Rendering returns the result of Typst for the current source.
func (d DialogForTest) Rendering() (done bool, err error) {
	return d.render.err != nil || d.render.hasImage, d.render.err
}

// PaletteNamesForTest returns the names in the palette before they are translated.
func PaletteNamesForTest() []string {
	var names []string
	for _, s := range structures {
		names = append(names, s.name)
	}
	for _, c := range symbols.Categories() {
		names = append(names, c.Title)
	}
	return names
}
