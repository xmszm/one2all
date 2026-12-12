# The catalogue, section by section

One section per section of `$MYGO/docs/ui/README.md`, in its order: find
the need, take the widget, recognise the tell. The fourth column is the
widget's page, `$MYGO/docs/ui/<page>.md` — read it before building around
the widget; it carries the keyboard, focus, selection and screen-reader
behaviour a signature cannot.

Names are package-level unless a method is named; `s` is
`github.com/egoist/mygo/style`. The third column is the tell: composition in
the codebase that means this row.

This map tracks the official catalogue, which documents the newest release. A
name here that does not resolve in the module go.mod requires is newer than this
app: upgrade there (reconcile step 1), rather than wrapping what MyGo is about
to ship.

## Actions

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A searchable list of app commands over the window (the command palette) | `ui/command`: `command.Palette(state, items, choose)` with `state := command.NewState()`; items are `[]command.Item` or a signal, memo or function of them; `state.Open` and `state.Query` are signals, opened from `ui.Shortcut(ui.Cmd, ui.KeyK, …)` | a dialog, a search field and a result list wired by hand | `command-palette` |
| A row of controls along a window | `ui.Toolbar(func(){ … })` | `Row` of `Button`s: loses one tab stop, arrow keys, overflow menu | `toolbar` |
| A command with options | `ui.MenuButton(label, func(m *ui.Menu){ … })`; a menu of choices with the current one ticked `ui.PopoverMenuButton(label, build, ui.PopoverMenuButtonOptions{Placement, Open, Panel, Item, Separator})`; any element's `.PopoverMenu(build)` draws it in the window, styled with `m.Style`, `m.ItemStyle`, `m.SeparatorStyle` | `Button` + `Popover` wired by hand | `menu-button` |
| A main action joined to related ones | `ui.SplitButton("Save")` — `.Button.OnClick` acts, `.Arrow.Menu`/`.Arrow.PopoverMenuButton` opens the related actions; in accent: `ui.PrimarySplitButton` | a `Button` beside a `MenuButton` as two controls | `split-button` |
| A menu item that deletes, explains or carries a value | `MenuItem.Danger()`, `.Subtitle()`, `.Trailing()` (a count, a size), `.Content(fn)` (anything at all, a download row with a progress bar), `.Icon`/`.IconColor`; `Menu.MaxWidth(w)` caps width | a hand-drawn menu row; a destructive item the theme reads as safe | `context-menu` |
| Every menu of a window drawn in the window — the table's, the editor's, text inputs' too | `c.SetMenuPresentation(ui.PopoverMenus)` | per-widget menu styling | `context-menu` |
| Right-click on an element, row, cell or header | `Element.ContextMenu(func(m *ui.Menu){ … })`, a list or grid row's `r.Element().ContextMenu(…)`, `TableElement.CellMenu`, `TableElement.HeaderMenu` | `Popover` placed at the pointer | `context-menu` |
| A button that stays pressed | `ui.Toggle(on, "Bold")`, `ui.ToggleGroup(func(){ … })` (`.FillEqually()`) | `bool` field plus accent tint | `toggle` |
| One of a few adjacent views | `ui.Segmented(selected, "List", "Grid")`, `.Choice(i)` to disable a segment; the chosen page `ui.TabPanels(selected, listView, gridView)`; parts with `ui.SegmentedBase(selected)`, its `Group` and `Segment()` (no index) | Row of buttons with an index | `segmented` |
| Push button, main action | `ui.Button("Save")`, `ui.PrimaryButton("Save")` | `Box` + `OnClick` | `button` |
| Icon-only button | `ui.Button("").Label("Delete").Tooltip("Delete").OnClick(remove).Children(func(){ ui.Icon(trash) })` | clickable icon with no name | `button` |
| A URL or a router page | `ui.Link(label, url)` | `Text` + `OnClick` | `link` |

## Choices

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| On/off setting | `ui.Switch(on, "Sync")` | checkbox labelled like a setting | `switch` |
| Checks, one or a group | `ui.Checkbox(done, "Done")`, `ui.CheckboxGroup("Notifications", func(){ … })` | `Box` + tick glyph | `checkbox` |
| One of a few, all visible | `ui.RadioGroup(func(){ ui.Radio(align, s.Center, "Center") })` | buttons with a selected style | `radio` |
| One of many | `ui.Select(selected, options)`; several `ui.MultiSelect(selected, options)` over a `*ui.Signal[[]string]`; long and typable `ui.Combobox(selected, options)`; free text with hints `ui.Autocomplete(value, suggestions)` | `TextInput` + validation later | `select`, `combobox`, `autocomplete` |
| Value in a range, or two | `ui.Slider(value, lo, hi)`, `ui.RangeSlider(low, high, lo, hi, step)`, `ui.StepSlider(value, lo, hi, step)` | number box the user must compute | `slider`, `range-slider` |
| Value stepped by arrows | `ui.Stepper(value, lo, hi, step)`; typed as well `ui.NumberInput(value, lo, hi, step)`; an exact decimal `ui.DecimalInput(value, lo, hi, step)` | `TextInput` + parse on submit | `stepper`, `number-input`, `decimal-input` |
| Stars, a level out of a few | `ui.Rating(value, max)` | `Row` of star glyphs and an `int` | `rating` |

