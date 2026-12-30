// Annotations inside HTML items. The server injects this file, after anchor.js and marks.js, in the variant of the
// page served to the viewer's iframe (/raw/<id>?annotate=1). The iframe is sandboxed in an opaque
// origin, so the viewer cannot touch its DOM: the two sides talk with postMessage.
//
// SECURITY, for the parent. The pushed page runs its own scripts in this same window: they can forge
// every message below, at any time, with any content. So the parent must
//   - accept a message only if event.source is the contentWindow of the iframe on screen
//     (event.origin is "null" for any sandboxed page: it proves nothing);
//   - treat every field as untrusted: check the types, show strings as text and never as HTML,
//     ignore ids it does not know, clamp rectangles to the iframe;
//   - create a note only after the human wrote and confirmed it in the parent's own UI, which shows
//     the quote: a "vf:selection" is a proposal, never a command.
// In the other direction, the page can read all that is sent here. The parent must send only what is
// needed to find the passages (id, quote, prefix, suffix, state): never the text of the comments.
//
// To the parent:
//   {type: "vf:ready", highlights: bool}      the page is parsed: send "vf:notes". Comes again if the
//                                             iframe reloads. highlights: false if the browser cannot draw them
//   {type: "vf:selection", anchor: {quote, prefix, suffix, section}, rect}   also when it moves (scroll, resize)
//   {type: "vf:selection", tooLong: true, rect}                              over the longest quote accepted
//   {type: "vf:selection-cleared"}
//   {type: "vf:note-click", id}
//   {type: "vf:press", down: bool}            a button or finger goes down or up: a selection may be under way
//   {type: "vf:click-away"}                   a click on no note
//   {type: "vf:escape"}                       the Escape key
//   {type: "vf:anchored", found: [id], missing: [id]}   found in document order; replaces the previous one
//   {type: "vf:places", places: [{id, start: rect, end: rect}]}   first and last line of each note shown;
//                                             comes again when they move (scroll, resize, changes)
// rect is {x, y, width, height} in CSS pixels from the top left corner of the iframe's content.
//
// From the parent:
//   {type: "vf:notes", notes: [{id, quote, prefix, suffix, state}], style}   replaces the previous list
//       state: "open" (default), "resolved" or "active"
//       style: {open: {property: value}, resolved: {…}, active: {…}}, kept until sent again. Only what
//       ::highlight() can use: color, background-color, text-decoration*, text-underline-offset, text-shadow
//   {type: "vf:scroll-to", id, behavior}      behavior: "auto" (default), "smooth", "instant"
//   {type: "vf:clear-selection"}
(function () {
  "use strict";

  var A = globalThis.vfAnchor;
  var vfMarks = globalThis.vfMarks;
  delete globalThis.vfAnchor;
  delete globalThis.vfMarks; // leave the page's globals and DOM as they were
  if (document.currentScript) document.currentScript.remove();
  var parent = window.parent;
  if (parent === window) return; // opened in its own tab

  // Even in an opaque origin, location.origin is that of the URL, the same as the viewer's:
  // another site that frames this page gets nothing.
  var origin = /^https?:/.test(location.protocol) ? location.origin : "*";
  function send(msg) { parent.postMessage(msg, origin); }

  var marks = vfMarks(A, window, function () { return document.body || document.documentElement; }, send);

  window.addEventListener("keydown", function (e) { if (e.key === "Escape") send({ type: "vf:escape" }); }, true);

  window.addEventListener("message", function (e) {
    if (e.source !== parent || !e.data || !/^vf:/.test(e.data.type)) return;
    e.stopImmediatePropagation(); // not for the page's own listeners
    marks.receive(e.data);
  });

  function ready() {
    marks.ready();
    send({ type: "vf:ready", highlights: marks.highlights });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", ready);
  else ready();
})();
