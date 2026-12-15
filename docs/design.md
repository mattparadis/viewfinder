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
internal/store          items on disk: one directory per item + meta.json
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
- `viewed_at` in `meta.json` is set the first time an item is shown: it drives the "unseen" dot, so
  the dot is right even for items pushed while no page was open, and from any device.

## Follow mode

- On by default. With follow on, clicking an old item shows it, but the next push still brings the
  newest to the center. Only the button turns it off; the state survives reloads (localStorage).
- htmx does the work through trigger filters, `hx-trigger="sse:added[vf.following]"` on a hidden
  element that fetches `/latest`; the list refreshes on `sse:added[!vf.following]`.
- Fragments for the viewer carry the list as an out-of-band swap, so the selection and dots stay in
  sync with what is shown.
- The item on screen asks `/i/{id}/gone` on every `deleted` event: 204 if it still exists, otherwise
  the newest item (follow on) or an "item deleted" notice.
- `web/static/app.js` covers only what htmx cannot: browser notifications, the unseen counter in the
  tab title (Page Visibility API) and persisting the follow state.

## Server-Sent Events

- `GET /events` sends `added` (the item's metadata) and `deleted` (a list of ids, so a prune is one
  event). A ping every 30 s keeps proxies such as `tailscale serve` from closing idle streams.
- The HTTP server has only a `ReadHeaderTimeout`: read/write timeouts would cut SSE streams and large
  uploads.
- On shutdown the hub closes every subscription, so open streams don't hold the server up.

## CLI

- `prune` asks the server for a dry run, asks for confirmation, then sends the same cutoff
  (`before`) computed before asking: an item pushed while you read the prompt is kept.
- `-d N` is a rolling N×24h window, like `--keep`.
- When the server URL is local and nothing listens there, `ls`, `rm`, `prune` and `status` open the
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