## Text input

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| One line, many lines | `ui.TextInput(draft)`, `ui.TextArea(notes)` | — | `text-input` |
| One text whose spans differ in style | `ui.RichText(func(){ ui.Text("Read "); ui.Link("the guide", url); ui.Text("Go").Style(s.FontWeight(s.Bold)) })`, or `ui.Spans(func() []ui.Span { … })` inside it | a `Row` of styled `Text` fragments | `text` |
| Search with Escape to clear | `ui.SearchField(query)` | `TextInput` + a clear button | `search-field` |
| Rename in place | `ui.EditableText(value)` | a dialog to change a name | `editable-text` |
| Tags, recipients | `ui.TokenField(tokens, suggestions)`; the text being typed is a signal given to `.Query(sig)` on the `*ui.TokenFieldElement` | comma-split string | `token-field` |
| One line too long, keeping its end | `Element.TruncateStart()` beside `s.SingleLine(true)`/`s.MaxLines(n)` (the ellipsis moves to the start); `s.BreakAll(true)` breaks inside words | a measured substring by hand | `text` |
| Find inside a document | `ui.FindBar(open, query, func() int { return matches }, current)` | ad-hoc search field plus counts | `find-bar` |
| A one-time code in boxes | `ui.OneTimeCodeInput(code)` over a `*ui.Signal[string]`; `.Length(n)`, `.Groups(3, 3)`, `.Alphanumeric()`, `.Accept(fn)`, `.Masked(v)`, `.OnComplete(fn)` | six `TextInput`s and caret juggling | `one-time-code-input` |
| A keyboard shortcut the user sets | `ui.ShortcutRecorder(shortcut)` over a `*ui.Signal[ui.KeyShortcut]`; `.Validate(fn)`, `.OnRecording(fn)`, `.Record()` | a `TextInput` and key parsing | `shortcut-recorder` |
| Text the app owns: native composition, retained geometry | `ui.TextInputBuffer(buf)`, `ui.TextAreaBuffer(buf)`, and `Element.TextInputClient(client)` for a client of your own | a `Box` wired to input by hand | `text-input-client` |

## Code

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Code or JSON, read-only | `github.com/egoist/mygo/ui/editor`: `editor.View(st)` with `st.ReadOnly`, over an `editor.Buffer` | `TextArea` with monospace | `code-editor` |
| Code with carets, folding, completions, diagnostics, snippets | `editor.View(st)` + `editor.Buffer`; templates with fields and Tab stops: `editor.ParseSnippet`, `(*editor.State).InsertSnippet` | `TextArea` plus a gutter built by hand | `code-editor` |
| The changes between two texts | `editor.DiffView(diff)` + `editor.DiffState` (`DiffSplit`/`DiffUnified`); the split's divider drags, `SplitPercent` holds its share | two text areas and a column of markers | `diff-viewer` |

## Documents

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Attributed text with formats, links, headings, lists, images | `richtext.NewDocument`, `richtext.ParseMarkdown`/`ParseHTML`/`ParseRTF`, `richtext.Editor(doc)` | `TextArea` behind a row of format toggles | `rich-text-editor` |
| Markdown, read-only or streaming | `ui/markdown`: `markdown.View(src, opts)`, `markdown.Stream(src, done, opts)` | pre-split paragraphs of `Text` | `markdown` |

## Dates and colors

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A day of a month | `ui.Calendar(date)` over a `*ui.Signal[time.Time]`; `(*ui.CalendarElement).Browse()`, `.OnChoose(fn)` | a `GridView` of numbers and a `time.Time` | `calendar` |
| A date, or a time of day, in a field | `ui.DateInput(date)`, `ui.TimeInput(tm)` | three `TextInput`s and a parse | `date-input`, `time-input` |
| A range of days | `ui.RangeCalendar(range)` over a `*ui.Signal[ui.DateRange]`; in a field `ui.DateRangeInput(range)`; `.Months(2)` shows two months | two calendars and a comparison | `date-range` |
| A colour, as a swatch or a picker | `ui.ColorWell(color)`, `ui.ColorPicker(color)` over a `*ui.Signal[style.Color]` | a hex `TextInput` and a preview `Box` | `color-picker` |
| A number dragged in a design-tool label (the scrub area) | `ui.Text("W").Scrub(width, 0, 4000, 1)` on any element, over a `*ui.Signal[float64]`; `ui.ScrubOptions` sets the axis, step distance and `OnScrubEnd` | a slider with no bounds or a `TextInput` | `scrub-area` |

