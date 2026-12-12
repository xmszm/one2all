---
name: mygo-components
description: Choose MyGo's own widget before hand-rolling layout. Use for a new screen, table, form, navigation, feedback, status, empty state or split pane, a style or theme pass, a third-party component library or design system, or when a screen seems to need a widget MyGo lacks. Reconcile each need against the 1.0 inventory and record the verdict.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Reconcile against MyGo's inventory

A UI need is answered by the widget that already carries its meaning.
`Row`, `Column` and `Text` compose what no widget covers; choosing them is a
recorded decision, not the default — the decision being *structure*, never a
widget's job rebuilt by hand.

In 1.0 a view is `func()` and **runs once**, given to a window as
`ui.View(f)`: the elements last while mounted,
state is signals, and a look is one `.Style(...)` of package `style`
attributes (`s "github.com/egoist/mygo/style"`); `c := ui.Current()` holds
the window's services while the view and its handlers run. A screen is three tiers:

- **Structure** — the layout family: `Row`/`Column`, a `Box` with
  `s.Columns(...)` when it is a grid, `Split`, `ScrollView` (or any box with
  `s.Overflow(...)`), `Spacer`, `Divider`, sized in the theme's units through
  style attributes (`s.Padding(t.Space(2))`, `s.FontSize(t.Rem(1))`), with
  `t := c.Theme()`.
  Most of the screen; heavy use here is the point.
- **Semantics** — the map: one widget per need, at the point of need.
  Their count follows the needs; a widget composed to imitate another is the
  tell its row retires.
- **Overlays** — `Popover`, `Dialog`, `AlertDialog`, `PreviewCard`, toasts,
  `WebView` — are spent on a trigger: a right-click, a rare irreversible
  question, a hover on a reference, a transient outcome, a task that must
  finish first. Piling up is a structure problem; the fix is `Split`, `Tabs`,
  `Sidebar`, not more chrome.

Structure that changes is an element too: `ui.Show(cond, then, otherwise)`,
`ui.For(items, key, row)`, `ui.Dynamic(fn)` (and `ui.ForStore` over a store);
a plain `if` or `for` in the view body runs once, as the view does.

Scope: widget choice, layout skeletons, visual consistency, accessibility that
comes from using the real widget; product design is the project's, and a
third-party design system is `references/community.md`. Making a
change move is `../mygo-motion/SKILL.md`; painting beyond widgets is `../mygo-drawing/SKILL.md`.

The whole skill is one move: **reconcile**. Name the need, put it against the
official inventory, and record which side wins.

## Where the rest is

