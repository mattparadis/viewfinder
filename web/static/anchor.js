// Ties a note to a passage of a rendered document and finds the passage again, also after the
// document changed. Runs in the page (markdown, code, text) and, injected by the server, inside the
// iframe of HTML items. No dependencies.
//
//   var ix = vfAnchor.index(root);   // snapshot of the text under root: take a new one if the DOM changes
//   ix.describe(range)  -> {quote, prefix, suffix, section}, or null if the range holds no text
//   ix.find(note)       -> Range, or null if the quote is gone or cannot be told from its repetitions
//   ix.pieces(range)    -> [Range], one per block or line of code, without line numbers: for highlighting and rects
//   vfAnchor.reveal(range, behavior)   scrolls the range to the middle of the view
//   vfAnchor.MAX_QUOTE  longest quote the server accepts
//
// Matching happens on text where every run of white space is one space and block boundaries count as
// white space, so reflowed or re-indented text still matches. Other changes inside the quote do not.
(function (global) {
  "use strict";

  var MAX_QUOTE = 4000;
  var CONTEXT = [40, 80, 200]; // characters of context; more only when fewer do not single out the quote
  var NEAR = 20;  // a repeated quote needs this much intact context on one side
  var LONG = 20;  // a quote this long, if unique, is recognized without context
  var HINT = 10;  // a shorter one needs this much context, both sides together

  function set(names) {
    var o = Object.create(null);
    names.split(" ").forEach(function (n) { o[n] = true; });
    return o;
  }
  var SKIP = set("SCRIPT STYLE NOSCRIPT TEMPLATE TITLE TEXTAREA SELECT IFRAME OBJECT AUDIO VIDEO CANVAS");
  var BLOCK = set("ADDRESS ARTICLE ASIDE BLOCKQUOTE BODY BR CAPTION CENTER DD DETAILS DIALOG DIV DL DT FIELDSET " +
    "FIGCAPTION FIGURE FOOTER FORM H1 H2 H3 H4 H5 H6 HEADER HGROUP HR LEGEND LI MAIN MENU NAV OL P PRE SECTION " +
    "SUMMARY TABLE TBODY TFOOT THEAD TR UL");
  var CELL = set("TD TH");

  function isSpace(c) {
    return c === 32 || (c >= 9 && c <= 13) || c === 160 || (c >= 0x1680 && /\s/.test(String.fromCharCode(c)));
  }

  function collapse(s) { return String(s == null ? "" : s).replace(/\s+/g, " "); }

  function hasClass(el, name) { return !!el.classList && el.classList.contains(name); }

  function index(root) {
    var doc = root.ownerDocument || root;
    var chunks = [];      // the normalized text, in pieces
    var len = 0;          // its length
    var at = [];          // for each character: offset in its text node (-1 for a block boundary)
    var nodes = [];       // {node, from, to}: the characters each text node gave, [from, to)
    var spaces = new Map(); // position of a space -> how to write it in a quote, when not " "
    var headings = [];    // {at, to}
    var gap = null;       // white space not written yet: {raw: as is in <pre>, mark: block or cell boundary}

    // White space is written when the next character comes, so that runs crossing nodes collapse.
    function flush() {
      if (!gap) return;
      if (len > 0) {
        var t = gap.raw.indexOf("\n") >= 0 ? gap.raw : gap.mark + gap.raw || " ";
        if (t !== " ") spaces.set(len, t);
        chunks.push(" ");
        at.push(-1);
        len++;
      }
      gap = null;
    }

    function white(raw) {
      if (!gap) gap = { raw: "", mark: "" };
      gap.raw += raw;
    }

    function boundary(mark) {
      white("");
      if (gap.mark !== "\n") gap.mark = mark;
    }

    function text(node, pre) {
      var s = node.data, i = 0, n = s.length, entry = null;
      while (i < n) {
        var j = i, blank = isSpace(s.charCodeAt(i));
        while (j < n && isSpace(s.charCodeAt(j)) === blank) j++;
        if (blank) {
          white(pre ? s.slice(i, j) : "");
        } else {
          flush();
          if (!entry) nodes.push(entry = { node: node, from: len, to: len });
          chunks.push(s.slice(i, j));
          for (var k = i; k < j; k++) at.push(k);
          len += j - i;
          entry.to = len;
        }
        i = j;
      }
    }

    function walk(node, pre, chroma) {
      for (var c = node.firstChild; c; c = c.nextSibling) {
        if (c.nodeType === 3) { text(c, pre); continue; }
        if (c.nodeType !== 1) continue;
        var tag = c.tagName.toUpperCase();
        if (SKIP[tag] || c.hasAttribute("data-vf-ignore")) continue;
        if (chroma && (hasClass(c, "ln") || hasClass(c, "lnt"))) continue; // line numbers
        var mark = BLOCK[tag] ? "\n" : CELL[tag] ? "\t" : "";
        if (mark) boundary(mark);
        var h = /^H[1-6]$/.test(tag) ? { at: len + (len > 0 ? 1 : 0), to: 0 } : null;
        walk(c, pre || tag === "PRE", chroma || hasClass(c, "chroma"));
        if (h && len > h.at) { h.to = len; headings.push(h); }
        if (mark) boundary(mark);
      }
    }

    walk(root, !!(root.closest && root.closest("pre")), !!(root.closest && root.closest(".chroma")));
    var norm = chunks.join("");
    chunks = null;

    // Index in nodes of the one that gave character i (never a space).
    function entryAt(i) {
      var lo = 0, hi = nodes.length - 1;
      while (lo < hi) {
        var mid = (lo + hi + 1) >> 1;
        if (nodes[mid].from <= i) lo = mid; else hi = mid - 1;
      }
      return lo;
    }

    function toRange(from, to) {
      var r = doc.createRange();
      r.setStart(nodes[entryAt(from)].node, at[from]);
      r.setEnd(nodes[entryAt(to - 1)].node, at[to - 1] + 1);
      return r;
    }

    // Characters covered by a DOM range, as [from, to) without white space at the ends; null if none.
    function span(range) {
      // Binary search of the first text node that does not end before the range: comparing positions
      // costs as much as the node has siblings, too much to do it for every line of a long file.
      var lo = 0, hi = nodes.length;
      while (lo < hi) {
        var mid = (lo + hi) >> 1, node = nodes[mid].node;
        if (range.comparePoint(node, node.data.length) < 0) lo = mid + 1; else hi = mid;
      }
      var first = lo;
      hi = nodes.length;
      while (lo < hi) { // and of the first one that begins after it
        mid = (lo + hi) >> 1;
        if (range.comparePoint(nodes[mid].node, 0) <= 0) lo = mid + 1; else hi = mid;
      }
      if (first >= lo) return null;
      var head = nodes[first], tail = nodes[lo - 1], from = head.from, to = tail.to;
      // Only the outer nodes can be covered in part.
      if (head.node === range.startContainer) while (from < head.to && (at[from] < 0 || at[from] < range.startOffset)) from++;
      if (tail.node === range.endContainer) while (to > tail.from && (at[to - 1] < 0 || at[to - 1] >= range.endOffset)) to--;
      while (from < to && at[from] < 0) from++;
      while (to > from && at[to - 1] < 0) to--;
      return from < to ? [from, to] : null;
    }

    // How many characters next to the quote are the same, not counting white space, going
    // outwards from the quote. `intact` is true if all the context is there; a context shorter
    // than NEAR means the document began (or ended) there, so it must still do so.
    function common(ctx, pos, dir) {
      var i = dir < 0 ? ctx.length - 1 : 0, n = 0;
      for (;;) {
        while (ctx[i] === " ") i += dir;
        while (norm[pos] === " ") pos += dir;
        if (i < 0 || i >= ctx.length) return { n: n, intact: n >= NEAR || pos < 0 || pos >= len };
        if (ctx[i] !== norm[pos]) return { n: n, intact: false };
        n++; i += dir; pos += dir;
      }
    }

    // Start of the quote in the normalized text, or -1.
    function locate(quote, prefix, suffix) {
      if (!quote) return -1;
      var best = -1, score = -1, tie = false, near = false, count = 0;
      for (var p = norm.indexOf(quote); p >= 0; p = norm.indexOf(quote, p + 1)) {
        count++;
        var before = common(prefix, p - 1, -1), after = common(suffix, p + quote.length, 1);
        // An intact side counts a little more: it tells the first row of a table from the others.
        var s = before.n + after.n + (before.intact ? 0.5 : 0) + (after.intact ? 0.5 : 0);
        if (s > score) {
          best = p; score = s; tie = false;
          near = before.intact || after.intact || before.n >= NEAR || after.n >= NEAR;
        } else if (s === score) {
          tie = true;
        }
      }
      if (!count) return -1;
      if (count > 1) return tie || !near ? -1 : best;
      var context = (prefix + suffix).replace(/ /g, "").length;
      return quote.length >= LONG || near || score >= Math.min(HINT, context) ? best : -1;
    }

    function find(note) {
      var quote = collapse(note.quote).trim();
      var from = locate(quote, collapse(note.prefix), collapse(note.suffix));
      return from < 0 ? null : toRange(from, from + quote.length);
    }

    function describe(range) {
      var s = span(range);
      if (!s) return null;
      var from = s[0], to = s[1], quote = norm.slice(from, to), prefix, suffix;
      for (var i = 0; i < CONTEXT.length; i++) {
        prefix = norm.slice(Math.max(0, from - CONTEXT[i]), from);
        suffix = norm.slice(to, to + CONTEXT[i]);
        if (locate(quote, prefix, suffix) === from) break;
      }
      var section = "";
      for (var h = 0; h < headings.length && headings[h].at <= from; h++) {
        section = norm.slice(headings[h].at, headings[h].to);
      }
      return { quote: written(from, to), prefix: prefix, suffix: suffix, section: section };
    }

    // The text as a person would copy it: line breaks between blocks, code with its indentation.
    function written(from, to) {
      var out = "", last = from;
      for (var p = norm.indexOf(" ", from); p >= 0 && p < to; p = norm.indexOf(" ", p + 1)) {
        if (!spaces.has(p)) continue;
        out += norm.slice(last, p) + spaces.get(p);
        last = p + 1;
      }
      return out + norm.slice(last, to);
    }

    function pieces(range) {
      var s = span(range), out = [];
      if (!s) return out;
      // Cut where a line or a cell ends: a range over whole blocks has the blocks' boxes as rects.
      var from = s[0];
      for (var i = entryAt(from) + 1; i < nodes.length && nodes[i].from < s[1]; i++) {
        var end = nodes[i - 1].to;
        if (!/[\n\t]/.test(spaces.get(end) || "")) continue;
        out.push(toRange(from, end));
        from = nodes[i].from;
      }
      out.push(toRange(from, s[1]));
      return out;
    }

    return { describe: describe, find: find, pieces: pieces };
  }

  // Scrolls every scrollable ancestor, opening closed <details> on the way.
  function reveal(range, behavior) {
    var el = range.startContainer.nodeType === 1 ? range.startContainer : range.startContainer.parentElement;
    if (!el) return;
    for (var d = el.closest("details:not([open])"); d; d = d.parentElement && d.parentElement.closest("details:not([open])")) d.open = true;
    var view = el.ownerDocument.defaultView;
    // scrollIntoView works on elements: in one taller than the view the range may stay outside.
    var tall = el.getBoundingClientRect().height > view.innerHeight / 2;
    el.scrollIntoView({ block: "center", inline: "nearest", behavior: tall ? "instant" : behavior || "auto" });
    if (!tall) return;
    var body = el.ownerDocument.body;
    for (var box = el; box && box !== body; box = box.parentElement) {
      var style = view.getComputedStyle(box);
      if (box.scrollHeight > box.clientHeight && /auto|scroll/.test(style.overflowY)) break;
    }
    var r = range.getBoundingClientRect();
    if (box === body) box = null; // the page itself scrolls
    var frame = box ? box.getBoundingClientRect() : { top: 0, height: view.innerHeight };
    (box || view).scrollBy({ top: r.top - frame.top - (frame.height - r.height) / 2, behavior: behavior || "auto" });
  }

  global.vfAnchor = { index: index, reveal: reveal, MAX_QUOTE: MAX_QUOTE };
})(globalThis);
