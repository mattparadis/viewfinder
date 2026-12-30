---
name: viewfinder
description: Live, single-user viewer for files pushed by AI agents; a ground station that holds one frame at a time.
colors:
  ground: "#08090b"
  panel: "#111316"
  raised: "#1a1d21"
  raised-2: "#22262b"
  line: "#24282d"
  line-2: "#363b42"
  text: "#e8ebee"
  soft: "#c6cbd0"
  muted: "#959ca4"
  dim: "#7b838c"
  white: "#ffffff"
  signal: "#e8be45"
  signal-ink: "#15130b"
  danger: "#ec6a55"
  chip-image: "#d9583f"
  chip-video: "#5482d6"
  chip-audio: "#3fb3a6"
  chip-pdf: "#e0873a"
  chip-code: "#5aa36b"
  chip-text: "#9aa1a8"
  chip-other: "#5c636b"
typography:
  display:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "30px"
    fontWeight: 330
    lineHeight: 1.15
    letterSpacing: "-0.012em"
  brand:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "18px"
    fontWeight: 300
    lineHeight: 1
    letterSpacing: "0.005em"
  headline:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "21px"
    fontWeight: 450
    lineHeight: 1.2
  title:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "17px"
    fontWeight: 600
    lineHeight: 1.2
  body:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.5
  reading:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.7
  label:
    fontFamily: "Chivo, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 500
    lineHeight: 1
  data:
    fontFamily: "Chivo Mono, ui-monospace, JetBrains Mono, Menlo, monospace"
    fontSize: "12.5px"
    fontWeight: 400
    lineHeight: 1.4
    fontFeature: "tnum"
  data-small:
    fontFamily: "Chivo Mono, ui-monospace, JetBrains Mono, Menlo, monospace"
    fontSize: "11.5px"
    fontWeight: 400
    lineHeight: 1.3
  guide:
    fontFamily: "Chivo Mono, ui-monospace, JetBrains Mono, Menlo, monospace"
    fontSize: "11px"
    fontWeight: 400
    lineHeight: 1
    letterSpacing: "0.12em"
  code:
    fontFamily: "Chivo Mono, ui-monospace, JetBrains Mono, Menlo, monospace"
    fontSize: "13px"
    fontWeight: 400
    lineHeight: 1.55
rounded:
  chip: "2px"
  sm: "4px"
  btn: "7px"
  r: "8px"
  pill: "999px"
spacing:
  xxs: "4px"
  xs: "6px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "24px"
  xxl: "32px"
components:
  button:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.text}"
    typography: "{typography.label}"
    rounded: "{rounded.btn}"
    padding: "0 12px"
    height: "32px"
  button-hover:
    backgroundColor: "{colors.raised-2}"
  button-danger-hover:
    textColor: "{colors.danger}"
  list-entry:
    textColor: "{colors.text}"
    typography: "{typography.body}"
    rounded: "{rounded.r}"
    padding: "9px 12px 10px 32px"
  list-entry-hover:
    backgroundColor: "{colors.raised}"
  list-entry-selected:
    backgroundColor: "{colors.raised}"
  kind-chip:
    backgroundColor: "{colors.chip-other}"
    rounded: "{rounded.chip}"
    size: "9px"
  flag-new:
    backgroundColor: "{colors.signal}"
    textColor: "{colors.signal-ink}"
    typography: "{typography.data-small}"
    rounded: "{rounded.pill}"
    padding: "0 7px"
  version-pill:
    textColor: "{colors.text}"
    typography: "{typography.data-small}"
    rounded: "{rounded.pill}"
    padding: "0 6px"
  item-head:
    backgroundColor: "{colors.ground}"
    padding: "22px 32px 18px"
  sidebar:
    backgroundColor: "{colors.panel}"
    width: "320px"
---

# Design System: viewfinder

## Overview

**Creative North Star: "The Ground Station"**

Agents are probes working somewhere else, and every push is a frame coming down the link. The page is the ground station that receives and holds one frame at a time. The world is a near-black ground with a graphite side panel, a plain technical grotesk for titles and controls, and a monospace reserved for data: ids, times, sizes, versions, filenames. Three instrument marks carry the identity: calibration-target colour chips for each kind of file, reseau corner brackets around the frame on screen, and a faint tick ruler along the top edge of the item head.

