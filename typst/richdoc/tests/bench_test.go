package tests

import (
	"strings"
	"testing"

	"looz.ws/typstify/typst/richdoc"
)

// BenchmarkType types into the middle of a document with about 300 pages.
func BenchmarkType(b *testing.B) {
	d := richdoc.New([]rune(strings.Repeat(sample+"\n\n"+strings.Repeat("Some *longer* text with words. ", 40)+"\n\n", 600)))
	at := d.Offset(d.PosAt(len(d.Src) / 2))
	b.ReportMetric(float64(len(d.Src)), "runes")
	for _, char := range []string{"x", "#"} {
		b.Run(char, func(b *testing.B) {
			for b.Loop() {
				if _, ok := d.Type(at, at, char, 0, ""); !ok {
					b.Fatal("not possible")
				}
			}
		})
	}
}
