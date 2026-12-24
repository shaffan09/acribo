package tests

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"acribo/service/lookup"
	"acribo/typst/bibtex"
)

func TestIdentify(t *testing.T) {
	for text, want := range map[string]struct {
		kind lookup.Kind
		id   string
	}{
		"10.1038/nature14539":                          {lookup.DOI, "10.1038/nature14539"},
		" https://doi.org/10.1038/nature14539. ":       {lookup.DOI, "10.1038/nature14539"},
		"doi:10.1016/S0140-6736(05)67724-0":            {lookup.DOI, "10.1016/S0140-6736(05)67724-0"},
		"(see 10.1000/abc)":                            {lookup.DOI, "10.1000/abc"},
		"https://doi.org/10.1016%2Fj.x":                {lookup.DOI, "10.1016/j.x"},
		"https://dl.acm.org/doi/10.1145/3292500?x=1#y": {lookup.DOI, "10.1145/3292500"},
		"arXiv:1706.03762v5":                           {lookup.ArXiv, "1706.03762v5"},
		"https://arxiv.org/pdf/1706.03762":             {lookup.ArXiv, "1706.03762"},
		"hep-th/9711200":                               {lookup.ArXiv, "hep-th/9711200"},
		"978-0-13-110362-7":                            {lookup.ISBN, "9780131103627"},
		"ISBN 0-8044-2957-X":                           {lookup.ISBN, "080442957X"},
		"978-0-13-110362-8":                            {lookup.Unknown, ""},
		"Attention is all you need":                    {lookup.Unknown, ""},
		"":                                             {lookup.Unknown, ""},
	} {
		if kind, id := lookup.Identify(text); kind != want.kind || id != want.id {
			t.Errorf("%q: got %d %q", text, kind, id)
		}
	}
}

const (
	article = ` @article{LeCun_2015, title={Deep <i>learning</i> \& &amp; more}, volume={521}, ISSN={1476-4687}, url={http://dx.doi.org/10.1038/nature14539}, DOI={10.1038/nature14539}, number={7553}, journal={Nature}, publisher={Springer}, author={LeCun, Yann and Hinton, Geoffrey}, year={2015}, month=May, pages={436–444} }`
	dataset = "@misc{https://doi.org/10.5281/zenodo.1,\n  doi = {10.5281/ZENODO.1},\n  url = {https://zenodo.org/doi/10.5281/zenodo.1},\n  author = {The team, },\n  title = {pandas},\n  year = {2026}\n}"
	books   = `{"ISBN:0131103628": {"title": "C", "authors": [{"name": "Brian W. Kernighan"}, {"name": "Dennis Ritchie"}], "publishers": [{"name": "Prentice Hall"}], "publish_date": "March 1988"}}`
)

func TestFind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agent := r.UserAgent(); agent != "Acribo" {
			t.Errorf("the user agent is %q", agent)
		}
		switch r.URL.Path {
		case "/10.1000/redirect":
			http.Redirect(w, r, "/registry", http.StatusFound)
		case "/registry":
			if r.Header.Get("Accept") != "application/x-bibtex" {
				t.Error("the format is lost")
			}
			w.Write([]byte(article))
		case "/10.1000/data":
			w.Write([]byte(dataset))
		case "/10.1000/large":
			w.Write([]byte(strings.Repeat("x", 2<<20)))
		case "/10.1000/page":
			w.Write([]byte("<html></html>"))
		case "/10.1000/broken":
			w.WriteHeader(http.StatusInternalServerError)
		case "/10.1000/slow":
			<-r.Context().Done()
		case "/api/books":
			if r.URL.Query().Get("bibkeys") == "ISBN:0131103628" {
				w.Write([]byte(books))
			} else {
				w.Write([]byte("{}"))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := &lookup.Client{HTTP: server.Client(), DOI: server.URL, ArXiv: server.URL, OpenLibrary: server.URL}

	source, err := client.Find(t.Context(), "10.1000/redirect")
	want := "@article{key,\n  author = {LeCun, Yann and Hinton, Geoffrey},\n  title = {Deep learning \\& & more},\n  journal = {Nature},\n  year = {2015},\n  volume = {521},\n  issn = {1476-4687},\n  doi = {10.1038/nature14539},\n  number = {7553},\n  month = may,\n  pages = {436--444},\n}\n"
	if err != nil || source != want {
		t.Errorf("got %s, %v", source, err)
	}
	source, err = client.Find(t.Context(), "10.1000/data")
	if r := bibtex.Parse([]rune(source)); err != nil || len(r.Entries) != 1 || r.Entries[0].Reference().Label() != "The team 2026" {
		t.Errorf("got %s, %v", source, err)
	}
	source, err = client.Find(t.Context(), "0131103628")
	if r := bibtex.Parse([]rune(source)); err != nil || len(r.Entries) != 1 || r.Entries[0].Reference().Label() != "Kernighan & Ritchie 1988" || r.Entries[0].Get("isbn") != "0131103628" {
		t.Errorf("got %s, %v", source, err)
	}
	for id, want := range map[string]error{"10.1000/none": lookup.ErrNotFound, "10.1000/page": lookup.ErrNotFound, "9780131103627": lookup.ErrNotFound, "1706.03762": lookup.ErrNotFound, "text": lookup.ErrIdentifier} {
		if _, err := client.Find(t.Context(), id); !errors.Is(err, want) {
			t.Errorf("%s: got %v", id, err)
		}
	}
	for _, id := range []string{"10.1000/large", "10.1000/broken"} {
		if _, err := client.Find(t.Context(), id); err == nil || errors.Is(err, lookup.ErrNotFound) {
			t.Errorf("%s: got %v", id, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Find(ctx, "10.1000/slow"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// TestServices uses the public services. It only runs if it is requested.
func TestServices(t *testing.T) {
	if os.Getenv("ACRIBO_ONLINE") == "" {
		t.Skip("ACRIBO_ONLINE is not set")
	}
	for id, want := range map[string]string{"10.1038/nature14539": "LeCun et al. 2015", "1706.03762": "Vaswani et al. 2023", "0131103628": "Kernighan & Ritchie 1988", "10.5281/zenodo.3509134": "The pandas development team"} {
		source, err := lookup.New().Find(t.Context(), id)
		f := bibtex.Parse([]rune(source))
		if err != nil || len(f.Entries) != 1 || !strings.HasPrefix(f.Entries[0].Reference().Label(), want) {
			t.Errorf("%s: got %s, %v", id, source, err)
		}
	}
	if _, err := lookup.New().Find(t.Context(), "10.1000/does-not-exist-xyz"); !errors.Is(err, lookup.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}
