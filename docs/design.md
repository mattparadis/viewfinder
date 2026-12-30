# Design notes

Decisions behind viewfinder that are not obvious from the code.

## Constraints

- Go, no CGO, one binary that is both server and CLI.
- Few dependencies, each with a reason: goldmark (markdown) and chroma (highlighting). Routing is
  `net/http` (method and path patterns), flags are the standard `flag` package.
- Pages are `html/template` + htmx, vendored and embedded with `go:embed`. No JavaScript build step.

## Layout

```
main.go                 version, wiring
internal/store          items on disk: one directory per item + meta.json + notes
internal/media          MIME detection and "kind" (image, video, … code, text, other)
internal/render         markdown / code / text → HTML
internal/server         page, raw files, SSE, JSON API, periodic cleanup
internal/cli            commands; talks to the server, or to the data directory when it is down
internal/api            JSON types shared by server and CLI
internal/format         sizes, relative times
web/                    templates and static assets (embedded)
```

## Storage

- The filesystem is the only source of truth: the store re-reads directories on every request.
  With a week of items this is fast, and it can never drift from what is on disk.
- Ids are `YYYYMMDD-HHMMSS-xxxx` (UTC, 4 random hex): readable and sortable. The list is ordered by
  `created_at`, which is more precise than the id.
- Uploads are streamed to `DATA/.tmp/`, then the directory is renamed into place: a half-written item
  is never visible. Deletion renames out of sight first, then removes.
- `viewed_at` in `meta.json` is set the first time an item is shown (and cleared by an update): it drives the "unseen" mark (the yellow "nuovo" pill), so
  the mark is right even for items pushed while no page was open, and from any device.

## Updates

- No history: an update replaces the file, keeps the id (so URLs stay valid), bumps `version` and
  sets `updated_at`. Title and note change only when given; a default title (the file name) follows
  a new file name.
- `POST /api/items` looks for the most recently active item with the same file name, project and
  host and updates it; the field `new=1` skips the lookup. `PUT /api/items/{id}` updates by id.
  The lookup happens on the server, so it sees the same sanitized name the store uses.
- The new file is renamed next to the old one and then onto its name, so a reader sees either the
  old or the new file, never a partial one.
- "Activity" is `updated_at`, or `created_at` for items never updated: it orders the list and drives
  retention (`--keep`, `prune -d`), so an item updated today survives even if created long ago.
- Raw URLs carry the version (`/raw/<id>?v=3`): raw files are cached by the browser, and the version
  makes an update a different URL.

## Notes

Comments the human writes on a passage of an item, for the agent that pushed it. Called "commenti" in
the interface, to keep them apart from the `--note` of a push.

- Only the human writes them, in the page. The CLI reads, resolves and reopens; it has no command to
  add or edit one.
- Markdown, HTML, code and text only: a note is tied to text.
- They live in `.viewfinder-notes.json` in the item's directory, written like `meta.json` (temporary file and
  rename) under the same lock, so notes and updates cannot overwrite each other. The name is
  reserved: a pushed file cannot take it. An unreadable notes file is an error, never overwritten.
- `open_notes` in `meta.json` is a copy of the open count, so that the list needs no extra file per
  item. The notes file is written first; if a crash falls in between, the count is wrong until the next change.
- Notes do not touch `updated_at`: they do not reorder the list or delay expiry.
- A note records the version it was written on (`rev`). The page sends the version it was showing,
  which may already be older than the current one.

### Anchoring

- A note stores the quote, some context before and after, and the nearest heading; not a position,
  which would break at the first edit. `web/static/anchor.js` finds the quote again in the rendered text.
- Matching ignores differences in white space, and block boundaries count as white space. Anything
  else changed inside the quote loses it: the note stays, marked as not found.
- Repeated quotes are told apart by context: 40 characters, up to 200 when 40 are not enough. When
  that does not single one out, or a short quote is found once but in another context, the answer is
  "not found" rather than a guess.
- Text goes in reading order and skips scripts, styles, chroma's line numbers and anything marked
  `data-vf-ignore`.

