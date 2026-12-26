package pkg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"acribo/typst"
	"github.com/typstify/tpix-cli/api"
)

const (
	// previewNamespace contains the public packages. They don't need an account.
	previewNamespace = "preview"
	packageServer    = "https://packages.typst.org/preview/"

	indexTimeout   = 30 * time.Second
	indexLifetime  = time.Hour
	maxIndexSize   = 64 << 20
	maxPictureSize = 5 << 20
)

// TemplateCategories are the categories which are offered for templates.
var TemplateCategories = []string{"thesis", "paper", "report", "book", "presentation", "cv", "poster", "office", "flyer"}

// templateIndex keeps the public templates in memory.
type templateIndex struct {
	mu     sync.Mutex
	server string
	list   []TypstPkg
	loaded time.Time
}

// indexEntry is a version of a package in the index of the server.
type indexEntry struct {
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	License     string          `json:"license"`
	Authors     []string        `json:"authors"`
	Categories  []string        `json:"categories"`
	Disciplines []string        `json:"disciplines"`
	Keywords    []string        `json:"keywords"`
	Compiler    string          `json:"compiler"`
	UpdatedAt   int64           `json:"updatedAt"`
	Template    json.RawMessage `json:"template"`
}

// compareVersions compares versions like 0.12.1. Missing numbers are zero.
func compareVersions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		number := func(parts []string) int {
			if i >= len(parts) {
				return 0
			}
			n, _ := strconv.Atoi(parts[i])
			return n
		}
		if c := cmp.Compare(number(x), number(y)); c != 0 {
			return c
		}
	}
	return 0
}

// parseTemplates returns the newest version of each template which works with the compiler. The
// ones which were updated last are first. An empty compiler accepts all versions.
func parseTemplates(data []byte, compiler string) ([]TypstPkg, error) {
	var entries []indexEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	newest := map[string]indexEntry{}
	for _, e := range entries {
		if len(e.Template) == 0 || string(e.Template) == "null" || e.Name == "" || e.Version == "" {
			continue
		}
		if compiler != "" && compareVersions(e.Compiler, compiler) > 0 {
			continue
		}
		if old, ok := newest[e.Name]; !ok || compareVersions(e.Version, old.Version) > 0 {
			newest[e.Name] = e
		}
	}
	list := make([]TypstPkg, 0, len(newest))
	for _, e := range newest {
		list = append(list, TypstPkg{
			SearchResult: api.SearchResult{
				Name: e.Name, Namespace: previewNamespace, Description: e.Description, LatestVersion: e.Version, License: e.License,
				IsTemplate: true, Authors: e.Authors, Categories: e.Categories, Disciplines: e.Disciplines, PublishedAt: time.Unix(e.UpdatedAt, 0),
			},
			Keywords: e.Keywords,
			Versions: []api.PackageVersionInfo{{Version: e.Version, MinCompilerVer: e.Compiler}},
		})
	}
	slices.SortFunc(list, func(a, b TypstPkg) int {
		return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), strings.Compare(a.Name, b.Name))
	})
	return list, nil
}

// SetServer replaces the address of the package server, which ends with a slash.
func (s *TypstPkgService) SetServer(address string) {
	s.templates.mu.Lock()
	defer s.templates.mu.Unlock()
	s.templates.server, s.templates.list = address, nil
}

// download returns a file of the package server.
func (s *TypstPkgService) download(ctx context.Context, name string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.templates.server+name, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New(response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("the file is too large")
	}
	return data, err
}

// Templates returns the public templates, and the ones of the teams of the user after a
// sign-in. Without a connection these are the downloaded ones, and online is not set.
func (s *TypstPkgService) Templates(ctx context.Context) (list []TypstPkg, online bool, err error) {
	s.templates.mu.Lock()
	defer s.templates.mu.Unlock()
	if s.templates.list == nil || time.Since(s.templates.loaded) > indexLifetime {
		data, err := s.download(ctx, "index.json", maxIndexSize)
		if err == nil {
			var parsed []TypstPkg
			if parsed, err = parseTemplates(data, typst.CurrentVersion()); err == nil {
				s.templates.list, s.templates.loaded = parsed, time.Now()
			}
		}
		if err != nil {
			log.Println("load the templates failed: ", err)
			if s.templates.list == nil {
				list, err := s.cachedTemplates()
				return list, false, err
			}
		}
	}
	list = slices.Clone(s.templates.list)
	if s.tpixConfig.ApiKey != "" {
		own, _, err := s.SearchPkgs("", "template", "", "")
		if err != nil {
			log.Println("load the templates of the teams failed: ", err)
		}
		own = slices.DeleteFunc(own, func(p TypstPkg) bool { return p.Namespace == previewNamespace })
		list = slices.Concat(own, list)
	}
	return list, true, nil
}

// cachedTemplates returns the downloaded templates.
func (s *TypstPkgService) cachedTemplates() ([]TypstPkg, error) {
	list, err := s.CachedPkgs()
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(p TypstPkg) bool { return !p.IsTemplate || len(p.Versions) == 0 })
	for i := range list {
		list[i].LatestVersion = slices.MaxFunc(list[i].Versions, func(a, b api.PackageVersionInfo) int { return compareVersions(a.Version, b.Version) }).Version
	}
	slices.SortFunc(list, func(a, b TypstPkg) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

// HasPicture reports whether there is a picture of the package.
func (p *TypstPkg) HasPicture() bool { return p.IsTemplate && p.Namespace == previewNamespace }

// Picture downloads the small picture of a template.
func (s *TypstPkgService) Picture(ctx context.Context, p TypstPkg) ([]byte, error) {
	if !p.HasPicture() {
		return nil, errors.New("the package has no picture")
	}
	return s.download(ctx, "thumbnails/"+url.PathEscape(fmt.Sprintf("%s-%s-small.webp", p.Name, p.LatestVersion)), maxPictureSize)
}

// Matches reports whether a template belongs to the category, and contains all words of the
// query. Both can be empty.
func (p *TypstPkg) Matches(category, query string) bool {
	if category != "" && !slices.Contains(p.Categories, category) {
		return false
	}
	text := strings.ToLower(strings.Join(slices.Concat([]string{p.Namespace, p.Name, p.Description}, p.Categories, p.Disciplines, p.Keywords), " "))
	for word := range strings.FieldsSeq(strings.ToLower(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// CreateFromTemplate creates a project with a template like @preview/name:1.0.0 in a new folder.
func (s *TypstPkgService) CreateFromTemplate(template, dir string, options *typst.InitCmdOptions) error {
	// Typst downloads the public templates itself. The other ones need the account.
	if !strings.HasPrefix(template, "@"+previewNamespace+"/") {
		if _, _, err := s.DownloadWithSpec(template); err != nil {
			return err
		}
	}
	return typst.InitCmd(template, dir, options)
}
