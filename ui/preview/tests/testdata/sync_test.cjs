// Tests of the text matching in sync.js. It is run by TestSyncScript.
const assert = require("node:assert");
const fs = require("node:fs");
const path = require("node:path");

const mod = { exports: {} };
new Function("module", fs.readFileSync(path.join(__dirname, "..", "..", "sync.js"), "utf8"))(mod);
const { toLetters, caretTarget, findCandidates, isLiteral, glyphChars } = mod.exports;

// match returns the rendered text with | at the found position. The caret in source is |.
function match(source, text) {
  const [before, after] = source.split("|");
  const target = caretTarget(before, after);
  if (!target) return undefined;
  const chars = Array.from(text);
  const rendered = toLetters(chars);
  const { positions } = findCandidates(target, rendered.letters);
  if (positions.length !== 1) return positions.length;
  const at = rendered.index[positions[0]] + (target.atEnd ? 1 : 0);
  return chars.slice(0, at).join("") + "|" + chars.slice(at).join("");
}

const cases = [
  ["repeated words", "the cat and th|e dog and the cow", "the cat and the dog and the cow", "the cat and th|e dog and the cow"],
  ["end of word", "one two| three", "one two three", "one two| three"],
  ["markup", "a *bo|ld* and _it_ text", "a bold and it text", "a bo|ld and it text"],
  ["smart quotes", '"actually" it\'s -- lo|st', "“actually” it’s – lost", "“actually” it’s – lo|st"],
  ["hyphenation", "an extraordinary reg|ion", "an extraordi-nary region", "an extraordi-nary reg|ion"],
  ["ligature character", "an effic|ient one", "an eﬃcient one", "an eﬃc|ient one"],
  ["non-ASCII", "café naïve rés|umé 你好", "café naïve résumé 你好", "café naïve rés|umé 你好"],
  ["CJK", "你好世|界", "你好世界", "你好世|界"],
  ["math", "$x^2 + y|$", "𝑥2 + 𝑦", "𝑥2 + 𝑦|"],
  ["partial word is not matched", "reg|ion", "regular", 0],
  ["not rendered", "#pagebr|eak()", "some text", 0],
];
for (const [name, source, text, want] of cases) assert.strictEqual(match(source, text), want, name);
assert.strictEqual(match("one\n\n|\n\ntwo", "one two"), undefined, "empty line");

assert.ok(isLiteral('#text("some ', 'words")'));
assert.ok(isLiteral("see https://exa", "mple.com"));
assert.ok(!isLiteral('"quoted" and ', "text"));
assert.ok(!isLiteral("#set te", "xt(size: 1pt)"));

// Glyphs are named by their character, ligatures are upper case and unknown.
const known = (g) => (g === g.toUpperCase() && g !== g.toLowerCase() ? undefined : g);
const starts = (glyphs, text) => glyphChars(glyphs, Array.from(text), known);
assert.deepStrictEqual(starts([..."abc"], "abc"), [0, 1, 2]);
assert.deepStrictEqual(starts(["e", "FFI", "c"], "effic"), [0, 1, 4]);
assert.deepStrictEqual(starts(["FL", "a", "FI", "x"], "flafix"), [0, 2, 3, 5]);
assert.deepStrictEqual(starts(["E", "x"], "e\u0301x"), [0, 2]);
assert.strictEqual(starts(["A"], "too many characters").length, 1);