### HTML items

- The iframe is sandboxed in an opaque origin, so the page around it cannot see its text. The server
  injects `anchor.js`, `marks.js` (highlights and selection, the same code the page uses for
  markdown, code and text) and `bridge.js` in a variant of the file, `/raw/<id>?annotate=1`, used only by
  the viewer; they talk with the page through `postMessage` (messages listed at the top of `bridge.js`).
  The stored file, the plain raw URL and downloads are unchanged, and so is the sandbox.
- The script is inline and goes right after the doctype: before it would trigger quirks mode, after a
  CSP set with `<meta>` it could be blocked. It removes its own element. UTF-16 files are served without it.
- Highlights use the CSS Custom Highlight API and a constructed stylesheet: no element is added to the
  page, and its CSP does not apply. The colours come from the viewer.
- The variant is cached with an ETag that includes a hash of the scripts, so an upgrade of viewfinder
  does not leave an old bridge in the browser.
- The pushed page can forge every message. The viewer checks `event.source`, treats all fields as
  untrusted text, and creates a note only after the human confirms it in the viewer's own interface.
  The page gets what is needed to find the quotes, never the text of the comments.

## Follow mode

- On by default. With follow on, clicking an old item shows it, but the next push still brings the
  newest to the center. Only the button turns it off; the state survives reloads (localStorage).
- htmx does the work through trigger filters, `hx-trigger="sse:added[vf.following]"` on a hidden
  element that fetches `/latest`; the list refreshes on `sse:added[!vf.following]`.
- Fragments for the viewer carry the list as an out-of-band swap, so the selection and unseen marks stay in
  sync with what is shown.
- An `updated` event behaves like `added` for follow mode: the updated item moves to the top and,
  with follow on, to the center.
- The item on screen asks `/i/{id}/check?v=N` on every `deleted` event, and on `updated` when follow
  is off: 204 if unchanged, the new version if it was updated (it reloads in place), and if it was
  deleted the newest item (follow on) or an "item deleted" notice.
- The selected entry in the list never shows the unseen mark: it is on screen, even if the list
  response races the viewer's.
- `web/static/app.js` covers only what htmx cannot: browser notifications, the unseen counter in the
  tab title (Page Visibility API) and persisting the follow state.

## Server-Sent Events

- `GET /events` sends `added` and `updated` (the item's metadata), `deleted` (a list of ids, so a
  prune is one event) and `notes` (item id and open count, when a note is written, changed or
  deleted). A ping every 30 s keeps proxies such as `tailscale serve` from closing idle streams.
- The HTTP server has only a `ReadHeaderTimeout`: read/write timeouts would cut SSE streams and large
  uploads.
- On shutdown the hub closes every subscription, so open streams don't hold the server up.

## CLI

- `prune` asks the server for a dry run, asks for confirmation, then sends the same cutoff
  (`before`) computed before asking: an item pushed while you read the prompt is kept.
- `-d N` is a rolling N×24h window, like `--keep`.
- When the server URL is local and nothing listens there, `ls`, `notes`, `rm`, `prune` and `status` open the
  data directory directly. `status` then reports the retention from `server.json`.
- Flags may come after the positional argument (`push FILE --title x`): the parser resumes after it.

## Security

- The server refuses to listen on a non-loopback address; exposure is left to Tailscale.
- `http.CrossOriginProtection` guards state-changing routes. Browsers send `Sec-Fetch-Site`, so a
  pushed HTML page (sandboxed, opaque origin) cannot push or delete; the CLI sends neither
  `Sec-Fetch-Site` nor `Origin` and passes.
- Raw files get `Content-Security-Policy: sandbox allow-scripts`, so HTML or SVG opened in its own
  tab runs in an opaque origin. PDFs are exempt because Chromium refuses to render them in a sandbox.
- Markdown is rendered with goldmark's default of escaping raw HTML. Code blocks use a small
  custom node renderer that calls chroma (instead of goldmark-highlighting, never released as v2).
- Rendering of text is capped at 2 MB to keep the browser responsive.
