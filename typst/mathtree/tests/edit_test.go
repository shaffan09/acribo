package tests

import (
	"math/rand/v2"
	"testing"

	"looz.ws/typstify/typst/mathtree"
)

// press edits a formula. Special keys are written as ← → ↑ ↓ ⇥ ⌫ ⌦ ↶ and ⏎.
func press(e *mathtree.Editor, keys string) {
	for _, r := range keys {
		switch r {
		case '←':
			e.Move(mathtree.Left, false)
		case '→':
			e.Move(mathtree.Right, false)
		case '⇠':
			e.Move(mathtree.Left, true)
		case '↑':
			e.Move(mathtree.Up, false)
		case '↓':
			e.Move(mathtree.Down, false)
		case '⇥':
			e.Move(mathtree.NextSlot, false)
		case '⌫':
			e.Backspace()
		case '⌦':
			e.Delete()
		case '↶':
			e.Undo()
		case '⏎':
			e.Type("\n")
		default:
			e.Type(string(r))
		}
	}
}

func TestTyping(t *testing.T) {
	for _, tc := range []struct{ start, keys, want string }{
		{"", "x+1", "x+1"},
		{"", "alpha ", "alpha"},
		{"", "alpha +beta ", "alpha+beta"},
		{"", "2pi r", "2pi r"},
		{"", "xin R", "x in R"},
		{"", "sin x", "sin x"},
		{"", "sin(x)", "sin(x)"},
		{"", "sqrt x+1", "sqrt(x+1)"},
		{"", "sqrt(x+1", "sqrt(x+1)"},
		{"", "x/2→+1", "x/2+1"},
		{"", "a+b/2", "a+b/2"},
		{"", "(a+b)/2", "(a+b)/2"},
		{"", "f(x)/2", "f(x)/2"},
		{"", "12/5", "12/5"},
		{"", "1.5/2", "1.5/2"},
		{"", "/a⇥b", "a/b"},
		{"", "x^2 +1", "x^2+1"},
		{"", "x_1 ^2", "x_1^2"},
		{"", "x^2↓", "x^2"},
		{"", "x_1→^2→y", "x_1^2 y"},
		{"", "e^-x /2", "e^(-x)/2"},
		{"", "sum _i=0 ^n i", "sum_(i=0)^n i"},
		{"", "f'(x)", "f'(x)"},
		{"", "x''⌫", "x'"},
		{"", "a<=b", "a<=b"},
		{"", "a->b", "a->b"},
		{"", "a-->b", "a-->b"},
		{"", "x!=y", "x!=y"},
		{"", `x"if"y`, `x "if" y`},
		{"", `"max value`, `"max value"`},
		{"", `x""y`, "x y"},
		{"", "pi/2", "pi/2"},
		{"", "mat 1⇥2⇥3⇥4", "mat(1, 2; 3, 4)"},
		{"", "vec a⇥b⏎c", "vec(a, b, c)"},
		{"", "cases 1⇥2", "cases(1, 2)"},
		{"", "a&=b⏎&=c", `a&=b \ &=c`},
		{"", "root 3⇥x", "root(3, x)"},
		{"", "hat x→+1", "hat(x)+1"},
		{"", "arrow b", "arrow b"},
		{"", "arrow(b", "arrow(b)"},
		{"", "bb R", "bb(R)"},
		{"", "abs x", "abs(x)"},
		{"", "arrow.r.long x", "arrow.r.long x"},
		{"", "[0,1]", "[0,1]"},
		{"", "a_i,j", "a_(i,j)"},
		{"", "x^2↶", "x^()"},
		{"", "abc↶↶", "a"},
		{"a/b", "⌫", "a/b"},
		{"a/b", "⌫⌫", "a/()"},
		{"a/b", "⌫⌫⌫", "a"},
		{"a/b", "⌫←⌫", "a b"},
		{"(a+b)", "⌫⌫", "(a+)"},
		{"sqrt(x)", "⌫⌫⌫", ""},
		{"x^2", "⌫⌫⌫", "x"},
		{"x^2", "⌫⌫⌫⌫", ""},
		{`"ab"`, "⌫", `"a"`},
		{`"ab"`, "⌫c", `"ac"`},
		{"x+1", "⇠⇠⌫", "x"},
		{"x+1", "⇠⇠⇠/2", "(x+1)/2"},
		{"x+1", "⇠⇠⇠(", "(x+1)"},
		{"x+1", "⇠⇠⇠y", "y"},
		{"a+1/2", "←←⇠⇠", "a+1/2"},
		{"mat(1, 2; 3, 4)", "←⌫⌫", "mat(1, 2; 3, \"\")"},
		{"a b", "←←⌦", "b"},
	} {
		e := mathtree.NewEditor(parse(t, tc.start))
		press(e, tc.keys)
		if got := e.Root().String(); got != tc.want {
			t.Errorf("%q with %q: got %q, want %q", tc.start, tc.keys, got, tc.want)
		}
	}
}

func TestGrid(t *testing.T) {
	e := mathtree.NewEditor(parse(t, "mat(1, 2; 3, 4)"))
	if e.AddRow() || e.AddColumn() {
		t.Fatal("the caret is not in the matrix")
	}
	press(e, "←")
	for _, step := range []struct {
		edit func() bool
		want string
	}{
		{e.AddColumn, `mat(1, 2, ""; 3, 4, "")`},
		{e.AddRow, `mat(1, 2, ""; 3, 4, ""; "", "", "")`},
		{e.DeleteRow, `mat(1, 2, ""; 3, 4, "")`},
		{e.DeleteColumn, "mat(1, 2; 3, 4)"},
		{e.DeleteColumn, "mat(1; 3)"},
		{e.DeleteRow, "mat(1)"},
		{e.Undo, "mat(1; 3)"},
	} {
		if !step.edit() || e.Root().String() != step.want {
			t.Fatalf("got %q, want %q", e.Root(), step.want)
		}
	}
	if e.Redo(); e.DeleteRow() || e.DeleteColumn() {
		t.Fatal("the last cell is deleted")
	}
}

var (
	randomKeys  = []rune(`ab12xπ+-*=<>!.,;:|/^_'"()[]{}&\  ←→⇠⇠↑↓⇥⌫⌫⌦⏎`)
	randomWords = []string{"sqrt ", "mat ", "sum ", "root ", "hat ", "alpha ", "abs ", "cases ", "underbrace ", "binom ", "in "}
)

// editRandomly presses some keys in a formula, and checks that it always has a valid syntax
// and that every edit can be undone.
func editRandomly(t *testing.T, random *rand.Rand) string {
	t.Helper()
	start := formulas[random.IntN(len(formulas))]
	e := mathtree.NewEditor(parse(t, start))
	original := e.Root().String()
	typed, written := "", original
	for range 30 {
		next := string(randomKeys[random.IntN(len(randomKeys))])
		if random.IntN(6) == 0 {
			next = randomWords[random.IntN(len(randomWords))]
		}
		typed += next
		press(e, next)
		written = e.Root().String()
		if _, err := mathtree.Parse(written); err != nil {
			t.Fatalf("%q with %q: %q is invalid: %v", start, typed, written, err)
		}
		e.SelectedSource()
	}
	for e.Undo() {
	}
	if got := e.Root().String(); got != original {
		t.Fatalf("%q with %q: got %q after undoing everything", start, typed, got)
	}
	return written
}

func TestRandomKeys(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 1500 {
		editRandomly(t, random)
	}
}
