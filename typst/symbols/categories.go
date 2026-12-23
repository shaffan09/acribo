package symbols

import (
	"strings"
	"sync"
)

// Category is a group of common symbols. Title is translated when it is displayed.
type Category struct {
	Title   string
	Symbols []Symbol
}

// The names of common symbols, in the order in which they are displayed.
var categories = []struct{ title, names string }{
	{"Greek", `alpha beta gamma delta epsilon epsilon.alt zeta eta theta theta.alt iota kappa lambda mu nu xi omicron pi
		rho sigma sigma.alt tau upsilon phi phi.alt chi psi omega
		Gamma Delta Theta Lambda Xi Pi Sigma Upsilon Phi Psi Omega`},
	{"Operators", `plus minus plus.minus minus.plus times div dot.op ast.op star.op compose bullet
		plus.o minus.o times.o dot.o union inter union.sq inter.sq without product.co and or not
		dagger dagger.double smash convolve wreath`},
	{"Relations", `eq eq.not lt gt lt.eq gt.eq lt.double gt.double equiv approx tilde.op tilde.eq tilde.equiv prop
		prec succ prec.eq succ.eq eq.def colon.eq parallel perp divides divides.not models asymp
		lt.not gt.not lt.eq.not gt.eq.not approx.not equiv.not`},
	{"Arrows", `arrow.r arrow.l arrow.t arrow.b arrow.l.r arrow.t.b arrow.r.double arrow.l.double arrow.l.r.double
		arrow.t.double arrow.b.double arrow.r.long arrow.l.long arrow.l.r.long arrow.r.double.long arrow.l.double.long arrow.l.r.double.long
		arrow.r.bar arrow.r.hook arrow.l.hook arrow.r.tail arrow.r.twohead arrow.r.squiggly arrow.r.dashed arrow.r.not arrow.r.double.not
		arrow.tr arrow.br arrow.tl arrow.bl harpoon.rt harpoon.rb harpoon.lt harpoon.lb harpoons.rtlb arrows.rr arrows.rl`},
	{"Sets and Logic", `in in.not in.rev subset supset subset.eq supset.eq subset.neq supset.neq subset.not supset.not
		union.big inter.big emptyset nothing forall exists exists.not and or not top bot tack.r tack.l therefore because
		NN ZZ QQ RR CC PP EE FF HH aleph`},
	{"Big Operators", `sum product product.co integral integral.double integral.triple integral.cont integral.surf integral.vol
		union.big inter.big union.sq.big and.big or.big plus.o.big times.o.big dot.o.big`},
	{"Miscellaneous", `infinity partial nabla planck ell Re Im degree prime prime.double angle angle.right triangle.t square.stroked
		circle.stroked diamond.stroked star.filled dots.h dots.h.c dots.v dots.down dots.up checkmark hash percent dollar section copyright
		chevron.l chevron.r floor.l floor.r ceil.l ceil.r bar.v bar.v.double`},
}

// aliases are other words for symbols, as they are named in LaTeX or in plain English.
var aliases = map[string][]string{
	"to":           {"arrow.r"},
	"rightarrow":   {"arrow.r", "arrow.r.double"},
	"leftarrow":    {"arrow.l", "arrow.l.double"},
	"implies":      {"arrow.r.double.long", "arrow.r.double"},
	"iff":          {"arrow.l.r.double.long", "arrow.l.r.double"},
	"mapsto":       {"arrow.r.bar"},
	"leq":          {"lt.eq"},
	"geq":          {"gt.eq"},
	"neq":          {"eq.not"},
	"less":         {"lt", "lt.eq"},
	"greater":      {"gt", "gt.eq"},
	"equal":        {"eq", "equiv"},
	"pm":           {"plus.minus"},
	"mp":           {"minus.plus"},
	"cdot":         {"dot.op"},
	"cap":          {"inter"},
	"cup":          {"union"},
	"bigcap":       {"inter.big"},
	"bigcup":       {"union.big"},
	"otimes":       {"times.o"},
	"oplus":        {"plus.o"},
	"int":          {"integral"},
	"oint":         {"integral.cont"},
	"prod":         {"product"},
	"element":      {"in", "in.not"},
	"notin":        {"in.not"},
	"empty":        {"emptyset"},
	"infty":        {"infinity"},
	"varepsilon":   {"epsilon"},
	"varphi":       {"phi"},
	"proportional": {"prop"},
	"hbar":         {"planck"},
	"reals":        {"RR"},
	"integers":     {"ZZ"},
	"naturals":     {"NN"},
	"complex":      {"CC"},
	"rationals":    {"QQ"},
	"cdots":        {"dots.h.c"},
	"ldots":        {"dots.h"},
	"vdots":        {"dots.v"},
	"ddots":        {"dots.down"},
}

// Categories returns the groups of common symbols.
var Categories = sync.OnceValue(func() []Category {
	var result []Category
	for _, c := range categories {
		category := Category{Title: c.title}
		for _, name := range strings.Fields(c.names) {
			if char, ok := Lookup(name); ok {
				category.Symbols = append(category.Symbols, Symbol{Name: name, Char: char})
			}
		}
		result = append(result, category)
	}
	return result
})
