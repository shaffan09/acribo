// Command gen writes the table of all symbols known by the installed Typst compiler, one
// per line with its name and its character. Run it with go generate.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const query = `dictionary(sym).pairs().filter(p => type(p.at(1)) == symbol).map(p => (p.at(0), repr(p.at(1))))`

var (
	variantRE = regexp.MustCompile(`\(\s*"([^"]*)",\s*"([^"]*)"\s*\)`)
	defaultRE = regexp.MustCompile(`^symbol\(\s*"([^"]*)"`)
	escapeRE  = regexp.MustCompile(`\\u\{([0-9a-fA-F]+)\}`)
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: gen <output>")
	}
	out, err := exec.Command("typst", "eval", query).Output()
	if err != nil {
		log.Fatal("typst eval: ", err)
	}
	var symbols [][2]string
	if err := json.Unmarshal(out, &symbols); err != nil {
		log.Fatal(err)
	}

	var lines []string
	for _, symbol := range symbols {
		name, repr := symbol[0], symbol[1]
		variants := variantRE.FindAllStringSubmatch(repr, -1)
		if m := defaultRE.FindStringSubmatch(repr); m != nil {
			lines = append(lines, line(name, m[1]))
		} else if len(variants) > 0 {
			// The name without modifiers is the first variant.
			lines = append(lines, line(name, variants[0][2]))
		}
		for _, variant := range variants {
			lines = append(lines, line(name+"."+variant[1], variant[2]))
		}
	}
	lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" })
	if err := os.WriteFile(os.Args[1], []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		log.Fatal(err)
	}
}

func line(name, char string) string {
	char = escapeRE.ReplaceAllStringFunc(char, func(escape string) string {
		code, err := strconv.ParseUint(escapeRE.FindStringSubmatch(escape)[1], 16, 32)
		if err != nil {
			log.Fatal(err)
		}
		return string(rune(code))
	})
	char = strings.ReplaceAll(char, `\\`, `\`)
	if strings.TrimSpace(char) == "" {
		return "" // spaces are not symbols to choose from
	}
	return fmt.Sprintf("%s %s", name, char)
}
