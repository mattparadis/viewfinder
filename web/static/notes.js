// The notes the human writes on markdown, HTML, code and text: select a passage, press "annota",
// write. A number marks each open note, the comment opens next to it, and the "note" button in the
// head opens the list of all of them. The text itself is handled by marks.js, in the page or in the
// iframe of HTML items: what comes from an iframe is untrusted (see bridge.js).
(function () {
  "use strict";

  // Highlight colours. The blue pencil: yellow already means new or changed.
  var DARK = {
    open: { "background-color": "rgba(124, 196, 234, .26)" },
    active: { "background-color": "#7cc4ea", color: "#071722" },
  };
  var PAGE = { // over a page with colours of its own
    open: { "background-color": "rgba(60, 160, 215, .3)" },
    active: DARK.active,
  };
  var DRAFT = "draft"; // id of the passage being commented; note ids are 4 hex digits

  // Phones: no room next to the text, so comments dock below it. Same query in style.css.
  var small = matchMedia("(max-width: 800px), (max-height: 500px)");

  var cur = null; // the item on screen

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  function button(text, cls, fn) {
    var b = el("button", "btn " + (cls || ""), text);
    b.type = "button";
    b.addEventListener("click", function () { fn(b); });
    return b;
  }

  function api(method, note, body) {
    return fetch("/api/items/" + cur.id + "/notes" + (note ? "/" + note : ""), {
      method: method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body && JSON.stringify(body),
    }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (data) {
        if (!r.ok) throw new Error(data.error || "errore " + r.status);
        return data;
      });
    }, function () { throw new Error("server non raggiungibile"); });
  }

  // --- item on screen --------------------------------------------------------

  function mount() {
    var art = document.querySelector("#viewer article[data-annotatable]");
    if (cur && cur.art === art) return;
    var old = cur;
    if (old) old.close();
    cur = null;
    document.body.classList.remove("noting");
    if (!art) return;
    var stage = art.querySelector(".stage"), frame = stage.querySelector("iframe"), root = stage.querySelector(".text");
    if (!frame && !root) return;

    var layer = el("div", "notelayer");
    stage.append(layer);
    cur = {
      id: art.dataset.id, rev: +art.dataset.rev, art: art, stage: stage, frame: frame, layer: layer,
      notes: [], order: [], missing: {}, places: {}, active: "", draft: null, ask: null, held: false,
      tray: !!(old && old.id === art.dataset.id && old.tray), // an update keeps the list open
      pop: null, pins: {},
    };
    if (frame) {
      cur.send = function (msg) { frame.contentWindow.postMessage(msg, "*"); }; // opaque origin
      cur.close = function () {};
    } else {
      var me = cur;
      var marks = vfMarks(vfAnchor, root, function () { return root; }, function (msg) { if (cur === me) receive(msg); });
      cur.send = marks.receive;
      cur.close = marks.stop;
      marks.ready();
    }
    art.querySelector("#notesteps").addEventListener("click", function (e) {
      var b = e.target.closest("button");
      if (!b) return;
      if (b.dataset.step) step(+b.dataset.step);
      else { cur.tray = !cur.tray; render(); }
    });
    load();
  }

  function load() {
    var me = cur;
    return api("GET").then(function (data) {
      if (cur !== me) return;
      cur.notes = data.notes;
      cur.title = data.title;
      cur.filename = data.filename;
      if (cur.active && !byId(cur.active)) cur.active = "";
      sync();
    }, function () {}); // the "notes" event or the next visit tries again
  }

  function byId(id) { return cur.notes.find(function (n) { return n.id === id; }); }

  // Open notes in the order of the text; those whose passage changed come last.
  function open() {
    var rank = {};
    cur.order.forEach(function (id, i) { rank[id] = i; });
    function at(n) { return n.id in rank ? rank[n.id] : 1e6; }
    return cur.notes.filter(function (n) { return !n.resolved_at; })
      .sort(function (a, b) { return at(a) - at(b); }); // stable: oldest first among equals
  }

  // Sends the passages to highlight, never the comments: the page in the iframe could read them.
  function sync() {
    var list = cur.notes.filter(function (n) { return !n.resolved_at; });
    if (cur.draft && !cur.draft.id) list = list.concat(Object.assign({ id: DRAFT }, cur.draft.anchor));
    var hot = cur.draft ? cur.draft.id || DRAFT : cur.active;
    cur.send({
      type: "vf:notes",
      notes: list.map(function (n) {
        return { id: n.id, quote: n.quote, prefix: n.prefix, suffix: n.suffix, state: n.id === hot ? "active" : "open" };
      }),
      style: cur.frame ? PAGE : DARK,
    });
    render();
  }

  // --- messages from the text --------------------------------------------------

  function rect(r) {
    var ok = r && ["x", "y", "width", "height"].every(function (k) { return Number.isFinite(r[k]); });
    return ok ? { x: r.x, y: r.y, r: r.x + r.width, b: r.y + r.height } : null;
  }

  function strings(o, keys) {
    var out = {};
    for (var i = 0; i < keys.length; i++) {
      if (typeof o[keys[i]] !== "string") return null;
      out[keys[i]] = o[keys[i]];
    }
    return out;
  }

  function known(ids) {
    return (Array.isArray(ids) ? ids : []).filter(function (id) { return id === DRAFT || byId(id); });
  }

  function receive(msg) {
    switch (msg.type) {
      case "vf:ready":
        sync();
        break;
      case "vf:selection":
        var where = rect(msg.rect);
        if (!where || cur.draft) return;
        var a = msg.anchor && strings(msg.anchor, ["quote", "prefix", "suffix", "section"]);
        cur.ask = a && a.quote.trim() ? { anchor: a, rect: where } : msg.tooLong ? { rect: where } : null;
        showAsk();
        break;
      case "vf:selection-cleared":
        cur.ask = null;
        showAsk();
        break;
      case "vf:note-click":
        if (byId(msg.id) && !cur.draft) activate(msg.id);
        break;
      case "vf:press": // a number under the pointer must not swallow the end of a drag in an
        // iframe. In the page the release bubbles anyway, and this would break clicks on the number.
        cur.layer.classList.toggle("dragging", !!cur.frame && msg.down === true);
        break;
      case "vf:click-away":
        if (cur.active && !cur.draft) activate("");
        break;
      case "vf:escape":
        escape();
        break;
      case "vf:anchored":
        cur.order = known(msg.found);
        cur.missing = {};
        known(msg.missing).forEach(function (id) { cur.missing[id] = true; });
        render();
        break;
      case "vf:places":
        cur.places = {};
        (Array.isArray(msg.places) ? msg.places : []).forEach(function (p) {
          var s = p && rect(p.start), e = p && rect(p.end);
          if (s && e && known([p.id]).length) cur.places[p.id] = { start: s, end: e };
        });
        layout();
        break;
    }
  }

  window.addEventListener("message", function (e) {
    if (!cur || !cur.frame || e.source !== cur.frame.contentWindow || !e.data || typeof e.data !== "object") return;
    receive(e.data);
  });

  // --- actions -------------------------------------------------------------------

  function activate(id, scroll) {
    cur.active = id;
    sync();
    // A docked comment takes room from the text: its passage may have ended up out of view.
    if (id && (scroll || small.matches)) {
      var calm = matchMedia("(prefers-reduced-motion: reduce)").matches;
      cur.send({ type: "vf:scroll-to", id: id, behavior: calm ? "instant" : "smooth" });
    }
  }

  function step(d) {
    if (cur.draft) return;
    var list = open(), i = list.findIndex(function (n) { return n.id === cur.active; });
    if (!list.length) return;
    activate(list[i < 0 ? (d > 0 ? 0 : list.length - 1) : (i + d + list.length) % list.length].id, true);
  }

  function escape() {
    if (cur.draft) { if (!dirty() || confirm("Buttare il commento che stai scrivendo?")) endDraft(); }
    else if (cur.active) activate("");
    else if (cur.tray) { cur.tray = false; render(); }
  }

  function change(b, method, id, body) {
    var me = cur;
    b.disabled = true;
    api(method, id, body).then(function () {
      if (cur !== me) return;
      if (cur.active === id) cur.active = "";
      return load();
    }).catch(function (err) {
      b.disabled = false;
      b.classList.add("err");
      b.textContent = "non riuscito";
      b.title = err.message;
    });
  }

  function dirty() {
    var d = cur && cur.draft;
    return !!d && d.area.value.trim() !== (d.id ? byId(d.id) || { text: "" } : { text: "" }).text;
  }

  // Writes a new comment on a passage, or changes one.
  function write(anchor, note) {
    var box = el("div", "notecard write"), area = el("textarea"), msg = el("p", "notemsg"), row = el("div", "acts");
    var d = { anchor: anchor, id: note ? note.id : "", area: area, box: box };
    msg.setAttribute("role", "status");
    msg.hidden = true;
    area.placeholder = "Cosa va cambiato?";
    area.setAttribute("aria-label", "Commento");
    area.maxLength = 4000;
    area.value = note ? note.text : "";
    var save = button("salva", "pen", function () {
      var me = cur;
      save.disabled = true;
      var text = area.value;
      (note ? api("PATCH", note.id, { text: text })
            : api("POST", "", Object.assign({ text: text, rev: cur.rev }, anchor))
      ).then(function (saved) {
        if (cur !== me) return;
        cur.active = saved.id;
        cur.notes = cur.notes.filter(function (n) { return n.id !== saved.id; }).concat(saved);
        endDraft();
      }, function (err) {
        save.disabled = false;
        msg.textContent = "Commento non salvato: " + err.message + ".";
        msg.hidden = false;
      });
    });
    function check() { save.disabled = !area.value.trim(); }
    area.addEventListener("input", check);
    area.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !save.disabled) save.click();
    });
    check();
    row.append(save, button("annulla", "", function () { endDraft(); }));
    if (!note) box.append(el("p", "q", "«" + short(anchor.quote) + "»"));
    box.append(area, msg, row);
    d.lost = el("p", "notemsg", "Questa frase si ripete identica: selezionane una parte più lunga per ritrovarla dopo un aggiornamento.");
    d.lost.hidden = true;
    row.before(d.lost);

    cur.draft = d;
    cur.active = "";
    cur.ask = null;
    showAsk();
    cur.send({ type: "vf:clear-selection" });
    sync();
    area.focus({ preventScroll: true });
    showPassage();
  }

  // Keeps the passage in view while its comment is being written.
  function showPassage() {
    if (cur && cur.draft && (small.matches || document.body.style.height)) {
      cur.send({ type: "vf:scroll-to", id: cur.draft.id || DRAFT, behavior: "instant" });
    }
  }

  // The on-screen keyboard covers the page without resizing it: shrink the page to what is left.
  function fitKeyboard() {
    var v = window.visualViewport, body = document.body;
    var up = !!cur && !!cur.draft && v.scale < 1.05 && window.innerHeight - v.height > 120;
    var height = up ? Math.floor(v.height) + "px" : "", top = up ? Math.round(v.offsetTop) + "px" : "";
    if (body.style.height === height && body.style.top === top) return;
    var resized = body.style.height !== height;
    body.style.height = height;
    body.style.position = up ? "relative" : "";
    body.style.top = top; // iOS slides the page up to show the field
    if (!cur) return;
    layout();
    if (resized) requestAnimationFrame(showPassage); // an iframe learns its new size at the next frame
  }

  function endDraft() {
    var held = cur.held;
    cur.draft = null;
    cur.held = false;
    sync();
    fitKeyboard();
    if (held) htmx.trigger(vf.following ? "#follower" : cur.art, vf.following ? "vf:jump" : "vf:check");
  }

  function short(s) {
    s = s.replace(/\s+/g, " ").trim();
    return s.length > 160 ? s.slice(0, 159) + "…" : s;
  }

  function copyAll(b) {
    var list = open();
    var text = "Commenti su «" + cur.title + "» (" + cur.filename + ", " + cur.id + ")\n\n" + list.map(function (n, i) {
      return (i + 1) + ". [" + n.id + "]" + (n.section ? " " + n.section : "") + "\n" +
        n.quote.trim().split("\n").map(function (l) { return "> " + l; }).join("\n") + "\n" + n.text;
    }).join("\n\n") + "\n\nQuando sono sistemati: viewfinder notes resolve " + cur.id + " " + list.map(function (n) { return n.id; }).join(" ") + "\n";
    navigator.clipboard.writeText(text).then(function () { b.textContent = "copiato"; }, function () { b.textContent = "non copiato"; })
      .then(function () { setTimeout(function () { b.textContent = "copia note"; }, 1500); });
  }

  // --- drawing ---------------------------------------------------------------------

  function acts(n, all) {
    var row = el("div", "acts");
    row.append(button(n.resolved_at ? "riapri" : "risolvi", "bare", function (b) { change(b, "PATCH", n.id, { resolved: !n.resolved_at }); }));
    if (all) {
      row.append(button("modifica", "bare", function () { write(n, n); }), button("elimina", "bare", function (b) {
        if (confirm("Eliminare questa nota?")) change(b, "DELETE", n.id);
      }));
    }
    return row;
  }

  function lost(n) { return !n.resolved_at && cur.missing[n.id]; }

  function render() {
    var list = open(), done = cur.notes.filter(function (n) { return n.resolved_at; });
    var steps = cur.art.querySelector("#notesteps"), btn = steps.querySelector("#notesbtn");
    if (!cur.notes.length) cur.tray = false;
    steps.hidden = !cur.notes.length;
    btn.querySelector("b").textContent = list.length;
    btn.setAttribute("aria-expanded", cur.tray);
    steps.querySelectorAll("[data-step]").forEach(function (b) { b.disabled = !list.length; });

    // numbers on the text
    var focused = cur.layer.contains(document.activeElement) && document.activeElement.dataset.note;
    Object.keys(cur.pins).forEach(function (id) { cur.pins[id].remove(); });
    cur.pins = {};
    list.forEach(function (n, i) {
      var p = el("button", "pin", i + 1);
      p.type = "button";
      p.dataset.note = n.id;
      p.setAttribute("aria-label", "nota " + (i + 1) + ": " + short(n.text));
      p.addEventListener("click", function () { if (!cur.draft) activate(cur.active === n.id ? "" : n.id); });
      cur.pins[n.id] = p;
      cur.layer.append(p);
      if (focused === n.id) p.focus({ preventScroll: true });
    });

    // the comment next to its passage; with the list open the row already shows it
    var pop = null, n = cur.active && byId(cur.active);
    if (cur.draft) {
      pop = cur.draft.box; // kept as it is: someone is typing in it
      cur.draft.lost.hidden = !cur.missing[DRAFT];
    } else if (n && !cur.tray) {
      pop = el("div", "notecard");
      var top = el("p", "top");
      top.append(el("span", "num", list.indexOf(n) + 1), el("span", "sec", n.section));
      if (lost(n)) top.append(el("span", "lost", "testo cambiato"));
      pop.append(top);
      if (lost(n)) pop.append(el("p", "q", "«" + short(n.quote) + "»"));
      var row = acts(n, true);
      row.append(button("chiudi", "bare", function () { activate(""); }));
      if (small.matches && list.length > 1) { // there the head has no arrows
        [-1, 1].forEach(function (d) {
          var b = cur.art.querySelector('[data-step="' + d + '"]').cloneNode(true);
          b.classList.add("bare");
          b.addEventListener("click", function () { step(d); });
          row.append(b);
        });
      }
      pop.append(el("p", "body", n.text), row);
    }
    var home = small.matches ? cur.art : cur.layer;
    if (cur.pop !== pop && cur.pop) cur.pop.remove();
    if (pop && pop.parentNode !== home) home.append(pop);
    cur.pop = pop;
    document.body.classList.toggle("noting", !!cur.draft);
    drawTray(list, done);
    layout();
  }

  function drawTray(list, done) {
    var tray = cur.art.querySelector("#notestray"), scroll = tray.scrollTop;
    var was = tray.contains(document.activeElement) && document.activeElement.closest("[data-note]");
    var focus = was && was.dataset.note;
    tray.hidden = !cur.tray;
    tray.replaceChildren();
    if (!cur.tray) return;
    var head = el("div", "trayhead");
    head.append(el("span", "", (list.length === 1 ? "1 aperta" : list.length + " aperte") +
      (done.length ? ", " + (done.length === 1 ? "1 risolta" : done.length + " risolte") : "")));
    if (list.length && navigator.clipboard && window.isSecureContext) head.append(button("copia note", "bare", copyAll));
    head.append(button("chiudi", "bare", function () { cur.tray = false; render(); cur.art.querySelector("#notesbtn").focus(); }));
    tray.append(head);
    list.concat(done).forEach(function (n, i) {
      var on = n.id === cur.active, row = el("div", "noterow" + (on ? " on" : "") + (n.resolved_at ? " done" : ""));
      row.dataset.note = n.id;
      var go = el("button", "go");
      go.type = "button";
      var body = el("span", "body");
      if (lost(n)) body.append(el("span", "lost", "testo cambiato: "));
      body.append(n.text);
      go.append(el("span", "num", n.resolved_at ? "" : i + 1), el("span", "q", "«" + short(n.quote) + "»"), body);
      go.addEventListener("click", function () { if (!cur.draft && !n.resolved_at) activate(n.id, true); });
      if (n.resolved_at) go.disabled = true;
      row.append(go, acts(n, on || n.resolved_at));
      tray.append(row);
      if (focus === n.id) go.focus({ preventScroll: true });
    });
    tray.scrollTop = scroll;
    var sel = tray.querySelector(".on");
    if (sel) {
      var top = sel.offsetTop - tray.offsetTop - head.offsetHeight, low = sel.offsetTop - tray.offsetTop + sel.offsetHeight - tray.clientHeight;
      tray.scrollTop = Math.max(low, Math.min(top, tray.scrollTop));
    }
  }

  // From the coordinates of the text's window to those of the layer, which scrolls with the text in
  // the page and stays still over an iframe.
  function shift() {
    var o = cur.layer.getBoundingClientRect(), s = cur.stage.getBoundingClientRect();
    var f = cur.frame ? cur.frame.getBoundingClientRect() : { left: 0, top: 0 };
    return {
      x: f.left - o.left, y: f.top - o.top,
      left: s.left - o.left, top: s.top - o.top,
      right: s.left - o.left + cur.stage.clientWidth, bottom: s.top - o.top + cur.stage.clientHeight,
    };
  }

  function put(box, x, y) {
    box.style.left = Math.round(x) + "px";
    box.style.top = Math.round(y) + "px";
  }

  function layout() {
    var at = shift();
    Object.keys(cur.pins).forEach(function (id) {
      var p = cur.places[id], pin = cur.pins[id];
      var x = p && Math.min(at.x + p.end.r - 9, at.right - 22), y = p && at.y + p.end.y - 12;
      // Over an iframe nothing clips what scrolled out of it.
      pin.hidden = !p || (!!cur.frame && (y < at.top - 4 || y > at.bottom - 12 || x < at.left));
      if (!pin.hidden) put(pin, x, y);
    });
    var pop = cur.pop;
    if (!pop || pop.parentNode !== cur.layer) return; // docked ones are placed by the style sheet
    var where = cur.places[cur.draft ? cur.draft.id || DRAFT : cur.active];
    if (!where) return put(pop, at.left + 16, at.top + 16);
    var h = pop.offsetHeight, w = pop.offsetWidth;
    var x = Math.max(at.left + 12, Math.min(at.x + where.end.x, at.right - w - 12));
    var below = at.y + where.end.b + 10, above = at.y + where.start.y - h - 10;
    var y = below + h > at.bottom && above > at.top ? above : below;
    if (cur.frame || cur.draft) y = Math.max(at.top + 8, Math.min(y, at.bottom - h - 8)); // never out of sight
    put(pop, x, y);
  }

  function showAsk() {
    var old = cur.layer.querySelector(".ask");
    if (!cur.ask) { if (old) old.remove(); return; }
    var b = old;
    if (!b) {
      b = button("annota", "pen ask", function () { if (cur.ask && cur.ask.anchor) write(cur.ask.anchor); });
      b.addEventListener("mousedown", function (e) { e.preventDefault(); }); // keep the selection
      cur.layer.append(b);
    }
    b.disabled = !cur.ask.anchor;
    b.textContent = cur.ask.anchor ? "annota" : "selezione troppo lunga";
    if (small.matches) return; // fixed at the bottom, away from the handles and menu of the selection
    var at = shift(), r = cur.ask.rect;
    put(b, Math.max(at.left + 8, Math.min(at.x + r.r - 40, at.right - b.offsetWidth - 8)),
      Math.max(at.top + 8, Math.min(at.y + r.b + 8, at.bottom - b.offsetHeight - 8)));
  }

  // --- page events --------------------------------------------------------------------

  document.addEventListener("DOMContentLoaded", mount);
  document.addEventListener("htmx:afterSettle", mount);
  window.addEventListener("resize", function () { if (cur) layout(); });
  small.addEventListener("change", function () { if (cur) { render(); showAsk(); } });
  if (window.visualViewport) {
    visualViewport.addEventListener("resize", fitKeyboard);
    visualViewport.addEventListener("scroll", fitKeyboard);
  }

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && cur && !document.body.classList.contains("list-open")) escape();
  });

  // What arrives while a comment is being written waits, or it would take the comment away with the
  // item. It is shown when the comment is saved or dropped.
  document.addEventListener("htmx:beforeRequest", function (e) {
    if (!cur || !cur.draft || !e.detail.target || e.detail.target.id !== "viewer") return;
    var from = e.detail.elt;
    if (from.id === "follower" || from === cur.art) {
      e.preventDefault();
      cur.held = true;
      htmx.trigger("#list", "vf:refresh");
    } else if (dirty() && !confirm("Il commento non è salvato. Cambiare elemento lo stesso?")) {
      e.preventDefault();
    }
  });
  window.addEventListener("beforeunload", function (e) { if (dirty()) e.preventDefault(); });

  document.addEventListener("htmx:sseOpen", function (e) {
    if (cur) load(); // events may have been missed
    var src = e.detail.source;
    if (src._vfNotes) return;
    src._vfNotes = true;
    src.addEventListener("notes", function (ev) {
      try { if (cur && JSON.parse(ev.data).id === cur.id) load(); } catch (_) {}
    });
  });
})();
