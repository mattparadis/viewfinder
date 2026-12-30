<img src="web/static/logo.svg" alt="" width="64" height="64">

# viewfinder

See in your browser the files an AI coding agent (Claude Code, Codex, …) wants to show you but that a
terminal can't display: images, video, audio, PDF, HTML, markdown, code, text.

The agent runs `viewfinder push chart.png --title "p95 latency"`, and the page you keep open in the
browser shows it right away, without reloading. When it regenerates `chart.png` and pushes it again,
the same item is updated in place. A single binary is both the server and the CLI.

It is meant for a machine you reach over SSH: the server listens on localhost only, and you expose it
to your own devices with [Tailscale](https://tailscale.com/) (or any reverse proxy you like).

## Install

Requires Go ≥ 1.25. The binary is self-contained: templates and assets are embedded.

```sh
go install github.com/mattparadis/viewfinder@latest
# or, from a clone:
make install            # → ~/.local/bin/viewfinder
make install-service    # systemd user unit, enabled and started
```

Tell the server the URL you open the page with, so that `push` prints clickable links:

```sh
systemctl --user edit viewfinder
# [Service]
# Environment=VIEWFINDER_PUBLIC_URL=https://<machine>.<tailnet>.ts.net:8443
systemctl --user restart viewfinder
```

If you only reach the machine over SSH, keep user services running after you log out:
`loginctl enable-linger $USER` (once).

Upgrading: `make install` (restarts the service if it is running).

## Expose it with Tailscale

The server listens **only** on `127.0.0.1` and refuses any other address; exposing it is
Tailscale's job:

```sh
tailscale serve --bg --https=8443 http://127.0.0.1:8790
```

The page is then at `https://<machine>.<tailnet>.ts.net:8443`, reachable from your tailnet only.
Browser notifications work because it is HTTPS. Use `--https=443` if that port is free.

## For your agents

Paste this into the agents' `CLAUDE.md` / `AGENTS.md`:

```markdown
## Showing me files

To show me a file I can't see from the terminal (images, video, PDF, HTML), run
`viewfinder push <file> --title "<what it is>"`. Add `--note "..."` for a comment.
For generated output: `command | viewfinder push - --name result.json --title "..."`.
Pushing a file with the same name again updates the item I'm looking at: use the same name for a
new version of the same thing, a different name (or `--new`) for something else.

I can comment on passages of the markdown, HTML, code and text files you push. When I say I left
comments, read them with `viewfinder notes <id>` (the id is the last part of the URL `push` printed;
`viewfinder ls` shows which items have open ones). Fix the file, push it again with the same name,
then close the comments you dealt with: `viewfinder notes resolve <id> <comment>...`.
```

Sandboxed agents (Codex, Claude Code with the sandbox on) must be allowed to reach
`127.0.0.1:8790`: if `push` says the server is not answering, check the sandbox network rules.

## Commands

```
viewfinder serve  [--addr 127.0.0.1:8790] [--keep 168h] [--data DIR] [--public-url URL] [--max-upload 1GiB]
viewfinder push   FILE [--title "..."] [--note "..."] [--new | --update ID]
                  FILE = - reads stdin (needs --name file.ext)
viewfinder ls     [-n 20]
viewfinder notes  ID [--all] [--json]
viewfinder notes  resolve|reopen ID COMMENT...
viewfinder status
viewfinder prune  [-d N] [-n|--dry-run] [-y]
viewfinder rm     ID...
viewfinder version
```

- `push` stores with the item its title (default: the file name), the note, the project (the name of
  the directory it was run from, so you know which agent sent it) and the hostname. It prints the
  item's URL.
- **Updates**: if an item with the same file name, project and host exists, `push` replaces its file
  instead of creating a new item: same id and URL, version + 1, title and note kept unless given.
  `--new` always creates a new item; `--update ID` (or the item's URL) replaces that item's file,
  whatever its name. There is no history: the previous version is gone.
- `notes` prints the open comments you wrote on an item: for each its id, the section, the quoted
  passage, the comment, and whether it was written on an older version. `--all` includes the resolved
  ones, `--json` prints JSON. `resolve` and `reopen` take one or more comment ids. ID can be the item's
  URL. There is no command to write a comment: only you do, in the browser.
- `prune` without `-d` deletes everything; `-d 2` keeps the last 48 hours. It asks for confirmation
  showing how many items and how much space it frees (`-y` skips it); `-n` only shows.
- `ls`, `notes`, `rm`, `prune` and `status` go through the server, so the open page updates; when the server is
  down they work directly on the data directory.
- `--keep` (default 7 days, `0` = never): items not pushed or updated for longer than this are deleted
  at startup and then hourly.

Environment:

| Variable | Purpose | Default |
|---|---|---|
| `VIEWFINDER_URL` | server the CLI talks to | `http://127.0.0.1:8790` |
| `VIEWFINDER_DATA` | data directory (server, and CLI when the server is down) | `$XDG_DATA_HOME/viewfinder` |
| `VIEWFINDER_PUBLIC_URL` | default for `--public-url` | — |

## The page

- History on the left (newest first), the selected item large in the middle. Each item has its own
  URL (`/i/<id>`), a link to the raw file, a download link and a delete button.
- **copia** ("copy") puts the item on the clipboard: images as an image (converted to PNG, the
  only image format browsers can copy), markdown, code, text and HTML as their raw text, a video
  as the frame on screen. Audio, PDF and other files can't go on the web clipboard, so the button
  copies a link to the file instead. The clipboard needs HTTPS or localhost: the Tailscale URL works.
- **segui** ("follow", on by default): every new or updated item is shown as soon as it arrives, even
  if you were looking at an older one. Only its button turns it off; while off, new and updated items
  move to the top of the list marked "nuovo" until you open them. Turning it back on jumps to the newest.
- Updated items carry a `v2`, `v3`… label in the list and "aggiornato" ("updated") with the time in
  the header. If the item on screen is updated, it reloads in place.
- **Notes**: on markdown, HTML, code and text, select a passage and press **annota** ("annotate") to
  comment on it. A number marks each open note and the comment opens next to it; the **note** button
  lists them all, with a button to copy them for an agent. Notes follow their passage when the file is
  updated; if the passage changed they stay in the list as "testo cambiato" ("text changed"). An
  update that arrives while you are writing waits until you are done.
- The tab title counts items that arrived while you weren't looking; the **notifiche** button enables
  browser notifications.
- On a phone, or a tablet held upright, the item takes the whole screen and the list opens from the
  **elenco** ("list") button, which counts the items you haven't seen yet.

Rendering by type:

| Type | Shown as |
|---|---|
| image | `<img>` |
| video | `<video controls autoplay muted>`, with seeking (HTTP range requests) |
| audio | `<audio controls>` |
| PDF | `<iframe>` (the browser's viewer) |
| HTML | `<iframe sandbox="allow-scripts">`, without `allow-same-origin` |
| markdown | GFM (tables, task lists, strikethrough), raw HTML disabled, highlighted code blocks |
| code, JSON, diff | highlighted with chroma |
| other text | plain `<pre>` |
| anything else | download link |

Text files over 2 MB are shown truncated, with a link to the whole file.

The interface is in Italian.

## Data

One directory per item in `~/.local/share/viewfinder/<id>/`, holding the file, a `meta.json` and,
if you commented on it, a `.viewfinder-notes.json`. Comments survive updates and go with the item.
Ids sort by time (`20261215-143205-a3f9`, UTC). `server.json` describes the last server started on
the directory; `status` uses it when the server is down.

## Security

- Listens on loopback only; anyone who can reach the page (your tailnet) can view, push and delete.
- The server serves only files uploaded with `push`, looked up by id: never paths on disk.
- State-changing requests (push, delete, prune, comments) coming from a browser on another origin are
  rejected, so an uploaded HTML page cannot use the API.
- Raw files are served with `X-Content-Type-Options: nosniff` and (except PDFs)
  `Content-Security-Policy: sandbox`, so an HTML or SVG file opened on its own does not run with
  viewfinder's origin.

More in [docs/design.md](docs/design.md); the visual system (colours, type, components) is in [docs/visual-design.md](docs/visual-design.md).

## Development

```sh
make test   # go test ./... (also runs the tests of anchor.js if node is installed)
make vet
make build
```

Dependencies: [goldmark](https://github.com/yuin/goldmark) and
[chroma](https://github.com/alecthomas/chroma). [htmx](https://htmx.org/) 2.0.11 and its SSE extension
2.2.4 are vendored in `web/static/`. No JavaScript build step.

## License

[MIT](LICENSE)

The bundled Chivo and Chivo Mono fonts (`web/static/fonts/`) are under the SIL Open Font License 1.1; their license texts sit next to them.
