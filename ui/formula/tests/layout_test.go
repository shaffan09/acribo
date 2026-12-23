package tests

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/op"
	"gioui.org/op/paint"
	"github.com/oligo/gioview/theme"

	"looz.ws/typstify/fonts"
	"looz.ws/typstify/typst/mathtree"
	"looz.ws/typstify/ui/formula"
)

var gallery = []string{
	"x^2 + y_1^2 = z", "a/b + (x+1)/(y-2)", "sum_(i=0)^n i = (n(n+1))/2", "integral_0^oo e^(-x^2) dif x = sqrt(pi)/2",
	"root(3, x+1/2) sqrt((a/b)/2)", "mat(1, 2; 3, 4) vec(a, b, c)", `f(x) = cases(x^2 &"if" x > 0, 0 &"otherwise")`,
	"((a/b)/c) [x/2] {y/z} abs(x/y) norm(v) floor(x/2)", "hat(x) + arrow(v) + dot(a) + dot.double(b) + tilde(n) + macron(z)",
	"underbrace(1+2+dots+n, \"sum\") overbrace(a+b, n) overline(x+y)", "lim_(x->0) sin(x)/x = 1", "bb(R) cal(L) frak(g) bold(E) upright(d)",
	"a &= b + c \\ &= d - e", "alpha beta gamma Gamma Delta partial nabla", "x''_i^2 f'(x)", "binom(n, k) = n!/(k!(n-k)!)",
	"mat(delim: \"[\", a, b; c, d)", "x in RR, y subset.eq ZZ", "foo(x) + #bar", "()/() + sqrt(\"\") + x^()", "product_(k=1)^oo union.big_i A_i", "cancel(x+y) (x^2)^3 (1/2)^n",
}

func newTheme() *theme.Theme { return theme.NewTheme("", fonts.Embedded, false) }

func layoutFormula(t *testing.T, th *theme.Theme, src string, style formula.Style) (*mathtree.Row, *formula.Layout) {
	t.Helper()
	row, err := mathtree.Parse(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	var f formula.Fonts
	return row, f.Layout(th.Shaper, row, style)
}

// visit calls f for every position of the caret.
func visit(row *mathtree.Row, f func(row *mathtree.Row, pos int)) {
	for pos := range len(row.Nodes) + 1 {
		f(row, pos)
	}
	for _, n := range row.Nodes {
		for _, slot := range n.Slots {
			if slot != nil {
				visit(slot, f)
			}
		}
	}
}

func TestCaretPositions(t *testing.T) {
	th := newTheme()
	for _, display := range []bool{true, false} {
		for _, src := range gallery {
			row, l := layoutFormula(t, th, src, formula.Style{Size: 20, Display: display, Editing: true})
			size := l.Size()
			visit(row, func(r *mathtree.Row, pos int) {
				line, x, ok := l.CaretAt(r, pos)
				if !ok {
					t.Errorf("%s: no caret at %d of %q", src, pos, r)
					return
				}
				if x < 0 || int(x) > size.X || line.Y < 0 || int(line.Y) > size.Y {
					t.Errorf("%s: the caret at %d of %q is outside: %v, %v", src, pos, r, x, line.Y)
				}
				// A click at the caret finds a position at the same place.
				hitRow, hitPos := l.Hit(f32.Pt(x, line.Y-1))
				if _, hitX, _ := l.CaretAt(hitRow, hitPos); hitX < x-3 || hitX > x+3 {
					t.Errorf("%s: the click at %d of %q moves from %v to %v", src, pos, r, x, hitX)
				}
			})
		}
	}
}

func TestVertical(t *testing.T) {
	row, l := layoutFormula(t, newTheme(), `a+b \ c+d`, formula.Style{Size: 20, Display: true})
	if pos, ok := l.Vertical(row, 1, true); !ok || pos != 5 {
		t.Errorf("got %d, %v below the first line", pos, ok)
	}
	if pos, ok := l.Vertical(row, 5, false); !ok || pos != 1 {
		t.Errorf("got %d, %v above the second line", pos, ok)
	}
	if _, ok := l.Vertical(row, 1, false); ok {
		t.Error("there is no line above the first one")
	}
}

// TestGallery saves a picture if TYPSTIFY_SCREENSHOTS is the path of a directory.
func TestGallery(t *testing.T) {
	dir := os.Getenv("TYPSTIFY_SCREENSHOTS")
	if dir == "" {
		t.Skip("no directory for screenshots")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	th := newTheme()
	var ops op.Ops
	paint.Fill(&ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	colors := formula.Colors{
		Text: color.NRGBA{A: 255}, Muted: color.NRGBA{A: 120}, Accent: color.NRGBA{R: 0x6A, G: 0x3D, B: 0xE8, A: 160}, Fill: color.NRGBA{R: 0x6A, G: 0x3D, B: 0xE8, A: 24},
	}
	size := image.Pt(1400, 1300)
	for i, src := range gallery {
		_, l := layoutFormula(t, th, src, formula.Style{Size: 36, Display: i%4 < 2 || i > 11, Editing: true})
		stack := op.Offset(image.Pt(20+(i%2)*700, 10+(i/2)*116)).Push(&ops)
		l.Paint(&ops, th.Shaper, colors)
		stack.Pop()
	}

	w, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("no GPU: %v", err)
	}
	defer w.Release()
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(dir, "gallery.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, img); err != nil {
		t.Fatal(err)
	}
}
