---
name: mygo-drawing
description: Paint custom pixels in MyGo native UI — Draw/DrawOver, Painter, paths, gradients, canvases, shader effects and shaped text, with the frame-cost rules. Use for a custom control face, data visualisation no chart covers, sprite or hand-laid text, or a frame-cost pass.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Draw it yourself

`Draw` paints on an element after its background, `DrawOver` after its
children, with a `*ui.Painter` in the window's DIPs. In the retained
engine a `Draw` runs during paint, not once per view build, and it does
not track signals. One rule governs all of it: **draw-only** — a `Draw`
only paints: write no state, start no work. Read what it shows with
`Peek`, and call `el.Repaint()` from a `ui.Effect` or a handler when
that changes.

Scope: pixels beyond widgets. Which widget carries the meaning is
`../mygo-components/SKILL.md`; animating values is `../mygo-motion/SKILL.md`; build and test
commands are `../mygo-usage/SKILL.md` § *Verifying a change*.

## Where the rest is

| Material | Reached for |
|---|---|
| `$MYGO/docs/ui/drawing.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | the painter, paths, bitmaps, canvases, shaped text, draw-driven animation |
| `$MYGO/docs/ui/shaders.md` | Go-syntax shaders, element effects, instances, the backdrop |
| `$MYGO/docs/ui/rendering.md` | GPU/CPU backends, `MYGO_GPU`, `MYGO_FRAME_STATS`, frame pacing |
| `$MYGO/docs/ui/performance.md` | steady-frame costs and `Tester.Stats` counts |
| `$MYGO/docs/ui/text-input-client.md` | `ShapeText`/`ShapeRichText` retained geometry |
| `$MYGO/examples/chart-streaming`, `piano`, `effort-slider`, `blackhole`, `wind` (same `$MYGO`) | the tiers live: live data, a custom control, shader passes and canvases as shader inputs |
| `$MYGO/docs/plugins/render.md` (same `$MYGO`) | videos of the UI without a window: a `render.Composition`'s `View` runs once per worker and reads each frame's number as a signal; `render.Video` draws through a `ui.Recorder` on the GPU, CPU where none runs, and encodes the frames |

Version protocol at `../mygo-usage/SKILL.md` § *What this version has*: read what you
use in the copy `go list -m -f '{{.Dir}}'` names.

## Reconcile in pixels

Name the tier before writing a `Draw` — cheapest first:

| Tier | It is | The tell it retires |
|---|---|---|
| 0 | A widget, `ui/chart`, or an SVG icon covers it | the hand-rolled status dot again, in painter form |
| 1 | A control's face | the control stays `ButtonBase`/`Box` with handlers; `Draw` paints only its face (piano keys, the effort-slider track) |
| 2 | Data visualisation no chart covers | live waveforms painted in `Area.Draw` while the data streams (chart-streaming) |
| 3 | Text laid out yourself | grid cells from `ui.Shape` + `p.Glyphs`; book pages from `ShapeText`/`ShapeRichText` and the layout they return |
| 4 | Effects and art | `shader.MustCompile` passes over an element (`ui.ElementEffect`) or the window |

`examples/counter-native` is the tier-0 proof: a whole window — a
signal-backed count, three buttons and arrow-key shortcuts — with no
`Draw` at all.

Done when: the change names its tier, and tier 0 is ruled out by naming
the widget or chart that lost.

## The painter

| Need | Call |
|---|---|
| Rectangles, borders, shadows | `p.Fill(r, c, radius)`, `p.FillGradient`, `p.Border(r, c, width, radius)`, `p.StrokeDashed(r, c, radius, width)`, `p.Shadow(r, radius, x, y, blur, spread, c)`, `p.InsetShadow` |
| Lines and shapes | `p.Line(x0, y0, x1, y1, width, c)`, `p.FillPath`, `p.StrokePath`, the `FillPathGradient`/`StrokePathGradient`/`FillPathConicGradient`/`FillPathRadialGradient` variants, and `p.StrokePolyline(points, width, c)` for a line redrawn every frame |
| A path drawn in | `Path.Trim(from, to)` — animate `to` from 0 to 1, as SwiftUI's `trim` |
| A path from SVG path data | `ui.ParsePath` / `ui.MustParsePath` |
| A ring with its hole; a point inside a shape | `Path.FillRule(ui.EvenOdd)`; `Path.Contains(x, y)` |
| The pointer taken only inside a shape | `Element.HitTest(fn)` — a round button hits inside its circle |
| Strokes and clips | `Path.Cap` (`RoundCap` default, `ButtCap`, `SquareCap`), `Path.Join` (`RoundJoin`/`MiterJoin` + `MiterLimit`/`BevelJoin`), `Path.Dash`; `p.Clip(r, radius, fn)`, `p.ClipPath(&path, fn)` |
| Images and sprites | `p.Image(src, r, fit)`; `p.ImageRegion(bitmap, src, dst, ui.ImageOptions{...})` — `src` in bitmap pixels, `dst` in DIPs, a region outside the clip culled for you; many quads in one draw, a shader's `DrawInstances` |
| Text | `p.Text(layout, x, y, c)` on a layout from `p.ShapeText`; `p.RichText(x, y, width, spans...)`, `p.TextSpans(layout, spans, x, y, c)`, `p.TextColored`, `p.Decorate`; `ui.Shape` + `p.Glyphs` for runes placed by hand |
| Focus | `p.FocusRing(r, radius)` — for widgets that draw their own |
| Icons | `p.Icon(svg, rect, tint)` |

`p.Border`'s width comes before its radius (pre-1.0 `p.Stroke` had
radius first).

Lay text out with `ui.ShapeText(text, style, width)`, `p.ShapeText`
inside a `Draw`, or `c.ShapeText` in a handler (`c := ui.Current()`);
its style's font, letter spacing and OpenType features carry into the
shaping, `width == 0` breaks only at newlines, and `s.BreakAll` breaks
within words. `ui.ShapeRichText(spans, style, width)` (or
`c.ShapeRichText`) lays out `[]ui.Span` for `p.TextSpans`;
`ui.ShapeRichTextWith(spans, style, ui.TextShape{Align, Justify,
Indent, NoBreakWords, Balance, Pretty, BreakAll})` lays it out as pages.
Shape once and keep the layout — its type is unexported, so a local,
not a struct field — and repaint rather than reshape.

## The cost rules

- Draw-only. A signal's `Get` in a `Draw` runs untracked and never
  updates it; `Peek` instead and repaint from elsewhere:

```go
var chart ui.Element
ui.Box().Ref(&chart).Draw(func(p *ui.Painter, r ui.Rect) {
	p.Fill(ui.Rect{W: r.W * level.Peek(), H: r.H}, s.Palette.Accent, 4)
})
ui.Effect(func() {
	level.Get()
	chart.Repaint()
})
```

- An element out of view is not painted and asks for no frames; an idle
  window draws nothing.
- Paint-only frames come from the `Draw`: `p.AnimationFrame()` (or
  `p.RepaintNext()`) every frame that moves, `p.RepaintAfter(d)` for a
  change at a known time, and `p.AnimationFrameRate(fps)` when fewer
  frames look the same (a level meter, a slow wave) — the window draws
  at the fastest rate anything asks, paced to the display. Pacing with
  `p.RepaintAfter` alone draws unevenly. Such a frame paints the element
  and its ancestors without running bindings or laying out.
- Out of sight, nothing draws: compute from `p.Now()` timestamps, never
  from frame counts, and put a start time where the state changes.
- For a simulation or a drawing that steps state every frame, use
  `ui.OnFrame(func(f ui.Frame) bool { ... })`, whose `*ui.FrameLoop` has
  `Start`, `Stop` and `Running`; a loop that only repaints a `Draw` runs
  no binding and lays nothing out.
- `ui.Loop(period, ease)` is an `*ui.Animated` going 0 to 1 over and
  over: read it with `Get` in a binding, or `Peek` it in a `Draw` from
  an `Effect` that repaints, for a spinner or pulse.
- Inside a `Draw`, `p.Visible()` gives the visible rectangle for a tall
  custom drawing, `p.Hovered()`/`p.Pressed()` report the pointer and
  repaint their element themselves, `p.Preferences()` and `p.Theme()`
  give the desktop's settings and theme, and `p.ReduceMotion()` is the
  system's less-motion wish.

## Canvases

`ui.NewCanvas(w, h)` is a bitmap a painter draws into — on the GPU where
the window draws on one, else on the CPU: draw it once inside a `Draw`
(`cv.Draw(p, fn)` clears it and paints in its pixels), then blit
`cv.Bitmap()` every frame for the price of an image. A canvas keeps
what it drew until it is drawn again, so a chart's grid or a map's
ground is drawn once. `p.Scale()` gives device pixels per DIP, for
sharpness; `cv.Bitmap().Pixelated()` scales pixel art up crisply.

A canvas is also a shader input (`shader.Options.Images`), and passes
chain — one computes a field into a small canvas, the next reads
`cv.Bitmap()` at every pixel. The pre-1.0 layer cache is gone: the
retained engine knows what changed, and a layer for `Cache`, `Blur` or
an `ElementEffect` redraws only then, keeping its canvas in 64-pixel
steps.

## Pan and zoom

`p.Transform(m, fn)` draws a map or diagram's content through one
projective `ui.Matrix`; clips made inside turn with it. Build `m` from
`ui.Identity`, `ui.Translation`, `ui.Scaling`, `ui.Rotation` or
`ui.Skewing` and compose with `m.Then(n)` — the zero `ui.Matrix`
collapses everything to nothing. A pre-1.0 `p.Transform(t, ox, oy, fn)`
is `p.Transform(t.Around(ox, oy), fn)`.

```go
view := ui.Translation(-x, -y).Then(ui.Scaling(z, z))
p.Transform(view.Around(ox, oy), func() {
	// content, it and its clips under the view transform
})
```

Input is not transformed: the pointer arrives in element coordinates —
map to content with the inverse.

## Shaders

`shader.MustCompile` compiles a Go-syntax shader (`Fragment(dst vec4,
pos vec2) vec4`, a `Time` uniform fed from `p.Now()`) and draws on Metal,
Direct3D 11, Vulkan, OpenGL and WebGL 2, and on the CPU where none runs.
`Options` carry `Uniforms`, `Values` (variables looked up once, no map
or allocation each draw), `Images`, `Radius` and `BackdropBlur`. A
shader also fills shapes in place of a colour: `waves.FillPath`,
`waves.StrokePath`, `waves.Text`, `waves.Fill`.

`Element.Effect` takes a `ui.ElementEffect`; `wave.Effect(...)` is one,
its shader using `ColorEffect`, `DistortionEffect` or `LayerEffect` in
place of `Fragment`, and `Options.MaxSampleOffset` rendering that much
more around the box for a reader outside it. It renders the element and
its children to a layer and draws the effect over it; clicks, focus and
accessibility stay where the element is. Changing a uniform through
`Values` and calling `el.Repaint()` repaints the effect alone, without
rendering the content layer again.

A shader can read the window behind it with `backdropSample` (or
`backdropAt`) and `Options.BackdropBlur`; a backdrop draws rectangles,
not shapes. On the CPU (the software renderer and `ui.Tester`) a shader
runs interpreted, a few microseconds a pixel: guard a whole-window pass
with `p.Accelerated()` and draw something plainer, or nothing, where it
is false.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says, then:

- `go tool mygo vet .` names a `Draw` that reads a signal with `Get`;
  `Peek` plus `el.Repaint()` from an `Effect` or handler is the fix.
- `tt.Image()` catches drawing that parses but never renders; a
  minimum-size and a large-size pass catch a drawing that only looks
  right at one size.
- `tt.Stats()` counts what a repaint costs: `Painted` and `Reused` stay
  small, `Made` is 0 after a repaint, and `Shaped` is 1 for new text.
- `tt.FrameRequested()` is false once nothing moves and true while a
  `p.AnimationFrame` runs; `tt.Advance(d)` moves the clock to a
  `p.RepaintAfter`; `tt.Animating()` reports a live `ui.OnFrame` loop.
- `tt.Untracked()` names signal reads made outside a binding, as
  `mygo vet` statically reports a `Draw` that reads one.
- `MYGO_FRAME_STATS=1` logs every frame over 8 ms with its
  animation/layout/paint/present split; `MYGO_UNCAPPED=1` with it
  reports frames a second, for headroom.

Done when: every `Draw` is draw-only (no `Get`, no state write, no work
started), the tier is named with tier 0 ruled out, frames are asked
only while something moves, and `MYGO_FRAME_STATS=1` shows no frame over
8 ms in the change's interaction.
