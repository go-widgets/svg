# go-widgets/svg

[![CI](https://github.com/go-widgets/svg/actions/workflows/ci.yml/badge.svg)](https://github.com/go-widgets/svg/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/go-widgets/svg?display_name=tag&sort=semver&color=0d9488)](https://github.com/go-widgets/svg/releases)
[![pkg.go.dev](https://img.shields.io/badge/pkg.go.dev-svg-007d9c?logo=go&logoColor=white)](https://pkg.go.dev/github.com/go-widgets/svg)
![coverage](https://img.shields.io/badge/coverage-100%25-1a7f37)
[![gallery](https://img.shields.io/badge/live-gallery-14b8a6)](https://go-widgets.github.io/svg/)
[![license](https://img.shields.io/badge/license-BSD--3--Clause-blue)](./LICENSE)

`Snapshot`: turn any RGBA byte buffer (the output of a
[go-widgets/toolkit](https://github.com/go-widgets/toolkit) widget
composition, or any other pixel producer) into a portable,
self-contained SVG document.

`Animate` / `Assemble`: stitch a timed list of SVG frames (for example
from painter's `svgrec` recorder) into ONE animated SVG, sharing every
subtree that does not change between frames.

Pure Go, BSD-3-Clause, no dependency in the library itself (the tests use
painter's `svgrec`). 100% statement coverage.

## Why

Widgets in `go-widgets/toolkit` are pixel-blitting by design — every
`Draw` call writes bytes into a `[]byte` at (x, y). That is great
for rendering, less great for embedding a screenshot in a README:
raw PNGs travel poorly across dark-mode readers, don't scale on
Retina displays, and lose their crispness at any zoom level.

`svg.Snapshot` wraps the render in an SVG envelope. The SVG
declares a `viewBox` pinned to the render's pixel dimensions and
carries the pixels as a base-64 PNG under `image-rendering:
pixelated`. The result:

- **Bit-exact**: every pixel you see in the browser is the same
  pixel the widget produced. No re-vectorisation, no font
  substitution, no antialiasing drift.
- **Scales crisply**: any zoom keeps hard edges (pixelated
  hint). Perfect for a docs site that hosts one asset but serves
  it at multiple sizes.
- **Self-contained**: one file, zero external assets. Drops into
  any Markdown renderer that already accepts SVG images (GitHub,
  GitLab, mkdocs, Hugo, ...).

## Use

The root package works against any RGBA byte producer:

```go
import (
    "os"
    "github.com/go-widgets/svg"
)

surface := make([]byte, 4*w*h)  // fill with anything
// ...your draw code here...

f, _ := os.Create("out.svg")
defer f.Close()
svg.Snapshot(f, surface, w, h, "my image")
```

For go-widgets/toolkit widgets specifically, the sibling
[`widget`](./widget) subpackage removes the manual
`make + Draw + Snapshot` dance:

```go
import (
    "os"
    "github.com/go-widgets/svg/widget"
    "github.com/go-widgets/toolkit"
)

btn := toolkit.NewButton("Click me", nil)
btn.SetBounds(toolkit.Rect{X: 0, Y: 0, W: 200, H: 40})

f, _ := os.Create("button.svg")
defer f.Close()
widget.Snapshot(f, btn, 200, 40, toolkit.DefaultLight(), "widget: button")

// Or a raw PNG (no SVG envelope):
p, _ := os.Create("button.png")
defer p.Close()
widget.PNG(p, btn, 200, 40, toolkit.DefaultLight())
```

The `label` argument on `Snapshot` becomes the SVG's `<title>` +
`aria-label` for a11y + previewer tooltips. Pass `""` to omit.

## Animated SVG

```go
frames := []svg.Frame{
    {At: 0, SVG: first},                      // svgrec output
    {At: 100 * time.Millisecond, SVG: second},
}
out, err := svg.Animate(frames, svg.Options{End: time.Second, Title: "demo"})
```

`Assemble` returns a `Document` (`SVG()`, `Slots()`, `Stats()`,
`Frame(i)`, `Video(...)`); `Animate` is the one-call form.

- **Structure sharing.** Frames are parsed into a hash-consed tree:
  identical subtrees are stored once in `<defs>` and referenced with
  `<use>` (SVG 2 struct, 5.3.2 and 5.5); adjacent identical frames
  merge into one interval; clip paths are deduplicated globally.
  Shared subtrees use a `<g id>` rather than `<symbol>`, which is clipped
  to its viewport (5.4.2).
- **Glyph symbols.** Frames from `svgrec.TextGlyphs` define each distinct
  glyph outline once as a `<symbol overflow="visible">` holding one
  absolute-command `<path>`, and draw it with `<use href x y>`. The
  assembly merges identical outlines across frames; a still expands each
  `<use>` back to the shifted `<path>`, so it stays in svgrec's vocabulary.
  Thirty frames of text shrink from 1276009 to 93754 bytes (gzip 329796
  to 12237).
- **Timing.** Pure CSS: one `@keyframes` per picture toggling
  `visibility`, `animation-iteration-count: infinite`
  (CSS Animations 1, section 3). `prefers-reduced-motion` stops it.
- **Safe on hostile input.** Frames go through a strict allowlist parse
  (`g rect path image title clipPath defs symbol use`; no doctype, script, foreign
  namespaces, external `href`); output is escaped. Bounds:
  `DefaultMaxFrames` 4096, `DefaultMaxBytes` 32 MiB (hard 65536 /
  256 MiB), 10 min, 16384 px; refusals are typed errors (`ErrTooLarge`,
  `ErrTiming`, ...). Fuzzed (`FuzzAssemble`, `FuzzTiming`).
- **WebM.** `Document.Video` drives two interfaces, `Rasterizer`
  and `VideoEncoder`; no encoder is bundled (no pure-Go VP8/VP9 exists
  yet).

Measured on 60 frames of 1000x700 from a real recorder (bytes):

| Scenario | Input | Naive | Assembled | Gain |
|---|---:|---:|---:|---:|
| one live region | 1486660 | 1480754 | 64772 | 22.9x |
| static, no cursor | 1459380 | 1453653 | 24204 | 60.1x |
| every row changes | 1486660 | 1480754 | 218224 | 6.8x |

About 27 ms and 22 MB allocated per 60-frame assembly (M4 Max, one core,
machine under load: times indicative, allocation counts exact).

### Responsive root and the HTML player

`Options.Responsive` writes the root with the `viewBox` only (no `width`/`height`),
so the picture scales to its container and keeps its ratio; it excludes `Width`
and `Height`.

`Player(svg, PlayerOptions{})` returns one self-contained HTML page that inlines
the SVG and drives its CSS animations through the Web Animations API: play/pause
(button or Space), a seek bar, elapsed/total time, left/right arrows for 5 s,
loop on by default. The SVG stays script-free (it is what GitHub shows through
camo in an `<img>`, which receives no input); the page's CSP admits its one
script and its styles by SHA-256 and loads nothing. The input is refused
(`ErrPlayer`) when it holds a script, an event handler, a foreign object, SMIL, a
`javascript:` or remote href, a DOCTYPE or an entity. `#t=<ms>` opens the page at
that time, `#t=<ms>&pause` holds it there; a headless-Chrome test checks that a
seek shows the picture recorded at that time and that a paused player holds it.

### Capturing a scenario: `capture` and `capture/webm`

`capture.Run(setup, steps, capture.Options{W, H, Title, Zone}, observe)`
plays a scripted scenario against any scene that can `DrawTo(painter.Painter)`
(`setup` builds the scene and its state once, inside the pinned zone):
each `Step{Hold, Do}` changes the state, the scene is recorded as one frame with
its text as shaped glyph outlines (so it scales without loss), and the frames are
assembled into one animated, responsive SVG. The result also gives the still of
every slot, the strings drawn (outlines hide them from a text scan) and
whatever `observe` returned after each step. `capture.HTML` wraps the result in
the player page. The bytes do not depend on the machine: `time.Local` is pinned
to `Options.Zone` (UTC by default) while the scene is drawn.

Around it: `ParseSize`, `ResolveFormat` (svg, webm or html, inferred from the
`--out` extension and refused when they contradict), `DefaultOutDir(app)` under
the user config directory, and `WriteFile`, which refuses a path inside a git
work tree. `capture/webm.Encode(result, w, h, quality)` encodes the same frames
as a VP8 WebM (avkit); it lives in a subpackage so a user of SVG and HTML does
not compile the encoder.

## API

Root package (`svg`):

```go
func Snapshot(w io.Writer, surface []byte, width, height int, label string) (int, error)
```

- Returns the byte count written + the first error, mirroring
  `io.Writer`.
- Errors on dimension ≤ 0 or `len(surface) != 4*width*height`.
- Errors bubble up from `w.Write` calls (header, title, body).
- All XML output escapes the five predefined XML entities in
  `label` (both inside `<title>` and in the `aria-label`
  attribute), so a label containing `<b>&"'</b>` remains valid
  XML.

Widget subpackage (`svg/widget`):

```go
func Snapshot(w io.Writer, wg toolkit.Widget, width, height int, theme *toolkit.Theme, label string) (int, error)
func PNG(w io.Writer, wg toolkit.Widget, width, height int, theme *toolkit.Theme) (int, error)
```

- Renders `wg` into a fresh `width×height` RGBA surface via
  `wg.Draw(painter.NewPixelPainter(surface, width, height), theme)`, then
  serialises. `Snapshot`
  wraps in an SVG envelope; `PNG` emits raw PNG bytes.
- Errors on non-positive dimensions, nil widget, nil theme.
- Split into a subpackage so the root `svg` stays dep-free — a
  consumer that only uses `svg.Snapshot([]byte)` for a home-grown
  pixel producer does not pull go-widgets/toolkit into its
  module graph.

## License

BSD-3-Clause.
