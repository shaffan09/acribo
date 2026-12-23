package tests

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"looz.ws/typstify/typst/mathtree"
)

// formulas are valid in Typst, and use all kinds of nodes.
var formulas = strings.Split(strings.TrimSpace(`
x''_1^2
a/b/c
-x/2
f(x)/2
x^2(y)
x^f(y)
x_(a)(b)
sin(x)/2
1.5x
2^10
|x|
x^a!
a!/2
(a)(b)/2
x^-1
x^->
a_b_c
a^b^c
a^b_c^d
arrow.r.long/2
x_1/2
[a, b)
[0,1]
{a}
sqrt(x)^2
f(x)^2
alpha(x)
alpha (x)
x_alpha(y)
x^(a+b)'
"if" x/2
a\_b
√x
√(x+1)
∑_i
x^(1)/2
((a))/2
(a)/(b)
x/(a)(b)
x_1(y)/2
|a|/2
[a]/2
a/|b|
f'(x)
f'(x)/2
f_1(x)/2
a<=b
a:=b
f(x,y)
a\ b
a/b'
root(3,x)
x~y
a^sqrt(x)y
a--b
||a||
lr((a/2])
~~>
x^#2
1/2x
1/2(x)
x (y)/2
2(y)/2
pi(y)/2
a^2 /b
(a
a)
mat(1,2;3,4)
mat(delim:"[",1,2)
mat(1,2;)
vec(a,,b)
f(a;b)
hat(x)y
sin x
sum_(i=0)^n
a^((b))
a^()
()/2
x^b'
a'^b'
a.b
a_1.5
a_1x
x!^2
2!/3
a ! b
a,b;c
a&b
bb(R)^n
a ""^2
\(a
a\/b
sqrt("")
mat("",1;2,"")
attach(a/b, t: 2)
lr(|a\,b|)
sqrt(a\,b)
f(a : b)
sqrt(a : b)
x_(i,j)
2x
a . b
"if"x
bb(R)(x)
sin^2(x)
x_1'^2
[|a|]
<a|b>
chevron.l a chevron.r
abs(x)/2
abs(x)^2
floor(x)
floor.l x floor.r
x^2!
"a"/2
"a"(x)/2
∑(x)/2
√x^2
√x/2
√f(x)
+(x)/2
f(x)(y)/2
f (x)^2
limits(sum)_i
overbrace(a+b, n)
binom(n, k)
cases(a &"if" b, c)
x_"max"
x_"a"(b)
x^#[a]b
op("foo")_i
op("foo", limits: #true)_i
a^2^3_4
quad x
dif x
\{ a \}
frac(a, b)^2
f(x))
2/x^2(y)
arrow(x)
arrow (x)
dot.double(x)
x^*
a/(*b)
x_+(y)
f[x]/2
lr(x|)_0
(x)!/2
f/(x)/2
a/b(x)
sqrt((a,b))
sqrt([a,b))
f(..x)
f([)
a ,b
#"a"^2
a#h(1em)b
a-1
1 2/3
1/2 3/4
a^2 3
mat(delim: #none, a, b; c, d)
vec(1, 2, delim: "[")
lr(\]0, 1\[)
lr({ x | y })
underbrace(1 + 2 + dots + n, "sum of" n)
integral_0^oo e^(-x^2) dif x = sqrt(pi)/2
forall x in RR: x^2 >= 0
lim_(x -> 0) sin(x)/x = 1
cases(x "if" x > 0, -x "otherwise")
a &= b + c \ &= d
nabla times bold(E) = -(partial bold(B))/(partial t)
|psi chevron.r = sum_n c_n |n chevron.r
a = b /* note */ + c
class("relation", x) y
√2/2 + ∛x
𝑥/2
\u{41}x
`), "\n")

func parse(t *testing.T, src string) *mathtree.Row {
	t.Helper()
	row, err := mathtree.Parse(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return row
}

func TestStable(t *testing.T) {
	for _, src := range formulas {
		written := parse(t, src).String()
		if again := parse(t, written).String(); again != written {
			t.Errorf("%s: %q is written as %q", src, written, again)
		}
		if clone := parse(t, src).Clone().String(); clone != written {
			t.Errorf("%s: the clone is written as %q", src, clone)
		}
	}
}

func TestReadable(t *testing.T) {
	for _, src := range []string{
		"a/b", "x^2", "x_1^2", "f(x)/2", "sum_(i=0)^n i", "sqrt(x + 1)", "mat(1, 2; 3, 4)", "alpha + beta", "1/2 (x + 1)",
		`cases(x &"if" x > 0, y &"else")`, "a &= b \\ &= c", "x^2/2", "e^(-x)", "(a + b)/2", "f'(x)", "10/2", "vec(delim: \"[\", 1, 2)",
	} {
		if got := parse(t, src).String(); got != src {
			t.Errorf("%s is written as %s", src, got)
		}
	}
}

func TestSyntaxErrors(t *testing.T) {
	for _, src := range []string{
		"x^", "/2", "a/", `"a`, "sqrt(x", "sqrt(x/)", "a_", "#", "foo(", "#f(", "/* a", "#let x = 1", "^2", "√", "sqrt([a)",
		strings.Repeat("(", 5000),
	} {
		if row, err := mathtree.Parse(src); err == nil {
			t.Errorf("%.20s: got %.20s", src, row)
		}
	}
}

// TestMeaning checks with Typst that written formulas are the same as the original ones.
func TestMeaning(t *testing.T) {
	if exec.Command("typst", "eval", "1").Run() != nil {
		t.Skip("typst with the eval command is not installed")
	}
	var pairs [][2]string
	for _, src := range formulas {
		pairs = append(pairs, [2]string{src, parse(t, src).String()})
	}
	// Edited formulas have to be valid too.
	random := rand.New(rand.NewPCG(3, 4))
	for range 600 {
		written := editRandomly(t, random)
		pairs = append(pairs, [2]string{written, written})
	}

	dir := t.TempDir()
	data, err := json.Marshal(pairs)
	if err != nil {
		t.Fatal(err)
	}
	// Spaces are ignored, and √ is written as a function.
	const program = `
#let meaning(s) = repr(eval(s, mode: "math")).replace(regex("\s"), "").replace("[],", "").replace(regex(",\)"), ")").replace("index:none,", "")
#metadata(json("pairs.json").map(p => (meaning(p.at(0)), meaning(p.at(1))))) <result>
`
	for name, content := range map[string][]byte{"pairs.json": data, "main.typ": []byte(program)} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("typst", "eval", "query(<result>).first().value", "--in", "main.typ")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if exit, ok := err.(*exec.ExitError); ok {
			stderr = string(exit.Stderr)
		}
		t.Fatalf("typst: %v\n%s", err, stderr)
	}
	var results [][2]string
	if err := json.Unmarshal(out, &results); err != nil {
		t.Fatal(err)
	}
	for i, result := range results {
		if result[0] != result[1] {
			t.Errorf("%s is written as %s\n  %s\n  %s", pairs[i][0], pairs[i][1], result[0], result[1])
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, src := range formulas {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		row, err := mathtree.Parse(src)
		if err != nil {
			return
		}
		written := row.String()
		again, err := mathtree.Parse(written)
		if err != nil {
			t.Fatalf("%q is written as %q: %v", src, written, err)
		}
		if got := again.String(); got != written {
			t.Fatalf("%q is written as %q, and then as %q", src, written, got)
		}
	})
}
