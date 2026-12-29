// What htmx cannot do on its own: the follow switch state, browser notifications, screen-reader
// announcements, the copy button, and the unseen counter in the tab title. Everything else is htmx attributes in the templates.
(function () {
  "use strict";

  var KEY = "viewfinder.follow";

  // Read by the hx-trigger filters and hx-vals in the templates.
  window.vf = {
    get following() { return localStorage.getItem(KEY) !== "off"; },
    current: function () {
      var el = document.querySelector("#viewer [data-id]");
      return el ? el.dataset.id : "";
    },
  };

  var baseTitle = document.title;
  var unseen = 0;

  function setTitle() {
    document.title = unseen ? "(" + unseen + ") " + baseTitle : baseTitle;
  }

  function showFollow(btn) {
    var on = vf.following;
    btn.classList.toggle("on", on);
    btn.setAttribute("aria-pressed", on);
    btn.title = on
      ? "Segui attivo: ogni nuovo elemento viene mostrato subito. Clicca per disattivare."
      : "Segui disattivato: i nuovi elementi compaiono solo nella lista. Clicca per attivare.";
  }

  function notify(item, updated) {
    if (!("Notification" in window) || Notification.permission !== "granted") return;
    var body = updated ? "aggiornato (v" + item.version + ")" : "";
    if (item.project) body += (body ? " · " : "") + "da " + item.project;
    var n = new Notification(item.title, {
      body: body,
      tag: "viewfinder-" + item.id,
    });
    n.onclick = function () { window.focus(); n.close(); };
  }

  // Tells screen readers what arrived, since the page changes on its own.
  function announce(ev) {
    var box = document.getElementById("announce");
    if (!box) return;
    try {
      var item = JSON.parse(ev.data);
      box.textContent = (ev.type === "updated" ? "aggiornato: " + item.title + ", v" + item.version : "nuovo: " + item.title);
    } catch (_) {}
  }

  document.addEventListener("DOMContentLoaded", function () {
    var follow = document.getElementById("follow");
    showFollow(follow);
    follow.addEventListener("click", function () {
      var on = !vf.following;
      localStorage.setItem(KEY, on ? "on" : "off");
      showFollow(follow);
      if (on) htmx.trigger("#follower", "vf:jump");
    });

    var bell = document.getElementById("notify");
    if ("Notification" in window && Notification.permission === "default") {
      bell.hidden = false;
      bell.addEventListener("click", function () {
        Notification.requestPermission().then(function () {
          bell.hidden = Notification.permission !== "default";
        });
      });
    }
  });

  // --- copy button -------------------------------------------------------
  // The web clipboard holds text and PNG images only: images are converted to PNG, a video
  // gives the frame on screen, and kinds with no clipboard form (audio, PDF, other) give a link.

  function canvasPNG(source, w, h) {
    var c = document.createElement("canvas");
    c.width = w;
    c.height = h;
    c.getContext("2d").drawImage(source, 0, 0, w, h);
    return new Promise(function (ok, fail) {
      c.toBlob(function (b) { b ? ok(b) : fail(new Error("conversione non riuscita")); }, "image/png");
    });
  }

  function fetchOK(src) {
    return fetch(src).then(function (r) {
      if (!r.ok) throw new Error("file non disponibile (" + r.status + ")");
      return r;
    });
  }

  function imagePNG(src) {
    return fetchOK(src).then(function (r) { return r.blob(); }).then(function (blob) {
      if (blob.type === "image/png") return blob;
      var url = URL.createObjectURL(blob);
      var img = new Image();
      img.src = url;
      return img.decode().then(function () {
        return canvasPNG(img, img.naturalWidth || 1024, img.naturalHeight || 1024);
      }).finally(function () { URL.revokeObjectURL(url); });
    });
  }

  function framePNG() {
    var v = document.querySelector("#viewer video");
    if (!v || !v.videoWidth) return Promise.reject(new Error("video non ancora pronto"));
    return canvasPNG(v, v.videoWidth, v.videoHeight);
  }

  function textBlob(src) {
    return fetchOK(src).then(function (r) { return r.text(); }).then(function (t) {
      return new Blob([t], { type: "text/plain" });
    });
  }

  // The blob promise goes straight into ClipboardItem, so the write starts within the click.
  function copyBlob(type, promise) {
    if (window.ClipboardItem) {
      var data = {};
      data[type] = promise;
      return navigator.clipboard.write([new ClipboardItem(data)]);
    }
    if (type !== "text/plain") return Promise.reject(new Error("il browser non copia immagini"));
    return promise.then(function (b) { return b.text(); }).then(function (t) { return navigator.clipboard.writeText(t); });
  }

  function copy(btn) {
    var src = btn.dataset.src;
    switch (btn.dataset.copy) {
      case "image": return copyBlob("image/png", imagePNG(src));
      case "frame": return copyBlob("image/png", framePNG());
      case "text": return copyBlob("text/plain", textBlob(src));
    }
    return navigator.clipboard.writeText(new URL(src, location.href).href);
  }

  function feedback(btn, ok, msg) {
    if (!btn.dataset.label) btn.dataset.label = btn.textContent;
    clearTimeout(btn._t);
    btn.classList.toggle("ok", ok);
    btn.classList.toggle("err", !ok);
    btn.textContent = ok ? "copiato" : "non copiato";
    if (msg) btn.title = msg;
    btn._t = setTimeout(function () {
      btn.textContent = btn.dataset.label;
      btn.classList.remove("ok", "err");
    }, ok ? 1500 : 3000);
  }

  // The clipboard needs a secure context (https or localhost): without it the button stays hidden.
  function showCopy() {
    if (!navigator.clipboard || !window.isSecureContext) return;
    document.querySelectorAll("#viewer .copy[hidden]").forEach(function (b) { b.hidden = false; });
  }
  document.addEventListener("DOMContentLoaded", showCopy);
  document.addEventListener("htmx:afterSettle", showCopy);

  document.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest("#viewer .copy");
    if (!btn) return;
    copy(btn).then(
      function () { feedback(btn, true); },
      function (err) { feedback(btn, false, "Copia non riuscita: " + (err && err.message || err)); }
    );
  });

  // --- list drawer (phones and upright tablets) ----------------------------
  // In the narrow layout the list is a drawer: the button opens it, picking an item, tapping
  // outside or Escape closes it. The button counts the unseen items it hides.

  function setList(open) {
    var btn = document.getElementById("listbtn");
    document.body.classList.toggle("list-open", open);
    if (btn) btn.setAttribute("aria-expanded", open ? "true" : "false");
  }

  function updateCount() {
    var badge = document.querySelector("#listbtn .count");
    if (!badge) return;
    var n = document.querySelectorAll("#list .entry.unseen").length;
    badge.hidden = n === 0;
    badge.textContent = n;
  }
  document.addEventListener("DOMContentLoaded", updateCount);
  document.addEventListener("htmx:afterSettle", updateCount);
  document.addEventListener("htmx:oobAfterSwap", updateCount);

  document.addEventListener("click", function (e) {
    if (!e.target.closest) return;
    if (e.target.closest("#listbtn")) {
      setList(!document.body.classList.contains("list-open"));
      return;
    }
    if (!document.body.classList.contains("list-open")) return;
    if (e.target.closest("#list .entry")) {
      setList(false); // htmx still loads the item
    } else if (!e.target.closest("#list, .bar")) {
      e.preventDefault(); // a tap on the dimmed page only closes the drawer
      e.stopPropagation();
      setList(false);
    }
  }, true);

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && document.body.classList.contains("list-open")) setList(false);
  });

  document.addEventListener("visibilitychange", function () {
    if (!document.hidden && unseen) {
      unseen = 0;
      setTitle();
    }
  });

  // htmx:sseOpen fires on every (re)connection, with the EventSource in detail.source.
  var connected = false;
  document.addEventListener("htmx:sseOpen", function (e) {
    var src = e.detail.source;
    if (connected) htmx.trigger("#list", "vf:refresh"); // we may have missed events meanwhile
    connected = true;
    if (src._vf) return;
    src._vf = true;
    function arrived(ev) {
      announce(ev);
      if (!document.hidden) return;
      unseen++;
      setTitle();
      try { notify(JSON.parse(ev.data), ev.type === "updated"); } catch (_) {}
    }
    src.addEventListener("added", arrived);
    src.addEventListener("updated", arrived);
  });
})();
