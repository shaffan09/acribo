// Package lookup finds references by their DOI, arXiv number or ISBN.
//
// Only the identifier is sent. A DOI is resolved by doi.org, which redirects to the registry of
// the publisher, like Crossref or DataCite.
package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"acribo/typst/bibtex"
)

// Kind is the type of an identifier.
type Kind uint8

const (
	Unknown Kind = iota
	DOI
	ArXiv
	ISBN
)

var (
	// ErrNotFound is returned if there is no reference with the identifier.
	ErrNotFound = errors.New("not found")
	// ErrIdentifier is returned if a text is no identifier.
	ErrIdentifier = errors.New("unknown identifier")
)

var (
	doiPattern   = regexp.MustCompile(`\b10\.\d{4,9}/[^\s"<>]+`)
	arxivURL     = regexp.MustCompile(`(?i)(?:arxiv\.org/(?:abs|pdf|html|bibtex)/|arxiv:\s*)((?:[a-z-]+(?:\.[a-z]{2})?/\d{7}|\d{4}\.\d{4,5})(?:v\d+)?)`)
	arxivNumber  = regexp.MustCompile(`^(?:[a-z-]+(?:\.[A-Z]{2})?/\d{7}|\d{4}\.\d{4,5})(?:v\d+)?$`)
	isbnPattern  = regexp.MustCompile(`^(?i)(?:isbn(?:-1[03])?:?\s*)?([\d][\d\s-]{8,16}[\dx])$`)
	tagPattern   = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	yearPattern  = regexp.MustCompile(`\d{4}`)
	unusedFields = []string{"copyright", "keywords", "abstract", "language", "archiveprefix", "primaryclass"}
)

// Identify returns the identifier in a text, which can also be a web address.
func Identify(text string) (Kind, string) {
	text = strings.TrimSpace(text)
	if m := arxivURL.FindStringSubmatch(text); m != nil {
		return ArXiv, m[1]
	}
	if arxivNumber.MatchString(text) {
		return ArXiv, text
	}
	if unescaped, err := url.PathUnescape(text); err == nil && strings.Contains(text, "doi.org/") {
		text = unescaped
	}
	if doi := doiPattern.FindString(text); doi != "" {
		if strings.Contains(text, "://") && !strings.Contains(text, "doi.org/") {
			doi, _, _ = strings.Cut(doi, "?") // the address of a publisher
			doi, _, _ = strings.Cut(doi, "#")
		}
		doi = strings.TrimRight(doi, ".,;:'")
		for strings.HasSuffix(doi, ")") && strings.Count(doi, ")") > strings.Count(doi, "(") {
			doi = strings.TrimSuffix(doi, ")")
		}
		return DOI, doi
	}
	if m := isbnPattern.FindStringSubmatch(text); m != nil {
		if isbn := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(m[1])); isValidISBN(isbn) {
			return ISBN, isbn
		}
	}
	return Unknown, ""
}

func isValidISBN(isbn string) bool {
	sum := 0
	for i, r := range isbn {
		digit := int(r - '0')
		if r == 'X' {
			if len(isbn) != 10 || i != 9 {
				return false
			}
			digit = 10
		}
		switch {
		case len(isbn) == 10:
			sum += digit * (10 - i)
		case i%2 == 1:
			sum += digit * 3
		default:
			sum += digit
		}
	}
	return len(isbn) == 10 && sum%11 == 0 || len(isbn) == 13 && sum%10 == 0
}

const (
	timeout     = 20 * time.Second
	maxResponse = 1 << 20
)

// Client looks up references.
type Client struct {
	HTTP *http.Client
	// The addresses of the services.
	DOI, ArXiv, OpenLibrary string
}

// New returns a client for the public services.
func New() *Client {
	return &Client{
		HTTP: &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 || via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return errors.New("unexpected redirect")
			}
			return nil
		}},
		DOI: "https://doi.org", ArXiv: "https://arxiv.org", OpenLibrary: "https://openlibrary.org",
	}
}

