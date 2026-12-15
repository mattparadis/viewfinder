// What htmx cannot do on its own: the follow switch state, browser notifications, announcements
// for screen readers, and the unseen counter in the tab title. Everything else is htmx attributes in the templates.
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
