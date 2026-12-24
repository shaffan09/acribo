package typst

import "strings"

// CitationStyle is a style for citations and the list of references which is built into Typst.
type CitationStyle struct {
	// Name is the value of the argument style.
	Name, Title string
	// Common styles are displayed first.
	Common bool
}

// DefaultCitationStyle is used by Typst if a document has none.
const DefaultCitationStyle = "ieee"

// CitationStyles are the offered styles. The names are the ones which are not deprecated.
var CitationStyles = []CitationStyle{
	{"apa", "APA", true},
	{"mla", "MLA", true},
	{"chicago-author-date", "Chicago (Author-Date)", true},
	{"chicago-notes", "Chicago (Notes)", true},
	{"chicago-shortened-notes", "Chicago (Shortened Notes)", true},
	{"harvard-cite-them-right", "Harvard", true},
	{"ieee", "IEEE", true},
	{"nlm-citation-sequence", "Vancouver", true},
	{"american-medical-association", "AMA", true},
	{"american-chemical-society", "ACS", true},
	{"nature", "Nature", true},

	{"association-for-computing-machinery", "ACM", false},
	{"american-anthropological-association", "American Anthropological Association", false},
	{"american-geophysical-union", "American Geophysical Union", false},
	{"american-political-science-association", "APSA", false},
	{"american-physics-society", "APS", false},
	{"american-society-of-civil-engineers", "ASCE", false},
	{"american-society-of-mechanical-engineers", "ASME", false},
	{"american-sociological-association", "ASA", false},
	{"cell", "Cell", false},
	{"deutsche-gesellschaft-für-psychologie", "DGPs", false},
	{"elsevier-harvard", "Elsevier (Harvard)", false},
	{"elsevier-vancouver", "Elsevier (Vancouver)", false},
	{"elsevier-with-titles", "Elsevier (with Titles)", false},
	{"frontiers", "Frontiers", false},
	{"gb-7714-2015-author-date", "GB/T 7714 (Author-Date)", false},
	{"gb-7714-2015-numeric", "GB/T 7714 (Numeric)", false},
	{"iso-690-author-date", "ISO 690 (Author-Date)", false},
	{"iso-690-numeric", "ISO 690 (Numeric)", false},
	{"multidisciplinary-digital-publishing-institute", "MDPI", false},
	{"plos", "PLOS", false},
	{"royal-society-of-chemistry", "RSC", false},
	{"springer-basic", "Springer (Numeric)", false},
	{"springer-basic-author-date", "Springer (Author-Date)", false},
	{"springer-lecture-notes-in-computer-science", "Springer LNCS", false},
	{"the-lancet", "The Lancet", false},
	{"turabian-author-date", "Turabian (Author-Date)", false},
	{"nlm-citation-sequence-superscript", "Vancouver (Superscript)", false},
}

// otherStyles are other names of the styles, some of which are deprecated.
var otherStyles = map[string]string{
	"american-psychological-association": "apa", "modern-language-association": "mla", "chicago-fullnotes": "chicago-notes", "vancouver": "nlm-citation-sequence", "vancouver-superscript": "nlm-citation-sequence-superscript",
	"institute-of-electrical-and-electronics-engineers": "ieee", "public-library-of-science": "plos",
}

// FindCitationStyle returns the style with a name. An empty name is the default style.
func FindCitationStyle(name string) (CitationStyle, bool) {
	name = strings.ToLower(name)
	if other, ok := otherStyles[name]; ok {
		name = other
	}
	if name == "" {
		name = DefaultCitationStyle
	}
	for _, s := range CitationStyles {
		if s.Name == name {
			return s, true
		}
	}
	return CitationStyle{Name: name, Title: name}, false
}