// Find returns the source code of the entry for an identifier. Its key has to be replaced.
func (c *Client) Find(ctx context.Context, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	kind, id := Identify(text)
	path := (&url.URL{Path: "/" + id}).EscapedPath()
	var data []byte
	var err error
	switch kind {
	case DOI:
		data, err = c.get(ctx, c.DOI+path, "application/x-bibtex")
	case ArXiv:
		data, err = c.get(ctx, c.ArXiv+"/bibtex"+path, "text/plain")
	case ISBN:
		query := url.Values{"bibkeys": {"ISBN:" + id}, "jscmd": {"data"}, "format": {"json"}}
		if data, err = c.get(ctx, c.OpenLibrary+"/api/books?"+query.Encode(), "application/json"); err != nil {
			return "", err
		}
		return book(data, id)
	default:
		return "", ErrIdentifier
	}
	if err != nil {
		return "", err
	}
	return tidy(string(data))
}

func (c *Client) get(ctx context.Context, address, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "Acribo")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: %s", req.URL.Host, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err == nil && len(data) > maxResponse {
		err = errors.New("the answer is too large")
	}
	return data, err
}

func plain(text string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tagPattern.ReplaceAllString(text, ""))), " ")
}

// tidy formats the first entry of an answer, and removes what is not needed.
func tidy(source string) (string, error) {
	// The key can be a web address or missing.
	if open := strings.IndexByte(source, '{'); open >= 0 {
		if comma := strings.IndexByte(source[open:], ','); comma >= 0 {
			source = source[:open] + "{key" + source[open+comma:]
		}
	}
	f := bibtex.Parse([]rune(source))
	if len(f.Entries) == 0 {
		return "", ErrNotFound
	}
	e := &f.Entries[0]
	kind := strings.ToLower(e.Type)
	doi := e.Get("doi")
	if found, id := Identify(doi); found == DOI {
		doi = id
	}
	var values []bibtex.Value
	for _, v := range e.Values() {
		v.Text = plain(v.Text)
		switch {
		case slices.Contains(unusedFields, v.Name), kind == "article" && v.Name == "publisher":
			continue
		case v.Name == "url" && doi != "" && strings.Contains(strings.ToLower(v.Text), "doi.org/"):
			continue // It is created from the DOI.
		case v.Name == "doi":
			v.Text = doi
		case v.Name == "month":
			v.Text = strings.ToLower(v.Text)
		case v.Name == "pages":
			v.Text = strings.ReplaceAll(strings.ReplaceAll(v.Text, "–", "--"), "---", "--")
		case v.Name == "author" || v.Name == "editor":
			v.Text = authors(v.Text)
		}
		values = append(values, v)
	}
	order := func(v bibtex.Value) int {
		if i := slices.Index([]string{"author", "editor", "title", "subtitle", "journal", "booktitle", "year"}, v.Name); i >= 0 {
			return i
		}
		return 100
	}
	slices.SortStableFunc(values, func(a, b bibtex.Value) int { return order(a) - order(b) })
	return bibtex.Format(kind, "key", values), nil
}

// authors puts the names of organizations, which end with a comma, in brackets.
func authors(text string) string {
	names := strings.Split(text, " and ")
	for i, name := range names {
		if name = strings.TrimSpace(name); strings.HasSuffix(name, ",") {
			name = "{" + strings.TrimSuffix(name, ",") + "}"
		}
		names[i] = name
	}
	return strings.Join(names, " and ")
}

// book returns the entry for an answer of Open Library.
func book(data []byte, isbn string) (string, error) {
	type named []struct {
		Name string `json:"name"`
	}
	var books map[string]struct {
		Title       string `json:"title"`
		Subtitle    string `json:"subtitle"`
		Authors     named  `json:"authors"`
		Publishers  named  `json:"publishers"`
		Places      named  `json:"publish_places"`
		PublishDate string `json:"publish_date"`
	}
	if err := json.Unmarshal(data, &books); err != nil {
		return "", err
	}
	for _, b := range books {
		first := func(list named) string {
			if len(list) == 0 {
				return ""
			}
			return plain(list[0].Name)
		}
		var names []string
		for _, a := range b.Authors {
			names = append(names, plain(a.Name))
		}
		return bibtex.Format("book", "key", []bibtex.Value{
			{Name: "author", Text: strings.Join(names, " and ")}, {Name: "title", Text: plain(b.Title)}, {Name: "subtitle", Text: plain(b.Subtitle)},
			{Name: "publisher", Text: first(b.Publishers)}, {Name: "address", Text: first(b.Places)},
			{Name: "year", Text: yearPattern.FindString(b.PublishDate)}, {Name: "isbn", Text: isbn},
		}), nil
	}
	return "", ErrNotFound
}