## Collections

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A data table, a spreadsheet | `ui.Table(items, key, cols, cell)` + `TableColumn{Width, MinWidth, MaxWidth, Align, Sortable, Fixed, Frozen, RowHeader}`; `.Sort(order)`/`.SortBy(by)`, `.Columns(layout)`, `.VirtualColumns()`, `.CellSelect(cols)`, `.HeaderCell(fn)`, `.CellMenu(fill)`, `.HeaderMenu(fill)`, `.Reorder(fn)`, `.RowHeight(h)`, `.RoundRows()`, `.CellsStyle(ui.CellsStyle{Cell, CellText, Row, Stripe})`, `.Select`/`.SelectMany`; `table.Rows` is the underlying list | header `Row` with literal widths, rows built in a loop | `table` |
| Rows of any height, appending; a chat or log | `ui.List(items, key, row)` + `.Select`/`.SelectMany`, `.FollowEnd()`, `.FollowAnimation(a)`, `.Header(fn)`, `.Reorder(fn)`, `.DragSelect()`, `.MoveAnimation(a)`, `.HoldPlace()`, `.DragRows(fn)`/`.DragLabel(fn)`, `.RowWidth(w)`/`.ScrollWith(el)`, `.NearEnd(n)`/`.EndReached(fn)` | `ScrollView` + `Column` + index loops; scroll anchoring by hand | `list` |
| A tree | `ui.Tree(roots, key, children, row)` + `.Expanded(*ui.Set[K])`, `.Select`/`.SelectMany`; a tree in columns `ui.OutlineTable(roots, key, children, cols, cell)` | indented rows with a bool map | `tree`, `outline` |
| A grid of items | `ui.GridView(items, key, cell).CellSize(w, h)`; a layout grid is a `Box` with `s.Columns(s.Repeat(3, s.Fr(1)))` | `Column` of `Row`s | `grid-view`, `grid` |

## Containers

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Two panes the user resizes | `ui.Split(size, first, second)`, `ui.SplitVertical`, `ui.SplitPercent`, `ui.SplitVerticalPercent`; `.Second()`, `.Reset(v)`, `.Gap(v)`, `.Limits(ui.SplitLimits{…})` | a fixed `s.Width(220)`, a percentage field, a bool drag flag | `split` |
| A section that opens and closes | `ui.Collapsible(label, open, func(){ … })`; several `ui.Accordion(func(){ ui.AccordionItem(title, open, fn) })` | bool + chevron glyph + conditional children | `collapsible`, `accordion` |
| A form | `ui.Form(func(){ ui.Field(label, func(){ … }) })` + `.Description`/`.Error` + `ui.Fieldset(legend, fn).Disabled(v)` | fields stacked as `Row`s, error text tinted by hand | `form` |
| A scrolling region | `ui.ScrollView()`; sideways on a `Row`/`Box` with `s.Overflow(s.ScrollX)` or `s.Overflow(s.ScrollBoth)`; bars per axis `.ScrollbarAxes(h, v)`, their look `ui.ScrollbarStyle{TrackWidth, ThumbWidth, Thumb, …}`, `.ScrollbarInsets(s.Pad(…))` | clipping by fixed height | `scroll` |
| A carousel or pager that snaps | the scroll container's `.ScrollSnap(s.SnapMandatory)` + the item's `s.SnapAlign(s.Start)`; `s.SnapProximity` in place of `s.SnapMandatory` rests only near a place | drag-end math and a correction animation | `scroll` |
| A heading that stays until its section passes | `s.Position(s.Sticky)`, `s.Top(0)` on the header | scroll offsets applied by hand | `scroll` |
| A web page inside the window | `ui.WebView(v)` over `mygo.Window.NewWebView` | a second window that is only a browser | `web-view` |

