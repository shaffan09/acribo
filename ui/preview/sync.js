// This script is injected into the preview page served by tinymist. It makes the
// synchronization between the preview and the source editor exact to a character:
//
//  - A click moves the caret of the editor. Links are followed only if Cmd or Ctrl
//    is held.
//  - A caret change in the editor is highlighted at the glyph of the caret. Tinymist
//    only reports the start of the text node, which can be a whole paragraph.
//
// Every shaped text in the page is a `.typst-text` group, which contains a `use`
// element for each glyph and a `.tsel` element with its text.
(function (root) {
  "use strict";

  // ---------------------------------------------------------------------------
  // Text matching. These functions do not depend on the DOM.

  // letters returns comparable letters and digits of a character. Everything else is
  // dropped, as markup, quotes, dashes, spaces and hyphens differ between the source
  // and the rendered text.
  function letters(ch) {
    let out = letterCache.get(ch);
    if (!out) {
      out = Array.from(ch.normalize("NFKC").toLowerCase()).filter((c) => /[\p{L}\p{N}\p{M}]/u.test(c));
      letterCache.set(ch, out);
    }
    return out;
  }
  const letterCache = new Map();

  // toLetters maps text to its letters, with the index of the character in chars of
  // each letter.
  function toLetters(chars) {
    const out = { letters: [], index: [] };
    chars.forEach((ch, i) => {
      for (const l of letters(ch)) {
        out.letters.push(l);
        out.index.push(i);
      }
    });
    return out;
  }

  // caretTarget selects the letter which represents the caret between before and after.
  // It returns undefined if the caret does not touch any word.
  function caretTarget(before, after) {
    const chars = Array.from(before).concat(Array.from(after));
    const caret = Array.from(before).length;
    const src = toLetters(chars);

    let at = src.index.findIndex((i) => i >= caret);
    let atEnd = false;
    if (at < 0 || src.index[at] !== caret) {
      // Not in front of a letter, so use the end of the previous one, if it is close.
      const prev = (at < 0 ? src.letters.length : at) - 1;
      const gapPrev = prev < 0 ? Infinity : caret - 1 - src.index[prev];
      const gapNext = at < 0 ? Infinity : src.index[at] - caret;
      const gap = chars.slice(...(gapPrev <= gapNext ? [caret - gapPrev, caret] : [caret, caret + gapNext]));
      if (Math.min(gapPrev, gapNext) > 3 || gap.includes("\n")) {
        return undefined;
      }
      if (gapPrev <= gapNext) {
        at = prev;
        atEnd = true;
      }
    }

    // The word of the letter has to be matched completely.
    let from = at;
    let to = at + 1;
    while (from > 0 && src.index[from] - src.index[from - 1] <= 1) from--;
    while (to < src.letters.length && src.index[to] - src.index[to - 1] <= 1) to++;

    return { letters: src.letters, at, atEnd, from, to };
  }

  // findCandidates returns the best matching positions of target in the letters of the
  // rendered text. Text around the caret tells repeated words apart.
  function findCandidates(target, rendered) {
    const src = target.letters;
    const need = { back: target.at - target.from, fwd: target.to - target.at };
    let best = [];
    let score = 0;
    for (let i = 0; i < rendered.length; i++) {
      if (rendered[i] !== src[target.at]) continue;
      let back = 0;
      while (back < target.at && back < i && src[target.at - back - 1] === rendered[i - back - 1]) back++;
      if (back < need.back) continue;
      let fwd = 1;
      while (target.at + fwd < src.length && i + fwd < rendered.length && src[target.at + fwd] === rendered[i + fwd]) fwd++;
      if (fwd < need.fwd) continue;

      if (back + fwd > score) {
        score = back + fwd;
        best = [];
      }
      if (back + fwd === score) best.push(i);
    }
    return { positions: best, context: score - (target.to - target.from) };
  }

  // isLiteral reports whether the caret is in a string or an URL. They are rendered,
  // but tinymist does not report a position for them.
  function isLiteral(before, after) {
    const head = before.slice(before.lastIndexOf("\n") + 1);
    const tail = after.split("\n", 1)[0];
    const quotes = (head.match(/(?<!\\)"/g) || []).length;
    if (quotes % 2 === 1 && tail.includes('"')) return true;
    return /https?:\/\/\S*$/.test(head) || (/^https?:\/\//.test(tail) && !/\S$/.test(head));
  }

  // glyphChars returns the index of the first character of each glyph. A glyph can stand
  // for multiple characters (ligatures), which is not marked in the page. So known, which
  // returns the character of a glyph if it has been seen elsewhere, is used to align them.
  function glyphChars(glyphs, chars, known) {
    const n = glyphs.length;
    const m = chars.length;
    if (n === m) return glyphs.map((_, i) => i);

    const maxLen = 4;
    // cost[i][j] is the lowest cost to assign the first j characters to i glyphs.
    const cost = Array.from({ length: n + 1 }, () => new Array(m + 1).fill(Infinity));
    const step = Array.from({ length: n + 1 }, () => new Array(m + 1).fill(0));
    cost[0][0] = 0;
    for (let i = 0; i < n; i++) {
      const char = known(glyphs[i]);
      for (let j = 0; j <= m; j++) {
        if (cost[i][j] === Infinity) continue;
        for (let len = 0; len <= maxLen && j + len <= m; len++) {
          let c;
          if (len === 0) {
            c = 3;
          } else {
            // Combining characters belong to the glyph of their base.
            const marks = chars.slice(j + 1, j + len).filter((x) => /[\p{M}\u200c\u200d]/u.test(x)).length;
            const extra = len - 1 - marks;
            if (char !== undefined) c = (chars[j] === char ? 0 : 2) + extra * 2;
            else c = 0.5 + (extra > 0 ? (/[fijlt]/.test(chars[j]) ? 0.1 : 1) + extra * 0.1 : 0);
          }
          if (cost[i][j] + c < cost[i + 1][j + len]) {
            cost[i + 1][j + len] = cost[i][j] + c;
            step[i + 1][j + len] = len;
          }
        }
      }
    }

    const starts = new Array(n);
    if (cost[n][m] === Infinity) {
      return starts.fill(0).map((_, i) => Math.floor((i * m) / n));
    }
    for (let i = n, j = m; i > 0; i--) {
      j -= step[i][j];
      starts[i - 1] = Math.min(j, m - 1);
    }
    return starts;
  }

  if (typeof module !== "undefined" && module.exports) {
    module.exports = { letters, toLetters, caretTarget, findCandidates, isLiteral, glyphChars };
    return;
  }

  // ---------------------------------------------------------------------------
  // Page integration.

  if (root.__typstifySync) return;
  const sync = (root.__typstifySync = {});

  let container; // #typst-container, tinymist stores its state in this element.
  let app; // #typst-app, root of the rendered document.

  function post(message) {
    try {
      root.callback.typstifySync(JSON.stringify(message));
    } catch (e) {
      console.warn("typstify: cannot reach the editor", e);
    }
  }

  // Characters of the glyphs seen in texts without ligatures, by the id of the glyph.
  const glyphNames = new Map();
  const learned = new WeakSet();

  function glyphsOf(elem) {
    return Array.from(elem.children).filter((e) => e.tagName === "use");
  }

  function glyphId(use) {
    return use.getAttribute("href") || use.getAttribute("xlink:href");
  }

  function learnGlyphs() {
    for (const elem of app.querySelectorAll(".typst-text")) {
      if (learned.has(elem)) continue;
      learned.add(elem);
      const { chars } = textOf(elem);
      const uses = glyphsOf(elem);
      if (uses.length !== chars.length) continue;
      uses.forEach((use, i) => {
        const id = glyphId(use);
        if (!glyphNames.has(id)) glyphNames.set(id, chars[i]);
      });
    }
  }

  // textOf returns the characters and letters of a text. Documents can have thousands of
  // them, so they are cached as long as the content, identified by data-tid, is the same.
  const texts = new WeakMap();
  function textOf(elem) {
    const id = elem.getAttribute("data-tid");
    let text = texts.get(elem);
    if (!text || text.id !== id || id === null) {
      const chars = Array.from(elem.querySelector(".tsel")?.textContent || "");
      text = { id, chars, ...toLetters(chars) };
      texts.set(elem, text);
    }
    return text;
  }

  // Run is a shaped text. Its coordinates are font units, with the y axis pointing up.
  class Run {
    constructor(elem) {
      this.elem = elem;
      this.page = elem.closest("g.typst-page");
      this.text = textOf(elem);
      this.chars = this.text.chars;
    }

    get matrix() {
      return (this._matrix ??= this.elem.getScreenCTM());
    }

    measure() {
      if (this.xs) return this;
      const uses = glyphsOf(this.elem);
      const box = this.elem.querySelector("foreignObject");
      const scale = 16; // see render_text_semantics_inner of typst.ts.
      this.em = (Number.parseFloat(box?.getAttribute("height")) || 0) * scale;
      this.width = (Number.parseFloat(box?.getAttribute("width")) || 0) * scale;

      if (uses.length !== this.chars.length) learnGlyphs();
      const starts = glyphChars(uses.map(glyphId), this.chars, (id) => glyphNames.get(id));
      // xs is the position of each character. Ligatures are divided evenly.
      this.xs = new Array(this.chars.length + 1).fill(undefined);
      uses.forEach((u, i) => (this.xs[starts[i]] ??= Number.parseFloat(u.getAttribute("x")) || 0));
      this.xs[0] ??= 0;
      this.xs[this.chars.length] = this.width;
      // glyphStart is the first character of the glyph of each character.
      this.glyphStart = [];
      for (let i = 0; i < this.chars.length; i++) {
        if (this.xs[i] !== undefined) {
          this.glyphStart[i] = i;
          continue;
        }
        const first = this.glyphStart[i - 1];
        let next = i + 1;
        while (this.xs[next] === undefined) next++;
        for (let k = i; k < next; k++) {
          this.glyphStart[k] = first;
          this.xs[k] = this.xs[first] + ((this.xs[next] - this.xs[first]) * (k - first)) / (next - first);
        }
        i = next - 1;
      }
      return this;
    }

    toScreen(x, y) {
      return new DOMPoint(x, y).matrixTransform(this.matrix);
    }

    toPage(x, y) {
      return this.toScreen(x, y).matrixTransform(this.page.getScreenCTM().inverse());
    }
  }

  function runsOf(elem) {
    return Array.from(elem.querySelectorAll(".typst-text"), (e) => new Run(e)).filter((r) => r.page && r.chars.length > 0);
  }

  function pageNumber(page) {
    return Number.parseInt(page.getAttribute("data-page-number")) + 1;
  }

  function linksOf(page) {
    return Array.from(page.querySelectorAll("a"), (elem) => ({ elem, rect: elem.getBoundingClientRect() }));
  }

  function linkAt(links, x, y) {
    return links.find(({ rect }) => rect.left <= x && x <= rect.right && rect.top <= y && y <= rect.bottom)?.elem;
  }

  // Tinymist only finds a glyph above of its base line, so aim at the lower part of it.
  // The left side is used, as the end of a text node is resolved to its start.
  function aim(run, char) {
    run.measure();
    const first = run.glyphStart[char];
    let next = first + 1;
    while (next < run.chars.length && run.glyphStart[next] === first) next++;
    return [run.xs[first] + (run.xs[next] - run.xs[first]) * 0.25, run.em * 0.25];
  }

  function aimScreen(run, char) {
    return run.toScreen(...aim(run, char));
  }

  function inLink(run, char, links) {
    const p = aimScreen(run, char);
    return linkAt(links, p.x, p.y);
  }

  // hitTest finds the character at a point of the screen, or the closest one in the
  // line of the point.
  function hitTest(page, x, y) {
    let best;
    let bestDistance = Infinity;
    for (const run of runsOf(page)) {
      if (!run.matrix || run.measure().em === 0) continue;
      const p = new DOMPoint(x, y).matrixTransform(run.matrix.inverse());
      const dx = Math.max(-p.x, p.x - run.width, 0) / run.em;
      const dy = Math.max(-0.3 * run.em - p.y, p.y - 0.95 * run.em, 0) / run.em;
      if (dy > 0.6) continue;
      const distance = dx + dy * 4;
      if (distance < bestDistance) {
        bestDistance = distance;
        best = { run, x: p.x, dx, dy };
      }
    }
    if (!best) return undefined;

    const { run } = best;
    let char = 0;
    while (char + 1 < run.chars.length && run.xs[char + 1] <= best.x) char++;
    const after = best.x > (run.xs[char] + run.xs[char + 1]) / 2;
    return { run, char, after, inside: best.dx === 0 && best.dy === 0 };
  }

  function sendPoint(page, x, y) {
    sendPagePoint(pageNumber(page), x, y);
  }

  function sendPagePoint(page, x, y) {
    const point = { page_no: page, x, y };
    container.typstWebsocket?.send(`src-point ${JSON.stringify(point)}`);
  }

  let clicks = 0;
  let unresolved; // called if tinymist does not find the source of the last click.

  // The editor calls it if there is no response for a click.
  sync.unresolved = function (id) {
    if (id === clicks && unresolved) {
      const retry = unresolved;
      unresolved = undefined;
      retry();
    }
  };

  function sendChar(run, char, after) {
    // Offset of the caret to the start of the glyph, which is reported by tinymist.
    post({ type: "click", id: ++clicks, shift: char - run.glyphStart[char] + (after ? 1 : 0) });
    const p = run.toPage(...aim(run, char));
    sendPoint(run.page, p.x, p.y);
  }

  function parseLink(link) {
    const href = link.getAttribute("xlink:href") || link.getAttribute("href") || "";
    const dest = /handleTypstLocation\(this,\s*([\d.]+),\s*([-\d.]+),\s*([-\d.]+)\)/.exec(link.getAttribute("onclick") || "");
    if (dest) return { page: Number(dest[1]), x: Number(dest[2]), y: Number(dest[3]) };
    return { href };
  }

  function followLink(link) {
    const target = parseLink(link);
    if (target.href === undefined) {
      root.handleTypstLocation(link, target.page, target.x, target.y);
    } else {
      post({ type: "open", url: target.href });
    }
  }

  // clickOutlineEntry handles entries of an outline. They are generated, so the caret is
  // moved to the heading. It returns false if the link is not an outline entry.
  function clickOutlineEntry(hit, target, links) {
    const base = hit.run.toScreen(0, 0).y;
    const line = runsOf(hit.run.page).filter((r) => Math.abs(r.toScreen(0, 0).y - base) < 3);
    if (!line.every((r) => inLink(r, 0, links))) return false;

    // The number of the heading is generated as well, so prefer the longest text.
    const letterCount = (r) => r.chars.filter((c) => /\p{L}/u.test(c)).length;
    const title = line.slice().sort((a, b) => letterCount(b) - letterCount(a))[0];
    if (!title || letterCount(title) === 0) return false;

    const page = pages().find((p) => pageNumber(p) === target.page);
    if (!page?.querySelector(".typst-text")) {
      // The heading is not rendered yet, so its position is only known roughly.
      const onTitle = hit.run.elem === title.elem;
      post({
        type: "text",
        text: title.chars.join("").trim(),
        char: onTitle ? hit.char + (hit.after ? 1 : 0) : 0,
        href: "",
        backward: false,
      });
      for (const x of [2, 20, 40, 60]) sendPagePoint(target.page, target.x + x, target.y + 4);
      return true;
    }
    const destLinks = linksOf(page);
    const dest = runsOf(page).filter((r) => {
      const y = r.toPage(0, 0).y;
      return y > target.y - 3 && y < target.y + 60 && !inLink(r, 0, destLinks);
    });
    const rendered = streamOf(dest);

    const find = (run, char) => {
      const text = run.chars.join("");
      const before = run.chars.slice(0, char).join("");
      const t = caretTarget(before, text.slice(before.length));
      const found = t && !t.atEnd && findCandidates(t, rendered.letters).positions[0];
      return found === undefined || found === false ? undefined : rendered.at(found);
    };

    const exact = hit.run.elem === title.elem ? find(hit.run, hit.char) : undefined;
    const found = exact || find(title, title.chars.findIndex((c) => /[\p{L}\p{N}]/u.test(c)));
    if (!found) return false;
    sendChar(found.run, found.char, exact !== undefined && hit.after);
    return true;
  }

  // clickInlineLink handles links inside of a text, and text without a source position
  // if link is undefined. Tinymist does not resolve them, so the closest text is
  // resolved, and the clicked text is searched there by the editor.
  function clickInlineLink(hit, link, target, links) {
    const runs = runsOf(hit.run.page);
    const chars = [];
    runs.forEach((run) => run.measure() && run.chars.forEach((_, char) => chars.push({ run, char })));
    const at = chars.findIndex((c) => c.run.elem === hit.run.elem && c.char === hit.char);

    const same = (c) => c && (link ? inLink(c.run, c.char, links) === link : c.run.elem === hit.run.elem);
    const usable = (c) => !same(c) && /[\p{L}\p{N}]/u.test(c.run.chars[c.char]) && !inLink(c.run, c.char, links);
    let prev = at - 1;
    while (prev >= 0 && !usable(chars[prev])) prev--;
    let next = at + 1;
    while (next < chars.length && !usable(chars[next])) next++;

    const base = aimScreen(hit.run, hit.char).y;
    const size = Math.abs(hit.run.matrix.d) * hit.run.em;
    const sameLine = (c) => c && Math.abs(aimScreen(c.run, c.char).y - base) < size;
    const useNext = chars[next] && (!chars[prev] || (!sameLine(chars[prev]) && sameLine(chars[next])));
    const neighbor = useNext ? chars[next] : chars[prev];
    if (!neighbor) return;

    let from = at;
    let to = at + 1;
    while (same(chars[from - 1])) from--;
    while (same(chars[to])) to++;
    post({
      type: link ? "link" : "text",
      text: chars.slice(from, to).map((c) => c.run.chars[c.char]).join(""),
      char: at - from + (hit.after ? 1 : 0),
      href: target.href || "",
      backward: Boolean(useNext),
    });
    const p = neighbor.run.toPage(...aim(neighbor.run, neighbor.char));
    sendPoint(neighbor.run.page, p.x, p.y);
  }

  function ripple(parent, left, top, name) {
    const elem = document.createElement("div");
    elem.className = name;
    elem.style.left = `${left}px`;
    elem.style.top = `${top}px`;
    elem.style.animation = `${name}-effect .4s linear`;
    elem.onanimationend = () => elem.remove();
    parent.appendChild(elem);
  }

  // pageAt does not use the target of the event, as WebKit may report an element of
  // another page.
  function pageAt(event) {
    return pages().find((page) => {
      const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(page.getScreenCTM().inverse());
      const width = Number.parseFloat(page.getAttribute("data-page-width"));
      const height = Number.parseFloat(page.getAttribute("data-page-height"));
      return p.x >= 0 && p.x <= width && p.y >= 0 && p.y <= height;
    });
  }

  let pressed;

  function onClick(event) {
    if (!app.contains(event.target)) return;
    // Replaces the handlers of tinymist and of the links.
    event.preventDefault();
    event.stopImmediatePropagation();

    const moved = pressed && Math.hypot(event.clientX - pressed.x, event.clientY - pressed.y) > 4;
    if (moved && !root.getSelection().isCollapsed) return; // text has been selected.

    const page = pageAt(event);
    if (!page) return;
    const links = linksOf(page);
    const hit = hitTest(page, event.clientX, event.clientY);
    const aimed = hit?.inside ? inLink(hit.run, hit.char, links) : undefined;
    const link = linkAt(links, event.clientX, event.clientY) || aimed;

    if (link && (event.metaKey || event.ctrlKey)) {
      followLink(link);
      return;
    }

    unresolved = undefined;
    ripple(document.body, event.clientX, event.clientY, "typst-debug-react-ripple");

    if (link && hit) {
      const target = parseLink(link);
      if (target.href !== undefined || !clickOutlineEntry(hit, target, links)) {
        clickInlineLink(hit, link, target, links);
      }
    } else if (hit) {
      sendChar(hit.run, hit.char, hit.after);
      // Text from code, e.g. a string, may not have a source position.
      unresolved = () => clickInlineLink(hit, undefined, {}, links);
    } else {
      // Images and shapes.
      const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(page.getScreenCTM().inverse());
      post({ type: "click", id: ++clicks, shift: 0 });
      sendPoint(page, p.x, p.y);
    }
  }

  function onContextMenu(event) {
    // Ctrl+click opens the context menu on macOS, and no click is sent.
    if (!event.ctrlKey || !app.contains(event.target)) return;
    const page = pageAt(event);
    const link = page && linkAt(linksOf(page), event.clientX, event.clientY);
    if (!link) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    followLink(link);
  }

  // ---------------------------------------------------------------------------
  // Editor to preview.

  function pages() {
    return Array.from(app.querySelectorAll("g.typst-page"));
  }

  // streamOf returns letters of the runs, with a function to find the run and character
  // of a letter.
  function streamOf(runs) {
    const out = [];
    const offsets = [];
    const maps = [];
    for (const run of runs) {
      const l = run.text;
      if (l.letters.length === 0) continue;
      offsets.push(out.length);
      maps.push({ run, index: l.index });
      for (const c of l.letters) out.push(c);
    }
    const at = (i) => {
      let lo = 0;
      let hi = offsets.length - 1;
      while (lo < hi) {
        const mid = (lo + hi + 1) >> 1;
        if (offsets[mid] <= i) lo = mid;
        else hi = mid - 1;
      }
      return { run: maps[lo].run, char: maps[lo].index[i - offsets[lo]] };
    };
    return { letters: out, at };
  }

  // locate finds the rendered character of the caret. Anchors are the start of the text
  // node reported by tinymist, they tell equal texts apart.
  function locate(caret, anchors) {
    const target = caretTarget(caret.before, caret.after);
    if (!target) return undefined;
    if (!anchors && !isLiteral(caret.before, caret.after)) return undefined;

    const runs = runsOf(app);
    const rendered = streamOf(runs);
    const { positions, context } = findCandidates(target, rendered.letters);
    if (positions.length === 0) return undefined;

    // Offset of the letter which is closest to each anchor.
    const starts = (anchors || []).map((a) => anchorOffset(a, runs, rendered)).filter((s) => s !== undefined);
    const distance = (i) => Math.min(...starts.map((s) => (i >= s ? i - s : 1e9)), 2e9);
    if (positions.length > 1 && context < 3 && !positions.some((i) => distance(i) < 200)) return undefined;

    const links = new Map();
    const middle = container.getBoundingClientRect().top + container.clientHeight / 2;
    const candidates = positions.map((i) => {
      const c = rendered.at(i);
      if (!links.has(c.run.page)) links.set(c.run.page, linksOf(c.run.page));
      const linked = inLink(c.run, c.char, links.get(c.run.page)) ? 1 : 0;
      return { ...c, order: [linked, distance(i), Math.abs(aimScreen(c.run, c.char).y - middle)] };
    });
    candidates.sort((a, b) => a.order[0] - b.order[0] || a.order[1] - b.order[1] || a.order[2] - b.order[2]);

    const { run, char } = candidates[0];
    run.measure();
    return { run, x: run.xs[char + (target.atEnd ? 1 : 0)], y: run.em * 0.3 };
  }

  function anchorOffset(anchor, runs, rendered) {
    let offset = 0;
    for (const run of runs) {
      if (pageNumber(run.page) === anchor.page) {
        const start = run.toPage(0, 0);
        if (Math.abs(start.y - anchor.y) < 1) {
          run.measure();
          const end = run.toPage(run.width, 0);
          if (start.x - 1 <= anchor.x && anchor.x < end.x) {
            const chars = run.chars.filter((_, i) => run.toPage(run.xs[i], 0).x < anchor.x - 0.5);
            return offset + toLetters(chars).letters.length;
          }
        }
      }
      offset += run.text.letters.length;
    }
    return undefined;
  }

  // scrollTo scrolls to a point of a page. Tinymist shows the ripple there too.
  let originalLocation;
  function scrollTo(page, x, y, showRipple) {
    const doc = app.firstElementChild;
    if (!doc) return;
    originalLocation.call(container, doc, page, x, y);
    if (!showRipple) {
      document.querySelectorAll(".typst-jump-ripple").forEach((e) => e.remove());
    }
  }

  let caret; // latest caret of the editor.
  let jump; // latest position from tinymist.
  let timer;

  function show(attempt) {
    clearTimeout(timer);
    if (!caret) return;
    if (jump) jump.used = true;
    const anchors = jump?.anchors;
    const found = locate(caret, anchors);

    if (found) {
      caret = undefined;
      if (container.classList.contains("mode-slide")) {
        const p = found.run.toScreen(found.x, found.y);
        ripple(document.body, p.x, p.y, "typst-jump-ripple");
      } else {
        const p = found.run.toPage(found.x, found.y);
        scrollTo(pageNumber(found.run.page), p.x, p.y, true);
      }
      return;
    }

    // The page may not be rendered yet, in slide mode or if partial rendering is enabled.
    if (!anchors || attempt >= 10) return;
    const rendered = anchors.some((a) => pages().some((p) => pageNumber(p) === a.page && p.querySelector(".typst-text")));
    if (rendered) return;
    if (attempt === 0 && !container.classList.contains("mode-slide")) {
      const a = anchors[anchors.length - 1];
      scrollTo(a.page, a.x, a.y, false);
    }
    timer = setTimeout(() => show(attempt + 1), 150);
  }

  // setCaret is called by the editor with the text around of the caret. Tinymist is
  // asked for the position at the same time, its response can be received earlier.
  sync.setCaret = function (before, after) {
    caret = { before, after };
    if (jump && performance.now() - jump.time > 300) jump = undefined;
    if (!container) return;
    clearTimeout(timer);
    timer = setTimeout(() => show(0), jump ? 0 : 400);
  };

  function onSocketMessage(event) {
    if (!(event.data instanceof ArrayBuffer)) return;
    const data = new Uint8Array(event.data);
    if (data[0] !== 0x6a || new TextDecoder().decode(data.slice(0, 5)) !== "jump,") return;
    const anchors = new TextDecoder()
      .decode(data.slice(5))
      .split(",")
      .map((s) => s.trim().split(" ").map(Number))
      .filter((n) => n.length === 3)
      .map(([page, x, y]) => ({ page, x, y }));
    jump = { anchors, time: performance.now(), pending: true };
  }

  function attachSocket(socket) {
    if (!socket || socket.__typstifySync) return;
    socket.__typstifySync = true;
    socket.addEventListener("message", onSocketMessage);
    socket.addEventListener("message", () => {
      // In slide mode, tinymist only switches the page.
      if (jump?.pending && container.classList.contains("mode-slide")) {
        jump.pending = false;
        if (caret) {
          clearTimeout(timer);
          timer = setTimeout(() => show(0), 150);
        }
      }
    });
  }

  function setup() {
    container = document.getElementById("typst-container");
    app = document.getElementById("typst-app");
    if (!container || !app) return;

    // The socket is replaced if the page reconnects.
    let socket = container.typstWebsocket;
    Object.defineProperty(container, "typstWebsocket", {
      configurable: true,
      get: () => socket,
      set: (s) => {
        socket = s;
        attachSocket(s);
      },
    });
    attachSocket(socket);

    // Tinymist calls it to show a position. Links call the global function instead.
    originalLocation = container.handleTypstLocation;
    container.handleTypstLocation = function (elem, page, x, y) {
      if (!jump?.pending) return originalLocation.call(container, elem, page, x, y);
      jump.pending = false;
      if (caret) {
        show(0);
        return;
      }
      // The caret follows, or the request was not sent for the editor.
      const current = jump;
      setTimeout(() => {
        if (current === jump && !current.used) originalLocation.call(container, elem, page, x, y);
      }, 400);
    };

    document.addEventListener("mousedown", (e) => (pressed = { x: e.clientX, y: e.clientY }), true);
    document.addEventListener("click", onClick, true);
    document.addEventListener("contextmenu", onContextMenu, true);

    // Links look like text until they can be followed.
    const style = document.createElement("style");
    style.textContent = "#typst-app:not(.typstify-follow) .pseudo-link { cursor: text; }";
    document.head.appendChild(style);
    const updateFollow = (e) => app.classList.toggle("typstify-follow", Boolean(e.metaKey || e.ctrlKey));
    for (const name of ["mousemove", "keydown", "keyup"]) document.addEventListener(name, updateFollow, true);
    root.addEventListener("blur", () => app.classList.remove("typstify-follow"));
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", setup);
  } else {
    setup();
  }
})(globalThis);
