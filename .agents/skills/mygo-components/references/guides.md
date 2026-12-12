# What any widget needs, once it is chosen

The catalogue sections answer *which widget*; these answer *how it should
look, move and be announced*. Their page is a guide rather than a widget:
`$MYGO/docs/ui/<page>.md`.

## Theme and text

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Theme, accent, density, text scale | `c.SetTheme(&t)` with `Spacing`, `FontSize`, `Radius`, `Accent`; size your own elements in the same units inside style attributes — `s.Padding(t.Space(2))`, `s.FontSize(t.Rem(1))` | a literal `s.FontSize(13)` per element, a dark-mode branch of your own | `styling` |
| The desktop's settings | `c.Preferences()`: accent, high contrast, text scale — the default theme already follows them | a settings screen for values the system already reports | `styling` |
| One text whose spans differ in style | `ui.RichText(func(){ … })`, or `ui.Spans(func() []ui.Span { … })` inside it | a `Row` of styled `Text` fragments | `text` |
| One line too long, keeping its end | `Element.TruncateStart()` beside `s.SingleLine(true)`/`s.MaxLines(n)` (the ellipsis moves to the start); `s.BreakAll(true)` breaks inside words | a measured substring by hand | `text` |
| Text over art, a heading wrapped evenly | `ui.TextShadow(x, y, blur, c)`, `ui.TextStroke(width, c)`; `s.Balance(true)`, `s.Pretty(true)` | a blurred copy of the text behind it, line breaks by hand | `text` |

## Motion and transforms

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Motion, enter/exit | `ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Position: true})`; `s.Enter(...)`/`s.Exit(...)`; reduced motion is honoured by the widgets | a fade built from a bool and a timer | `transitions` |
| A visual move, scale or rotation; depth | the style attributes `s.Translate`, `s.Rotate`, `s.Scale`, `s.Skew`, `s.Origin`, `s.TranslateZ`, or `s.Pose(s.Transform{…})`; composed 3D in order: `ui.Transforms([]s.Transform{…})` | an absolutely positioned copy that ignores the pointer | `transforms` |
| Several stages on one playhead | `ui.NewTimeline(ui.TimelineOptions{…}).Tween(tw, at…)`, whose `*ui.Memo[float32]` a binding reads; a single value `ui.AnimateTo(func() float32 { … }, a)`, `ui.NewAnimated(v, a)`, `ui.Spring(func() float32 { … }, opts...)` | percentages recomputed each frame | `motion` |

## Interaction

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A value dragged within the window, or files dropped on a target | `Element.Draggable(offset, ui.DraggableOptions{…})`, `.OnDragOver(fn)`, `.OnDrop(fn)`, `.OnDataDragOver(fn)`, `.OnDataDrop(opts, fn)`, `.OnFileDragOver(fn)`, `.OnFileDrop(fn)`, `.OnDragMove(fn)` and `.OnFileDragMove(fn)` for where the pointer is over the target | pointer tracking on `InputEvent` plus a bool | `drag-and-drop` |
| Pages with history | `ui.NewRouter(path)` + `router.View(func(r *ui.Route){ … })`; `ui.Link` to a path, `.Push`/`.Replace`/`.Back`; `Router.Transition = ui.PageFade` | an `int` section field, no back | `navigation` |

## Window, direction and language

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| The window's options, or a title bar the view draws | `mygo.WindowOptions` (`StateKey`, min size, `TitleBarStyle`, `IgnoreMouseEvents` from creation), `c.TitleBar()`; a card inset from the window's edges sizes its radius concentric with them: `win.CornerRadius() - inset` | fixed window chrome drawn inside the page | `windows` |
| A layout from the right | the window's direction follows its language; force one on a subtree with `Element.Direction(ui.LeftToRight)`, and use logical edges — `s.Padding(...).Logical()`, `s.InsetStart`/`s.InsetEnd`, `s.MarginStart`/`s.PaddingStart` — with `c.Direction()` in a widget of your own | mirrored `Left`/`Right` arithmetic | `right-to-left` |
| The window's language and regional formats | `c.Locale()`, `c.Region()` (a `ui.Reader`), `Element.Lang`; the widgets' own strings follow them; compact numbers, currency, "3 minutes ago": `i18n.NumberOptions`, `i18n.FormatRelativeTime` | hardcoded labels and `1/2/2006` | `$MYGO/docs/i18n.md` |

## Assistive technology and the inspector

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Names and roles | `.Label()`, `.Role()`, `.Description()`; announce async results with `c.Announce` | a screen reader given nothing to say | `accessibility` |
| See why a box is off by 4px, or tune it live | the window's developer tools (`F12`): styles edit live, **Copy** hands over the element, its styles and its values, **Copy as Go** writes the calls; `$MYGO/docs/ui/inspector.md` | the 4px guessed from the source | `inspector` |

## Pixels beyond widgets

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Clip or mask an element | `s.ClipInset(s.Inset{…})`, `p.ClipPath`, `Element.Mask(ui.Mask{Image: ui.LinearGradient{…}}, …)` — the radial and conic kin layer through `Masks` | stacked faded copies | `drawing` |
| Pixels painted of your own | `ui.NewCanvas(w, h)`; painters and shaped text in `$MYGO/docs/ui/drawing.md` | a stack of `Box`es imitating a control's face | `drawing` |
