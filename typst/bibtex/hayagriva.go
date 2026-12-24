package bibtex

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseHayagriva returns the references of a file in the YAML format of Typst.
func ParseHayagriva(src []rune) ([]Reference, error) {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(string(src)), &root); err != nil {
		return nil, fmt.Errorf("read bibliography: %w", err)
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return nil, nil
	}
	lines := []int{0} // the offsets of the lines
	for i, r := range src {
		if r == '\n' {
			lines = append(lines, i+1)
		}
	}
	var list []Reference
	entries := root.Content[0].Content
	for i := 0; i+1 < len(entries); i += 2 {
		key, entry := entries[i], entries[i+1]
		if entry.Kind != yaml.MappingNode {
			continue
		}
		r := Reference{Key: key.Value, Type: strings.ToLower(yamlText(yamlField(entry, "type")))}
		if key.Line > 0 && key.Line <= len(lines) {
			r.Offset = lines[key.Line-1]
		}
		r.Title = yamlText(yamlField(entry, "title"))
		r.Year = yearPattern.FindString(yamlText(yamlField(entry, "date")))
		r.URL = yamlText(yamlField(entry, "url"))
		r.DOI = yamlText(yamlField(yamlField(entry, "serial-number"), "doi"))
		authors := yamlField(entry, "author")
		if authors == nil {
			authors = yamlField(entry, "editor")
		}
		r.Authors = yamlNames(authors)
		parent := yamlField(entry, "parent")
		if parent != nil && parent.Kind == yaml.SequenceNode && len(parent.Content) > 0 {
			parent = parent.Content[0]
		}
		if r.Container = yamlText(yamlField(parent, "title")); r.Container == "" {
			r.Container = yamlText(yamlField(entry, "publisher"))
		}
		if r.Year == "" {
			r.Year = yearPattern.FindString(yamlText(yamlField(parent, "date")))
		}
		if r.Title == "" {
			r.Missing = []string{"title"}
		}
		list = append(list, r)
	}
	return list, nil
}

func yamlField(node *yaml.Node, name string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i+1]
		}
	}
	return nil
}

// yamlText returns a value, which can also have a short form or a name.
func yamlText(node *yaml.Node) string {
	switch {
	case node == nil:
		return ""
	case node.Kind == yaml.ScalarNode:
		return strings.TrimSpace(node.Value)
	case node.Kind == yaml.MappingNode:
		for _, name := range []string{"value", "name"} {
			if text := yamlText(yamlField(node, name)); text != "" {
				return text
			}
		}
	}
	return ""
}

func yamlNames(node *yaml.Node) []string {
	if node == nil {
		return nil
	}
	nodes := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		nodes = node.Content
	}
	var names []string
	for _, n := range nodes {
		// "Doe, Jane", or an organization
		if name, _, _ := strings.Cut(yamlText(n), ","); name != "" {
			names = append(names, name)
		}
	}
	return names
}
