package bibtex

import "strings"

// Type describes the fields of a type of entries. Alternatives are separated by |, and the
// first one is used for new entries.
type Type struct {
	Name     string
	Required []string
	Optional []string
}

// Types are the types which are offered. Others are kept as they are.
var Types = []Type{
	{"article", []string{"author", "title", "journal|journaltitle", "year|date"}, []string{"volume", "number|issue", "pages", "month", "doi", "url", "urldate", "issn", "note"}},
	{"book", []string{"author|editor", "title", "publisher", "year|date"}, []string{"subtitle", "edition", "volume", "series", "address|location", "translator", "isbn", "doi", "url", "urldate", "note"}},
	{"inbook", []string{"author", "title", "booktitle", "publisher", "year|date"}, []string{"editor", "chapter", "pages", "edition", "volume", "address|location", "isbn", "doi", "url", "urldate"}},
	{"incollection", []string{"author", "title", "booktitle", "publisher", "year|date"}, []string{"editor", "chapter", "pages", "edition", "volume", "series", "address|location", "isbn", "doi", "url", "urldate"}},
	{"inproceedings", []string{"author", "title", "booktitle", "year|date"}, []string{"editor", "pages", "volume", "series", "organization", "publisher", "address|location", "month", "doi", "url", "urldate"}},
	{"proceedings", []string{"title", "year|date"}, []string{"editor", "volume", "series", "organization", "publisher", "address|location", "doi", "url", "urldate"}},
	{"phdthesis", []string{"author", "title", "school|institution", "year|date"}, []string{"address|location", "month", "doi", "url", "urldate", "note"}},
	{"mastersthesis", []string{"author", "title", "school|institution", "year|date"}, []string{"address|location", "month", "doi", "url", "urldate", "note"}},
	{"techreport", []string{"author", "title", "institution", "year|date"}, []string{"number", "address|location", "month", "doi", "url", "urldate", "note"}},
	{"online", []string{"title", "url"}, []string{"author", "organization", "year|date", "urldate", "note"}},
	{"misc", []string{"title"}, []string{"author", "howpublished", "year|date", "month", "doi", "url", "urldate", "note"}},
	{"unpublished", []string{"author", "title"}, []string{"year|date", "month", "url", "note"}},
	{"manual", []string{"title"}, []string{"author", "organization", "edition", "address|location", "year|date", "url", "urldate", "note"}},
}

var otherNames = map[string]string{"conference": "inproceedings", "electronic": "online", "www": "online", "report": "techreport", "thesis": "phdthesis"}

// TypeOf returns the description of a type. Unknown ones have the fields of misc.
func TypeOf(name string) Type {
	name = strings.ToLower(name)
	if other, ok := otherNames[name]; ok {
		name = other
	}
	var misc Type
	for _, t := range Types {
		if t.Name == name {
			return t
		}
		if t.Name == "misc" {
			misc = t
		}
	}
	return misc
}

// FieldName returns the name of the used alternative, or the first one.
func (e *Entry) FieldName(alternatives string) string {
	names := strings.Split(alternatives, "|")
	for _, name := range names {
		if e.field(name) != nil {
			return name
		}
	}
	return names[0]
}

// Missing returns the names of required fields without a value. Entries can inherit fields
// from others.
func (e *Entry) Missing() []string {
	if e.Get("crossref", "xdata") != "" {
		return nil
	}
	var missing []string
	for _, field := range TypeOf(e.Type).Required {
		if names := strings.Split(field, "|"); e.Get(names...) == "" {
			missing = append(missing, names[0])
		}
	}
	return missing
}
