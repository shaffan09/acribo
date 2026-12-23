package editors

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/i18n"
	"looz.ws/typstify/ui/visual"
	"looz.ws/typstify/widgets"
)

var (
	bibliographyCall = regexp.MustCompile(`#bibliography\(([^)]*)`)
	quotedText       = regexp.MustCompile(`"([^"\n]+)"`)

	bibEntry  = regexp.MustCompile(`(?m)^\s*@(\w+)\s*\{\s*([^\s,{}]+)\s*,`)
	bibTitle  = regexp.MustCompile(`(?im)^\s*title\s*=\s*(.+?),?\s*$`)
	yamlEntry = regexp.MustCompile(`(?m)^([^\s#:][^:\n]*):[ \t]*$`)
	yamlTitle = regexp.MustCompile(`(?m)^\s+title:\s*(.+?)\s*$`)
)

const maxBibliography = 16 << 20

// citations returns the entries of the bibliography of a document. If it is not in this
// document, the ones of all .bib files in the project are returned.
func (te *TypstEditor) citations(source string) []visual.Citation {
	var files []string
	for _, call := range bibliographyCall.FindAllStringSubmatch(source, -1) {
		for _, name := range quotedText.FindAllStringSubmatch(call[1], -1) {
			switch strings.ToLower(filepath.Ext(name[1])) {
			case ".bib", ".yml", ".yaml":
				files = append(files, te.resolvePath(name[1]))
			}
		}
	}
	if root := te.srv.CurrentProjectDir(); len(files) == 0 && root != "" {
		files = findBibliographies(root)
	}
	var list []visual.Citation
	known := map[string]bool{}
	for _, file := range files {
		if info, err := os.Stat(file); err != nil || info.Size() > maxBibliography {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, c := range ParseCitations(string(data), strings.EqualFold(filepath.Ext(file), ".bib")) {
			if !known[c.Key] {
				known[c.Key] = true
				list = append(list, c)
			}
		}
	}
	return list
}

func findBibliographies(root string) []string {
	var files []string
	count := 0
	filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if count++; count > 5000 {
			return filepath.SkipAll
		}
		name := entry.Name()
		if entry.IsDir() && path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
			return filepath.SkipDir
		}
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(name), ".bib") {
			files = append(files, path)
		}
		return nil
	})
	return files
}

// ParseCitations returns the keys and titles in a file of BibTeX, or of Hayagriva.
func ParseCitations(text string, isBibTeX bool) []visual.Citation {
	entry, title := yamlEntry, yamlTitle
	if isBibTeX {
		entry, title = bibEntry, bibTitle
	}
	var list []visual.Citation
	matches := entry.FindAllStringSubmatchIndex(text, -1)
	for i, m := range matches {
		end := len(text)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		key := text[m[len(m)-2]:m[len(m)-1]]
		if isBibTeX {
			if kind := strings.ToLower(text[m[2]:m[3]]); kind == "comment" || kind == "string" || kind == "preamble" {
				continue
			}
		}
		c := visual.Citation{Key: strings.Trim(key, `"'`)}
		if found := title.FindStringSubmatch(text[m[1]:end]); found != nil {
			c.Title = strings.TrimSpace(strings.NewReplacer("{", "", "}", "", `"`, "").Replace(found[1]))
		}
		list = append(list, c)
	}
	return list
}

// layoutWords displays the number of words. Only the visual editor knows what is text.
func (te *TypstEditor) layoutWords(gtx C, th *theme.Theme) D {
	if !te.visualMode || te.visual == nil {
		return D{}
	}
	return layout.Inset{Right: unit.Dp(12)}.Layout(gtx, func(gtx C) D {
		label := material.Label(th.Theme, th.TextSize*0.9, i18n.Translate("%d words", te.visual.Words()))
		label.Color = widgets.MutedColor(th)
		label.MaxLines = 1
		return label.Layout(gtx)
	})
}
