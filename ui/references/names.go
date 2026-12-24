package references

import (
	"image/color"
	"strconv"

	"acribo/i18n"
)

// warningColor marks references which can be used, but are not complete.
var warningColor = color.NRGBA{R: 0xd0, G: 0x8a, B: 0x1e, A: 0xff}

func itoa(n int) string { return strconv.Itoa(n) }

// TypeTitle returns the name of a type of references for the user.
func TypeTitle(name string) string {
	switch name {
	case "article":
		return i18n.Translate("Journal Article")
	case "book":
		return i18n.Translate("Book")
	case "inbook":
		return i18n.Translate("Part of a Book")
	case "incollection":
		return i18n.Translate("Chapter in a Collection")
	case "inproceedings", "conference":
		return i18n.Translate("Conference Paper")
	case "proceedings":
		return i18n.Translate("Conference Proceedings")
	case "phdthesis", "thesis":
		return i18n.Translate("Doctoral Thesis")
	case "mastersthesis":
		return i18n.Translate("Master's Thesis")
	case "techreport", "report":
		return i18n.Translate("Report")
	case "online", "electronic", "www":
		return i18n.Translate("Website")
	case "misc":
		return i18n.Translate("Other")
	case "unpublished":
		return i18n.Translate("Unpublished Work")
	case "manual":
		return i18n.Translate("Manual")
	}
	return "@" + name
}

// FieldTitle returns the name of a field for the user. Unknown ones keep their name.
func FieldTitle(name string) string {
	switch name {
	case "author":
		return i18n.Translate("Authors")
	case "editor":
		return i18n.Translate("Editors")
	case "translator":
		return i18n.Translate("Translators")
	case "title":
		return i18n.Translate("Title")
	case "subtitle":
		return i18n.Translate("Subtitle")
	case "journal", "journaltitle":
		return i18n.Translate("Journal")
	case "booktitle":
		return i18n.Translate("Title of the Book")
	case "year":
		return i18n.Translate("Year")
	case "date":
		return i18n.Translate("Date")
	case "month":
		return i18n.Translate("Month")
	case "volume":
		return i18n.Translate("Volume")
	case "number", "issue":
		return i18n.Translate("Number")
	case "pages":
		return i18n.Translate("Pages")
	case "chapter":
		return i18n.Translate("Chapter")
	case "edition":
		return i18n.Translate("Edition")
	case "series":
		return i18n.Translate("Series")
	case "publisher":
		return i18n.Translate("Publisher")
	case "address", "location":
		return i18n.Translate("Place")
	case "organization":
		return i18n.Translate("Organization")
	case "institution":
		return i18n.Translate("Institution")
	case "school":
		return i18n.Translate("University")
	case "howpublished":
		return i18n.Translate("How Published")
	case "doi":
		return "DOI"
	case "url":
		return "URL"
	case "urldate":
		return i18n.Translate("Accessed On")
	case "isbn":
		return "ISBN"
	case "issn":
		return "ISSN"
	case "note":
		return i18n.Translate("Note")
	case "abstract":
		return i18n.Translate("Abstract")
	case "keywords":
		return i18n.Translate("Keywords")
	}
	return name
}

// fieldHint returns an example for the content of a field.
func fieldHint(name string) string {
	switch name {
	case "author", "editor", "translator":
		return i18n.Translate("Last Name, First Name and Last Name, First Name")
	case "date", "urldate":
		return i18n.Translate("YYYY-MM-DD")
	case "pages":
		return "12--34"
	}
	return ""
}

// fieldWidth returns the part of a row for a field, in sixths.
func fieldWidth(name string) int {
	switch name {
	case "year", "date", "month", "volume", "number", "issue", "pages", "edition", "chapter":
		return 2
	case "isbn", "issn", "doi", "urldate", "address", "location", "series", "publisher", "organization", "institution", "school":
		return 3
	}
	return 6
}