| Material | Reached for |
|---|---|
| `references/sections.md` | the catalogue's 13 sections, in its order: one row per need — the widget, the tell it retires, and its page |
| `references/guides.md` | once the widget is chosen: how it should look, move and be announced — theme, text, transforms, drag, routing, direction, language, roles, the inspector |
| `references/community.md` | a third-party component library or design system: onevra, Lobe MyGo and the looks around them, and the version probe before adopting one |
| `$MYGO/docs/ui/README.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | the catalogue itself, as the newest release documents it |

On phones (iOS and Android) the same inventory runs; the idioms the
desktop lacks — the `ui/mobile` kit, the system's tabs and pushed stacks,
fingers and the wheels — are catalogued by `../mygo-mobile/SKILL.md`. Reconcile a
phone screen here first: the kit's widgets retire the same tells.

## Reconcile, before the first line of layout

1. **Resolve the source, newest first.** Version protocol at `../mygo-usage/SKILL.md` §
   *What this version has*: the copy `go list -m -f '{{.Dir}}'
   github.com/egoist/mygo` names is what compiles and may **lag** the site; a
   widget the site has and the module lacks is an upgrade, not a wrapper —
   upgrade the module, then re-read these tables. The newest release is the
   1.0 `ui`, retained and signal-based. Read the module's copy for what
   compiles: the catalogue is
   `$MYGO/docs/ui/README.md`, the constructors are `names "$MYGO"` (defined
   under *Verify*; every package-level constructor, package-qualified,
   generics and hand-written ones, tests left out). Read the docs' prose, not
   only the signature: the same page states the
   keyboard, focus and assistive-technology behaviour you would otherwise
   rebuild. The migration guide for a pre-1.0 copy is
   `$MYGO/docs/ui/migration.md`.
   Done when: every widget you plan to use was opened in the copy that has it,
   and you know from `go list -m -versions` whether a newer release is ahead of
   this app.

2. **Name the need, not the shape.** "Report that the save worked" and "two
   panes the user can resize" are needs; "a row with two texts" is a shape.
   Restate shapes as needs, then find the row in `references/sections.md`.
   Done when: every UI need in the change has a row, or a recorded gap.

3. **Read the widget's whole capability set** before building around it:
   `go doc github.com/egoist/mygo/ui.TableColumn` and
   `go doc github.com/egoist/mygo/ui.ListElement`, or
   `sed -n '/type TableColumn struct/,/^}/p' $MYGO/ui/table.go`. The usual
   failure is using a widget for its pixels and then hand-building what it
   already does — sorting, resizing, reordering, in-place rename, menus,
   keyboard, focus, disabled reasons, screen-reader roles. Selection is a
   `*ui.Signal[K]` or a `*ui.Set[K]` given to `.Select`/`.SelectMany`, not a
   state struct the row function reads.
   Done when: for every stateful widget in the change, each behaviour you plan
   to hand-build has been checked against its methods and fields.

4. **Extend only on a real gap.** No widget carrying that meaning, after step 3,
   means one small wrapper in the project's widget package — never inline in a
   page, never a second copy elsewhere (`$MYGO/docs/ui/custom-widgets.md` covers
   the lookless base widgets a wrapper composes: `Box`, `BaseStyle`, the
   `*Base` variants, and the parts they return). Its doc comment names the
   widgets you checked, why each is a different meaning, and the MyGo version
   checked. A stale "MyGo has no X" comment is a bug: re-check it against the
   source go.mod resolves to whenever you touch the file.
   Done when: the wrapper is the only copy, and its doc names the widgets
   checked, their different meanings, and the MyGo version checked.

5. **Verify** (commands at the end). Done when the audit output is fixed or
   explained, and every touched interaction has a `ui.NewTester` test.

## Lay it out without literal geometry

- Size with the theme (`t := c.Theme()`), through style attributes:
  `s.Padding(t.Space(2))`, `s.FontSize(t.Rem(1))`, `s.Radius(t.Radius)`. A
  literal width is a column that must stay fixed; name it and say why.
- Give a container a face: `.Style(s.Background(s.Palette.Surface),
  s.Radius(t.Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border))`.
  `s.Palette` follows the theme without a binding; a concrete colour a mix
  needs is `c.Theme().Resolve(s.Palette.Surface)`. A table on the window
  background reads as unfinished, not minimal.
- Name a shared look once: `var card = s.Of(s.Padding(18),
  s.Radius(t.Radius), s.Background(s.Palette.Surface))`, then
  `.Style(card, s.Width(340))`; later attributes win, and each sets exactly
  its value (`0` and `false` too).
- Interactive states are attributes, not polls: `s.Hover(...)`,
  `s.Pressed(...)`, `s.Focused(...)`, `s.Disabled(...)`, `s.Checked(...)`,
  and `s.When(cond, ...)`/`s.Dynamic(fn)` for a look that changes with a
  signal; `s.FocusVisible` for a keyboard-only ring, and a parent with
  `Element.Group()` styles its children with `s.GroupHover`,
  `s.GroupPressed` and `s.GroupFocusWithin`.
- A pane the user will want bigger is `Split`, not a fixed size.
- Separate sections with `ui.Divider()`, and hold space open with
  `ui.Spacer()`; a fixed-height empty `Box` is the hand-rolled copy.
- Empty state: centred icon, one sentence, and the action that fills it. A
  muted "no data" line over `s.Grow(1)` reads as a bug.
- Density is a theme decision (`Spacing` 3/4/5), not a per-widget padding.

## Feedback lands where the action is

- The outcome appears beside the control: `c.Toast` for transient, a persistent
  notice block while the condition holds, `AlertDialog` only for a question.
- A log is a record, not a report. Logging and showing nothing on screen is the
  "I clicked it and nothing happened" bug report.
- Success is a message too: silent success and silent failure look the same.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says, with a
`ui.NewTester` test for the interactions you touched. This skill adds its own
checks.

Drift: every entry under Actions → Images in `"$MYGO"/docs/ui/README.md` has a
row in `references/sections.md` or a recorded gap, and every page the Page
columns name exists under `"$MYGO"/docs/ui/`. Then ask what the newest release
has, since the map follows the site and the app may lag it:

```bash
names() {
	grep -rE '^func [A-Z][A-Za-z0-9_]*[\[(]' --include='*.go' --exclude='*_test.go' "$1/ui" |
		sed -E 's#^.*/ui/(.*)/[^/]+\.go:func ([A-Za-z0-9_]+).*#ui/\1.\2#; t; s#^.*/ui/[^/]+\.go:func ([A-Za-z0-9_]+).*#ui.\1#' |
		sort -u
}
V=$(go list -m -versions github.com/egoist/mygo | tr ' ' '\n' | tail -1)
go mod download github.com/egoist/mygo@$V && NEW=$(go env GOMODCACHE)/github.com/egoist/mygo@$V
diff <(ls "$MYGO"/docs/ui) <(ls "$NEW"/docs/ui)   # catalogue pages added since
diff <(names "$MYGO") <(names "$NEW")              # constructors added since
```

A name there that the module `go.mod` requires is missing is an upgrade,
not a wrapper — step 1 says how. The tester's full surface is
`"$MYGO"/docs/ui/testing.md`, wider than the calls a change usually needs:
`tt.SetLocale`, `tt.SetRegion`, `tt.SetDirection`, `tt.SetDark`, `tt.Advance`
for anything timed, `tt.AccessByRole` for what assistive technology reads.

Audit, pointed at the view packages (`UI_DIR`):

```bash
UI=${UI_DIR:-./internal/ui}
# Pre-1.0 UI left in the source: each hit is a port, not a style choice.
grep -rnE 'ui\.(Local|Handle)|\b(Bind|Clicked|Changed|Submitted)\(|\bt\.(Surface|Background|Text|TextMuted|Accent|Border)\b' "$UI" --include='*.go'
# Literal geometry: each hit is either a real fixed size or a theme unit not yet used.
grep -rnE 's\.(Width|Height|FontSize|Padding|Gap)\([0-9]' "$UI" --include='*.go'
# Capabilities you may be rebuilding by hand.
grep -rnE '\.(Sort|SortBy|Columns|Select|SelectMany|CellSelect|CellMenu|HeaderMenu|Reorder|OnActivate|FollowEnd|EndReached|CellSize|Expanded|DragRows|RowWidth)\(' "$UI" --include='*.go'
# Feedback: toasts present, and how many outcomes only reach a log.
grep -rn 'Toast' "$UI" --include='*.go'
# Overlays: each hit names the trigger that opens it; a pile of them is a structure problem.
grep -rnE 'Popover|Dialog|AlertDialog|PreviewCard|WebView' "$UI" --include='*.go'
```

`go tool mygo vet .` is the static half of the same audit: signal reads in a
view body, elements made outside a view, writes in a binding, an `Effect` that
read no signal, unstable `For` keys, and style attributes that panic. Fix what
it reports in code you touched.

Done when: the inventory grep ran against the module version go.mod resolves to;
every UI need has an official widget or a recorded gap; each page the row names
was read; each audit hit is fixed or explained in the change description;
touched interactions have a tester test.
