// Tests for web/static/anchor.js on a minimal DOM. Run with `node --test web/test/`, or through `go test ./web`.
import { test } from "node:test";
import assert from "node:assert/strict";
import "../static/anchor.js";

const { index } = globalThis.vfAnchor;
const VOID = new Set(["br", "hr", "img"]);

class Node {
  constructor(parent) { this.parentNode = parent; }
  get nextSibling() { const s = this.parentNode.childNodes; return s[s.indexOf(this) + 1] || null; }
}
class Text extends Node {
  nodeType = 3;
  constructor(parent, data) { super(parent); this.data = data; }
}
class Element extends Node {
  nodeType = 1;
  childNodes = [];
  constructor(parent, tag, attrs) {
    super(parent);
    this.tagName = tag.toUpperCase();
    this.attrs = attrs;
    const classes = (attrs.class || "").split(" ");
    this.classList = { contains: (c) => classes.includes(c) };
  }
  get firstChild() { return this.childNodes[0] || null; }
  get ownerDocument() { return { createRange: () => new Range() }; }
  hasAttribute(n) { return n in this.attrs; }
}

function order(node) { // path from the root, to compare positions
  const path = [];
  for (let n = node; n.parentNode; n = n.parentNode) path.unshift(n.parentNode.childNodes.indexOf(n));
  return path;
}
function compare(a, b) {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const d = (a[i] ?? -1) - (b[i] ?? -1);
    if (d) return d;
  }
  return 0;
}
class Range {
  setStart(node, offset) { this.startContainer = node; this.startOffset = offset; }
  setEnd(node, offset) { this.endContainer = node; this.endOffset = offset; }
  comparePoint(node, offset) {
    const p = [...order(node), offset];
    if (compare(p, [...order(this.startContainer), this.startOffset]) < 0) return -1;
    return compare(p, [...order(this.endContainer), this.endOffset]) > 0 ? 1 : 0;
  }
}