The pushed file is the protagonist, so chrome stays quiet and graphite, and the stage beneath the head is plain ground with nothing on it but the file. Exactly one colour speaks for state: signal yellow means new or changed and nothing else. Corners are softly rounded and panels are soft, in the familiar dark developer-tool idiom, but the identity comes from the instrument marks, not from decoration. There is no glow, no gradient fill, no shadow lift.

The system rejects the anonymous all-grey dashboard theme it replaced: grey is the substrate here, never the whole message.

**Key Characteristics:**
- Near-black ground, one graphite panel tone, two raised tones for interaction.
- Chivo for words, Chivo Mono for data, both self-hosted and embedded in the binary.
- Kind chips: small rounded squares, one hue per kind.
- Reseau corner brackets mark the selected entry; a 48px tick ruler tops the head.
- Signal yellow is reserved for "nuovo" and "aggiornato".
- Flat: depth comes from tone and 1px lines, never shadows.

## Colors

A graphite ramp on near-black, a calibration set of mid-saturation kind hues, and one reserved signal yellow.

### Primary
- **Signal Yellow** (#e8be45): the only state colour. Fills the "nuovo" flag (with Signal Ink #15130b text), colours the "aggiornato" field label and value in the item head, tints the truncation warning band (at 10% fill, 25% border, link in full signal), and drives the one-shot flash on a freshly updated item.

### Secondary
- **Calibration Chips**: one hue per kind, shown as a 9px square on each list entry. Image Red (#d9583f), Video Blue (#5482d6), Audio Teal (#3fb3a6), PDF Orange (#e0873a), Code Green (#5aa36b, also HTML), Text Grey (#9aa1a8, also markdown), Other Slate (#5c636b). Code Green doubles as the lit lamp on the "segui" toggle.
- **Danger Coral** (#ec6a55): appears only on hover of the destructive "elimina" button (text, with a 60% coral border).

### Neutral
- **Ground** (#08090b): page, item head and stage background; whole-file code sits directly on it.
- **Panel** (#111316): sidebar, markdown code blocks and table headers, the empty-state command box.
- **Raised** (#1a1d21) and **Raised 2** (#22262b): button fill and its hover; list entry hover and selection; inline code.
- **Line** (#24282d) and **Line 2** (#363b42): structural 1px rules and dividers; button borders, version pill border, tick ruler, scrollbars.
- **Text** (#e8ebee), **Soft** (#c6cbd0), **Muted** (#959ca4), **Dim** (#7b838c): primary text, note and secondary prose, labels and meta, line numbers. **White** (#ffffff) for unseen titles, markdown headings and links, the focus ring, selection and the reseau brackets (at 85%).

- **Pencil Blue** (#7cc4ea, ink #071722): the human's notes and nothing else. Passages are highlighted at 26% (30% of a deeper blue inside HTML items, whose background is unknown), solid when active; also the pins, the open-note count in the list, the comment's border and the primary button of the note editor.

### Named Rules
**The One Signal Rule.** Yellow means new or changed and nothing else. No kind chip, button, link or decoration may be yellow or orange-yellow; if it is not new or updated, it is not yellow.

**The Calibration Rule.** Kind is marked only by the chip colour, a 9px square at radius 2px. Chip hues never tint text, backgrounds or borders of the entry.

## Typography

**Sans Font:** Chivo (variable 100 to 900), fallback system-ui. A plain technical grotesk used at light weights for large titles and medium weights for controls.
**Mono Font:** Chivo Mono (variable), fallback ui-monospace, JetBrains Mono, Menlo. Reserved for data and source code.

### Hierarchy
- **Display** (330, 30px, 1.15, -0.012em): the item title in the head, single line with ellipsis. Markdown h1 uses the same voice at 32px. Drops to 24px and wraps in the narrow layout.
- **Brand** (300, 18px, 1, 0.005em): the lowercase "viewfinder" wordmark in the sidebar bar, 9px after the logo.
- **Empty statement** (300, 24px, 1.3): the one-line message of the empty, deleted and not-found states, in Soft.
- **Headline** (450, 21px, 1.2): markdown h2, with a 1px Line rule under it.
- **Title** (600, 17px, 1.2): markdown h3.
- **Body** (400, 15px, 1.5): UI base size, list entry titles (600 and White when unseen).
- **Reading** (400, 16px, 1.7, max 68ch): rendered markdown, in #dfe3e6.
- **Label** (500, 13px, 1): button text. Field labels (dt) in the head are 13px regular sans in Muted.
- **Data** (Mono 400, 12.5px, 1.4, tabular figures): field values in the head.
- **Data small** (Mono 400, 11.5px, 1.3): list entry meta row: short id, kind, project, version pill, "nuovo" flag, relative time.
- **Guide** (Mono 400, 11px, 0.12em, uppercase): day dividers in the list ("oggi", "ieri", dates), followed by a 1px rule that fills the row.
- **Code** (Mono 400, 13px, 1.55, tab-size 4): whole-file source and plain text; syntax colours from chroma's github-dark style.

### Named Rules
**The Mono Is Data Rule.** Chivo Mono sets only machine values: ids, times, sizes, versions, filenames, source code, day guides. Titles, notes, labels and buttons are always Chivo.

## Layout

A fixed two-column grid: a 320px sidebar and a fluid viewer filling the rest of the viewport (`body` does not scroll; the list and the stage scroll independently). The sidebar is a 60px bar (logo and wordmark left, "notifiche" and "segui" right) over the scrolling list. The viewer is a head (title row with actions right, a wrapping row of labelled data fields with 26px column gap, then the optional note at max 75ch) above the stage, which takes all remaining height and centres the file. Images and video get 24px of padding and fit with `object-fit: contain`; PDF and HTML iframes stretch edge to edge; code and text fill the stage from the top; markdown centres in a 68ch column with 36px/40px padding.

Spacing rhythm is small and dense: 4, 6, 8, 10, 12, 16, 24 and 32px recur; head padding is 22px 32px 18px. The narrow layout (under 800px, or up to 1180px held upright: phones and portrait tablets) gives the item the whole screen: the bar stays on top with an **elenco** button carrying a yellow count of unseen items, and the list becomes a drawer (min(380px, 88vw)) that slides in from the left over a dimmed page. Picking an item, tapping outside or Escape closes it. Head padding drops to 16px 18px 14px and the title wraps; under 480px the wordmark hides and only the logo stays. On coarse pointers buttons grow to 40px. Desktop is the real context.

## Elevation & Depth

Flat. Depth is carried by the tonal steps Ground, Panel, Raised, Raised 2 and by 1px Line borders. There is no box-shadow vocabulary; the only shadow in the stylesheet is the transient zero-blur 4px spread ring of the update flash, which fades to transparent.

### Named Rules
**The No Glow Rule.** Nothing glows: no blurred shadows, no luminous halos, no gradient fills. Emphasis is tone, weight, the signal colour, or an instrument mark.

## Shapes

Soft, consistent rounding: 8px for list entries, code blocks, tables, the empty-state command box and the reseau bracket frame; 7px for buttons; 4px for inline code, images, video and the focus ring; 2px for kind chips; full pills (999px) for the version tag and the "nuovo" flag; circles for the toggle lamp. Borders are always 1px.

Two instrument marks are part of the shape language:
- **Reseau brackets**: on the selected entry, a 1px white (85%) rounded rectangle at 3px outset, masked so only the four corners show (horizontal arms span 24px, vertical arms 16px).
- **Tick ruler**: a 5px band along the top of the item head with a 1px Line 2 tick every 48px.

## Components

### Buttons
Quiet graphite controls that never compete with the file. 32px tall, 0 12px padding, Raised fill, 1px Line 2 border, 7px radius, Label type. Hover: Raised 2 fill, border #474d55. The danger variant ("elimina") is identical at rest and turns coral (text and 60% border) on hover. Focus: 2px white outline at 2px offset. Transitions 0.15s on background, border and colour, removed under reduced motion.

### Logo
`web/static/logo.svg`, also the favicon: a camera viewfinder. A 32-unit Panel tile with 7-unit radius, four rounded corner marks in Text (2.6-unit stroke, round caps, 5.5-unit arms on a 21-unit square) and a solid Signal cross at the centre (8 units, 2.6-unit stroke). The weight is chosen to stay crisp at 16px in a browser tab. Shown at 22px in the bar with a 6px radius and a 1px Line 2 ring, and at 64px at the top of the README. The tile is part of the mark, so it reads on light and dark grounds alike.

### Copy button ("copia")
First in the item head's actions, a standard button whose label says what it copies: "copia" (image as PNG, or raw text), "copia fotogramma" (the video frame on screen), "copia link" (audio, PDF, other). Hidden when the page is not a secure context. Feedback for 1.5s: label "copiato" in Code Green with a 60% green border; on failure "non copiato" in coral for 3s, with the reason in the title.

### Toggle ("segui")
A button carrying a 7px circular lamp before its label: Other Slate when off, Code Green when on; `aria-pressed` mirrors the state.

### List Entry (signature)
Each received item: 8px radius block, 9px 12px 10px 32px padding, kind chip at left 13px, top 15px. Line one is the title (Body, ellipsis); line two is the Data small meta row in Muted, with the short id in Text, an optional version pill (1px Line 2 border, pill radius, "vN"), an optional "nuovo" flag, and the relative time pushed right with tabular figures. States: hover Raised; unseen shows the title at 600 in White plus the "nuovo" flag; selected shows Raised plus reseau brackets and `aria-current="page"`.

### Day Guide
Guide-type label in Muted with a trailing 1px Line rule, 16px above and 6px below, grouping entries by day.

### Item Head
Ground background with the tick ruler on top and a 1px Line rule beneath. Title in Display; actions "grezzo", "scarica", "elimina" as buttons at the right; a definition list of fields (sans Muted label, mono Text value) for progetto, da, aggiornato, creato, file, peso. The "aggiornato" field is entirely Signal Yellow and flashes twice (1.2s ease-out) when the item was just updated, unless reduced motion is set. The note follows in Soft at max 75ch.

### Stage
Plain Ground holding exactly one file. Transparent images sit on a 16px checkerboard (#1b1e22 and #141619). Iframes get a white background so pushed HTML and PDF render as authored.

### Notes
A pin (15px high, 5px radius, mono 10.5px, pencil blue) sits on the top right corner of each highlighted passage, in the gap above the line. The comment opens under it in a 350px card (raised fill, 1px pencil border), or docked below the text on phones, where it also carries the arrows. While writing on a phone the bar and head are hidden and the page shrinks to the space above the keyboard, with the passage in view. The "note" button in the head, joined to previous and next arrows, exists only when there are notes and opens the tray: a panel at the bottom of the viewer, at most 36% high, one row per note, resolved ones struck through at the end. With the tray open no card is shown. "testo cambiato" is in signal yellow, because it means changed.

### Warning Band
Full-width band under the head for truncated or unrenderable text: 10px 32px padding, signal at 10% fill, 1px signal at 25% bottom border, text #f0d78e at 13.5px, link in Signal Yellow.

### Empty, Deleted, Not Found
Centred in the viewer: one Empty statement line in Soft; the empty state adds the push command in a Panel box with 1px Line border and 8px radius.

## Do's and Don'ts

### Do:
- **Do** keep Signal Yellow (#e8be45) exclusive to new and updated states.
- **Do** mark kind only with the 9px calibration chip (radius 2px) using the chip tokens.
- **Do** set every machine value (id, time, size, version, filename) in Chivo Mono with tabular figures, and every word in Chivo.
- **Do** separate surfaces with tone steps (Ground, Panel, Raised, Raised 2) and 1px Line or Line 2 borders.
- **Do** use the reseau corner brackets only for the frame currently on screen.
- **Do** keep the stage plain Ground so the pushed file is the only thing in it.
- **Do** honour `prefers-reduced-motion` by removing the flash and the 0.15s transitions.

### Don't:
- **Don't** add blurred shadows, glows or gradient fills; the system is flat.
- **Don't** introduce a yellow or near-yellow kind chip, accent or link.
- **Don't** tint list entry text or backgrounds with the kind colour.
- **Don't** fetch fonts or assets from a CDN; fonts are self-hosted and embedded.
- **Don't** wrap whole-file code or text in a box; it sits directly on the Ground.
- **Don't** use the all-grey anonymous dashboard look this system replaced: the instrument marks and the signal must stay present.