## Navigation

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Back and forward | `ui.BackButton(router)`, `ui.ForwardButton(router)` | custom history buttons | `history-buttons` |
| A few pages as a row of tabs | `ui.Tabs(selected, "General", "Appearance", "Advanced")` + `ui.TabPanels`; parts with `ui.TabsBase(selected)`, its `List` and `Tab()` (no index) | `Row` of `Button`s and an `int` | `tabs` |
| Source list, with sections and counts | `ui.Sidebar(selected, fn)`, `ui.SidebarItem(id, icon, label)`, `ui.SidebarSection(title, open, fn)` + `ui.Badge` | two rows of tabs, one per level | `sidebar` |
| A path back | `ui.Breadcrumbs(path, func(i int){ … })` | breadcrumb texts with clicks | `breadcrumbs` |
| Pages with history | `ui.NewRouter(path)` + `router.View(func(r *ui.Route){ … })`; `ui.Link` to a path, `.Push`/`.Replace`/`.Back`; `Router.Transition = ui.PageFade` | an `int` section field, no back | `navigation` |

## Dialogs and messages

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A question before a rare, irreversible action | `ui.AlertDialog(open, title, message, ui.AlertButton{Label: "Cancel"}, ui.AlertButton{Label: "Delete", Destructive: true, OnClick: remove})`; `Destructive` colours the label and keeps it off the default button | acting at once; or a whole page to confirm | `alert-dialog` |
| A custom dialog, or one for a value | `ui.Dialog(open, func(panel ui.Element){ … })`, `ui.DialogBase` to style the backdrop and panel, `ui.DialogFor(item, func(v T, panel ui.Element){ … })` | absolutely positioned `Box` above everything | `dialog` |
| A panel under an element | `ui.Popover(anchor, open, func(panel ui.Element){ … }, ui.Placement{Side: ui.SideRight})` | absolutely positioned `Box` | `popover` |
| A preview of a link or a mention | `ui.PreviewCard(trigger, func(panel ui.Element){ … }, ui.PreviewCardOptions{Placement, Delay, CloseDelay, Open})` | a dialog opened by hover | `preview-card` |
| A tip on rest or focus | `.Tooltip(…)` on the element; **disabled controls show none**, so a reason lives in visible text or `Field.Description` | tooltip as the only explanation | `tooltip` |
| Transient outcome of an action | `c.Toast("Saved")`, `c.ToastAction("Deleted", "Undo", restore)`, `c.AddToast(ui.Toast{Title, Description, Type, Timeout, Action, OnAction, OnClose})` | the outcome only in a log line | `toast` |

## Status

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| Work done, or of unknown length | `ui.ProgressBar(value)`, `ui.Spinner()` | nothing, or a stale "running" label | `progress`, `spinner` |
| A value inside a range, coloured by level | `ui.Meter(value, lo, hi, &ui.MeterLevels{Warning, Critical, NormalColor, WarningColor, CriticalColor})` | a bare number | `meter` |
| A short count or label | `ui.Badge(text)` | `Box` + `Text` + radius | `badge` |

## Charts

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| A trend, bars, an area | `ui/chart`: `chart.Plot(chart.Axes{…}, func(area ui.Element){ … })`, `chart.NewLinear`/`NewBand`/`NewTime`, log `chart.NewLog`/`NewSymLog` (a domain crossing zero needs `SymLog`), marks `chart.Rect`, line and area paths `chart.Line`/`chart.Area` in a `Draw`, `chart.Sector` | showing only the current sample | `chart` |

## Images

| Need | Use | The tell it retires | Page |
|---|---|---|---|
| An icon | `ui.Icon(svg)` over `ui.MustParseSVG`/`ui.ParseSVG` (MyGo draws icons, supplies none; the SVG may use `var()`, dark-mode media queries, text and markers); Apple's symbols on macOS: `sfsymbols.Symbol(name)` from `plugins/sfsymbols`, with `.Fallback(*ui.SVG)` where the system has none — keep an SVG fallback | text glyphs as icons | `icon` |
| A picture on the network | `netimage.Image(url)` — its own cache and decode off the main thread; warm it `netimage.Preload`, evict `Forget`/`Clear`, carry auth or a proxy `SetClient`; downsize at decode `ui.DecodeBitmapScaled(data, maxSide)`. `ui.DecodeBitmap` and `DecodeImage` read PNG, JPEG and GIF; WebP and BMP need `golang.org/x/image/webp`/`bmp` imported | `ui.Image` + a goroutine fetching and decoding by hand | `image` |
| A picture, a person | `ui.Image(src)` (`*ui.Bitmap`, `*ui.SVG`, or a function, signal or memo of an `ImageSource` — not an interface value), `ui.Avatar(name, bitmap)` | — | `image`, `avatar` |
| A clip that plays, or loops behind content | `ui.Video(player)` over a `*ui.VideoPlayer`: `ui/video.Open`/`OpenURL`/`OpenData` (the system's engines — sound, seek, rate) or a Go decoder, `ui.NewGIFDecoder`/`ui.NewAPNGDecoder` + `ui.NewVideoPlayer` (silent, everywhere) | a timer replacing an `Image` each frame | `video` |