function dom(html) {
  const root = new Element(null, "div", {});
  let cur = root;
  for (const [token] of html.matchAll(/<[^>]+>|[^<]+/g)) {
    if (token[0] !== "<") { cur.childNodes.push(new Text(cur, token)); continue; }
    if (token[1] === "/") { cur = cur.parentNode; continue; }
    const [, tag, rest] = token.match(/^<(\w+)(.*)>$/s);
    const attrs = Object.fromEntries([...rest.matchAll(/([\w-]+)(?:="([^"]*)")?/g)].map((m) => [m[1], m[2] ?? ""]));
    const el = new Element(cur, tag, attrs);
    cur.childNodes.push(el);
    if (!VOID.has(tag)) cur = el;
  }
  return root;
}

function texts(root) {
  return root.childNodes.flatMap((c) => (c.nodeType === 3 ? [c] : texts(c)));
}
// The DOM range from the nth occurrence of `from` to the end of the next `to`, each within one text node.
function select(root, from, to = from, nth = 0) {
  const r = new Range(), nodes = texts(root);
  let i = nodes.findIndex((n) => n.data.includes(from) && nth-- === 0);
  const start = nodes[i].data.indexOf(from);
  r.setStart(nodes[i], start);
  while (nodes[i].data.indexOf(to, nodes[i] === r.startContainer ? start : 0) < 0) i++;
  r.setEnd(nodes[i], nodes[i].data.indexOf(to, nodes[i] === r.startContainer ? start : 0) + to.length);
  return r;
}
function assertRange(range, start, end) {
  assert.ok(range, "not found");
  assert.deepEqual([range.startContainer.data.slice(range.startOffset), range.endContainer.data.slice(0, range.endOffset)], [start, end]);
}

const DOC = `<h1>Guida</h1>
<p>Il server ascolta <em>solo</em> in
   locale.</p>
<h2>Costi <b>mensili</b></h2>
<ul><li>base: 10 euro</li><li>extra: 10 euro</li></ul>`;

test("describe: quote, context and section", () => {
  const root = dom(DOC), ix = index(root);
  assert.deepEqual(ix.describe(select(root, "ascolta", "in\n   locale")), {
    quote: "ascolta solo in locale", prefix: "Guida Il server ",
    suffix: ". Costi mensili base: 10 euro extra: 10 ", section: "Guida",
  });
  assert.equal(ix.describe(select(root, "base", "extra")).quote, "base: 10 euro\nextra");
  assert.equal(ix.describe(select(root, "extra")).section, "Costi mensili");
  assert.equal(ix.describe(select(root, "mensili")).section, "Costi mensili");
});

test("describe: white space is trimmed, a blank selection is nothing", () => {
  const root = dom("<p>uno <b> due</b> </p>\n<p>tre</p>"), ix = index(root);
  const [uno, due, , , tre] = texts(root);
  const r = new Range();
  r.setStart(uno, 3);
  r.setEnd(tre, 0);
  assert.equal(ix.describe(r).quote, "due");
  r.setEnd(due, 1);
  assert.equal(ix.describe(r), null);
});

test("describe: boundaries on elements, and outside the root", () => {
  const root = dom("<main><p>uno</p><p>due</p></main><p>fuori</p>"), main = root.firstChild, ix = index(main);
  const r = new Range();
  r.setStart(main, 1);
  r.setEnd(root, 2);
  assert.deepEqual(ix.describe(r), { quote: "due", prefix: "uno ", suffix: "", section: "" });
});

test("find: every selection of a document comes back to the same place", () => {
  const root = dom(DOC), ix = index(root), nodes = texts(root).filter((n) => n.data.trim());
  for (const a of nodes) for (const b of nodes.slice(nodes.indexOf(a))) {
    const r = new Range();
    r.setStart(a, 0);
    r.setEnd(b, b.data.length);
    const d = ix.describe(r), found = ix.find(d);
    assert.ok(found, JSON.stringify(d));
    assert.equal(found.startContainer, a);
    assert.equal(found.endContainer, b);
  }
});

test("find: survives reflow, new markup and changes around", () => {
  const root = dom(DOC), note = index(root).describe(select(root, "ascolta", "locale"));
  const v2 = dom("<h1>Guida nuova</h1><p>Ora il server <b>ascolta</b>\n solo\n in <i>loc</i>ale, sempre.</p>");
  assertRange(index(v2).find(note), "ascolta", "ale");
});

test("find: context picks among repetitions", () => {
  const root = dom(DOC);
  for (const nth of [0, 1]) {
    const r = select(root, "10", "10", nth);
    const found = index(root).find(index(root).describe(r));
    assert.equal(found.startContainer, r.startContainer);
  }
});

test("find: identical rows are told apart with a longer context, or not at all", () => {
  const row = "<tr><td>valore</td><td>zero</td></tr>";
  const root = dom(`<table><tr><td>inizio</td></tr>${row.repeat(12)}<tr><td>fine</td></tr></table>`), ix = index(root);
  const r = select(root, "zero", "zero", 5), d = ix.describe(r);
  assert.ok(d.prefix.length > 40);
  assert.equal(ix.find(d).startContainer, r.startContainer);
  assert.equal(ix.find({ ...d, prefix: d.prefix.slice(-40), suffix: d.suffix.slice(0, 40) }), null);
});

test("find: null when the quote is gone, even if the word is elsewhere", () => {
  const root = dom(DOC), ix = index(root);
  const note = ix.describe(select(root, "10", "10", 1));
  assert.equal(index(dom("<p>Il server ascolta solo in locale.</p>")).find(note), null);
  assert.equal(index(dom("<p>Ci sono 10 pagine e 10 figure in questo documento.</p>")).find(note), null);
  assert.equal(index(dom("<p>Ci sono 10 pagine in questo documento.</p>")).find(note), null);
  assert.equal(ix.find({ quote: "  " }), null);
  assert.equal(ix.find({}), null);
});

test("find: a long unique quote does not need its context", () => {
  const note = { quote: "una frase abbastanza lunga da bastare", prefix: "tutto diverso ", suffix: " anche dopo" };
  assertRange(index(dom("<p>una frase abbastanza lunga da bastare</p>")).find(note), "una frase abbastanza lunga da bastare", "una frase abbastanza lunga da bastare");
});

const line = (n, code) => `<span class="line"><span class="ln">${n}</span><span class="cl">${code}\n</span></span>`;

test("chroma: line numbers are ignored, code keeps its line breaks", () => {
  const root = dom(`<pre class="chroma"><code>${line(1, '<span class="k">if</span> x {')}${line(2, "    return 7")}${line(3, "}")}</code></pre>`);
  const ix = index(root), r = select(root, "if", "7");
  const d = ix.describe(r);
  assert.equal(d.quote, "if x {\n    return 7");
  assert.equal(d.suffix, " }");
  const found = ix.find(d);
  assertRange(found, "if", "    return 7");
  assert.deepEqual(ix.pieces(found).map((p) => [p.startContainer.data.slice(p.startOffset), p.endContainer.data.slice(0, p.endOffset)]),
    [["if", " x {"], ["return 7\n", "    return 7"]]);
  assert.equal(index(dom("<pre>if x {\n\treturn 7\n}</pre>")).find(d).startOffset, 0);
});

test("text of scripts, styles and ignored elements does not count", () => {
  const root = dom('<p>uno</p><script>due</script><style>due</style><div data-vf-ignore>due</div><p class="ln">due</p>');
  const note = { quote: "due", prefix: "uno ", suffix: "" };
  assert.equal(index(root).find(note).startContainer.parentNode.tagName, "P");
});
