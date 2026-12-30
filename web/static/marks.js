// Highlights the notes in a rendered document and reports what the human does with its text. The viewer
// runs it on the page for markdown, code and text; bridge.js runs it inside the iframe of HTML items.
// Both speak the same messages, listed at the top of bridge.js. Needs anchor.js. Never touches the DOM.
//
//   var marks = vfMarks(A, target, root, send)
//       A       vfAnchor
//       target  what to watch: an element, or window for the whole document
//       root    function returning the element that holds the text
//       send    called with every message
//   marks.receive(msg)   a message from the viewer
//   marks.stop()         removes listeners and highlights
globalThis.vfMarks = function (A, target, root, send) {
  "use strict";

  var stopped = new AbortController();
  function on(who, type, fn) { who.addEventListener(type, fn, { capture: true, signal: stopped.signal }); }

  var STATES = ["resolved", "open", "active"]; // later ones are drawn on top
  var PROPS = /^(color|background-color|text-decoration(-(line|color|style|thickness))?|text-underline-offset|text-shadow)$/;
  var canHighlight = typeof Highlight === "function" && !!(window.CSS && CSS.highlights);

  var notes = [];   // {id, quote, prefix, suffix, state}
  var placed = [];  // {id, state, range, pieces}, in document order
  var style = {};
  var sheet = null;
  var ix = null;    // index of the page's text, dropped when the DOM changes
  var cost = 0;     // ms the last anchoring took
  var lastReport = "";

  function text() { return ix || (ix = A.index(root())); }

  function rectOf(r) { return { x: r.left, y: r.top, width: r.width, height: r.height }; }

  // --- notes -----------------------------------------------------------------

  function anchor() {
    var start = performance.now(), missing = [];
    placed = [];
    notes.forEach(function (n) {
      var range = text().find(n);
      if (range) placed.push({ id: n.id, state: n.state, range: range, pieces: text().pieces(range) });
      else missing.push(n.id);
    });
    placed.sort(function (a, b) { return a.range.compareBoundaryPoints(Range.START_TO_START, b.range); });
    draw();
    cost = performance.now() - start;
    var msg = { type: "vf:anchored", found: placed.map(function (p) { return p.id; }), missing: missing };
    var report = JSON.stringify(msg);
    if (report !== lastReport) send(msg);
    lastReport = report;
    places();
  }

  // The Custom Highlight API paints ranges without adding elements to the page; a constructed
  // stylesheet is not subject to the page's CSP.
  function draw() {
    if (!canHighlight) return;
    STATES.forEach(function (state, i) {
      var h = new Highlight();
      placed.forEach(function (p) { if (p.state === state) p.pieces.forEach(function (r) { h.add(r); }); });
      h.priority = i;
      if (h.size) CSS.highlights.set("vf-" + state, h);
      else CSS.highlights.delete("vf-" + state);
    });
    if (!sheet) sheet = new CSSStyleSheet();
    sheet.replaceSync(STATES.map(function (state) {
      var decl = style[state] || {};
      return "::highlight(vf-" + state + "){" + Object.keys(decl).filter(function (p) {
        return PROPS.test(p) && CSS.supports(p, decl[p]);
      }).map(function (p) { return p + ":" + decl[p]; }).join(";") + "}";
    }).join("\n"));
    if (document.adoptedStyleSheets.indexOf(sheet) < 0) {
      document.adoptedStyleSheets = document.adoptedStyleSheets.concat(sheet);
    }
  }

  function noteAt(x, y) {
    var hit = null;
    placed.forEach(function (p) {
      p.pieces.forEach(function (piece) {
        var rects = piece.getClientRects();
        for (var i = 0; i < rects.length; i++) {
          var r = rects[i];
          if (x < r.left || x > r.right || y < r.top || y > r.bottom) continue;
          // Of overlapping notes take the shortest, which could not be reached otherwise.
          var size = p.range.toString().length;
          if (!hit || size < hit.size) hit = { id: p.id, size: size, rect: r };
        }
      });
    });
    return hit;
  }

  on(target, "click", function (e) {
    var sel = getSelection();
    if (e.button !== 0 || (sel && !sel.isCollapsed)) return;
    var hit = noteAt(e.clientX, e.clientY);
    send(hit ? { type: "vf:note-click", id: hit.id } : { type: "vf:click-away" });
  });

  // Where each passage begins and ends, for what the viewer draws next to it.
  var lastPlaces = "", placing = 0;
  function places() {
    var list = [];
    placed.forEach(function (p) {
      var a = p.pieces[0].getClientRects(), z = p.pieces[p.pieces.length - 1].getClientRects();
      // No rects: the passage is there but not shown, as in a closed <details>.
      if (a.length && z.length) list.push({ id: p.id, start: rectOf(a[0]), end: rectOf(z[z.length - 1]) });
    });
    var report = JSON.stringify(list);
    if (report !== lastPlaces) send({ type: "vf:places", places: list });
    lastPlaces = report;
  }
  function placeSoon() {
    if (!placing) placing = requestAnimationFrame(function () { placing = 0; places(); });
  }
  on(window, "scroll", placeSoon);
  on(window, "resize", placeSoon);
  on(document, "load", placeSoon);   // images and fonts move the text
  on(document, "toggle", placeSoon); // <details>
  var sizes = new ResizeObserver(placeSoon);

  // Pages that change all the time must not keep us busy: the pause grows with the cost.
  var pending = 0;
  var changes = new MutationObserver(function () {
    ix = null;
    placeSoon();
    if (!notes.length || pending) return;
    pending = setTimeout(function () { pending = 0; anchor(); }, Math.max(300, cost * 10));
  });
  changes.observe(target === window ? document : target, { childList: true, characterData: true, subtree: true });

  // --- selection ---------------------------------------------------------------

  var current = null;   // the message sent for the selection on screen
  var pressed = false;  // while dragging, wait for the end
  var timer = 0;

  function selected() {
    var sel = getSelection();
    return sel && sel.rangeCount && !sel.isCollapsed ? sel.getRangeAt(0) : null;
  }

  function selection() {
    var range = selected();
    var anchor = range && text().describe(range);
    if (!anchor) {
      if (current) send({ type: "vf:selection-cleared" });
      current = null;
      return;
    }
    current = { type: "vf:selection" };
    if (anchor.quote.length > A.MAX_QUOTE) current.tooLong = true;
    else current.anchor = anchor;
    place(range);
  }

  function place(range) {
    current.rect = rectOf(range.getBoundingClientRect());
    send(current);
  }

  function later() {
    clearTimeout(timer);
    if (!pressed) timer = setTimeout(selection, 120);
  }

  on(document, "selectionchange", later);
  on(window, "pointerdown", function () { pressed = true; send({ type: "vf:press", down: true }); });
  ["pointerup", "pointercancel", "pointermove"].forEach(function (type) {
    on(window, type, function (e) {
      // A move with no button held means the release happened where we could not see it.
      if (!pressed || (type === "pointermove" && e.buttons)) return;
      pressed = false;
      send({ type: "vf:press", down: false });
      later();
    });
  });

  var frame = 0;
  function moved() {
    if (!current || frame) return;
    frame = requestAnimationFrame(function () {
      frame = 0;
      var range = selected();
      if (current && range) place(range);
    });
  }
  on(window, "scroll", moved);
  on(window, "resize", moved);

  // --- messages from the viewer --------------------------------------------------

  function receive(msg) {
    switch (msg.type) {
      case "vf:notes":
        notes = (Array.isArray(msg.notes) ? msg.notes : []).map(function (n) {
          return { id: n.id, quote: n.quote, prefix: n.prefix, suffix: n.suffix, state: STATES.indexOf(n.state) < 0 ? "open" : n.state };
        });
        if (msg.style) style = msg.style;
        lastReport = lastPlaces = ""; // always answer a new list
        anchor();
        break;
      case "vf:scroll-to":
        placed.forEach(function (p) { if (p.id === msg.id) A.reveal(p.range, msg.behavior); });
        break;
      case "vf:clear-selection":
        var sel = getSelection();
        if (sel) sel.removeAllRanges();
        break;
    }
  }

  function stop() {
    stopped.abort();
    changes.disconnect();
    sizes.disconnect();
    clearTimeout(timer);
    clearTimeout(pending);
    if (!canHighlight) return;
    STATES.forEach(function (state) { CSS.highlights.delete("vf-" + state); });
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter(function (s) { return s !== sheet; });
  }

  return {
    receive: receive,
    stop: stop,
    highlights: canHighlight,
    // The document is complete: from now on follow the size of the text.
    ready: function () { sizes.observe(root()); },
  };
};
