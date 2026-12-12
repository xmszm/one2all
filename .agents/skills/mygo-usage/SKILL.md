---
name: mygo-usage
description: MyGo 1.0 app structure and verification — a view that runs once, signals, stores and async state, threads, headless ui.NewTester tests, and the build, vet and migrate commands. Use when wiring a window's state, deciding where threads belong, writing a test, or verifying a MyGo change.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Using MyGo

A MyGo app is a runtime, a window, and a view function MyGo runs **once**
when the window opens. What the view makes lasts while it is mounted;
properties bound to signals update, and MyGo lays out and paints only what
they changed. State is signals and stores; the view is their wiring, not a
per-frame build pass. Identity is the element's lifetime — a widget keeps
its focus, caret, scroll and local state while it stays mounted.

Everything below follows from that arrangement; the sections are
independent, so reach for the one the change touches.

## How a MyGo app is put together

- `mygo.App` owns the process: it is told what to do `WhenReady`, and `Run`
  drives it until the last window closes. Windows are created there, on the main
  thread, once — not rebuilt per frame.
- Windows beyond the first are `mygo.NewWindow(mygo.WindowOptions{…})`, once
  in `WhenReady` like the first. `Parent` keeps a child above its owner and
  closes it with the owner; `Modal` also blocks the owner; `StateKey`
  remembers bounds and maximized state across runs; `Position` places it.
- A window's content is `ui.View(f)` with `f func()`. **MyGo calls `f` once**,
  as the window opens; the elements it makes last as long as the window.
  A `Content` shared by several windows makes each window its own elements,
  and its own signals when the view makes them.
- A view's body runs once, so a signal read there is read once. Bind it
  instead: `ui.Text(title)`, `ui.Textf("%d unread", count)`,
  `.Disabled(func() bool { … })`, `.Style(s.Width(func() s.Length { … }))`.
  A binding reads the signals it read last time and updates only what changed.
- State lives outside the view's control flow: signals and stores made in the
  app's model and passed in, or signals the view makes and hands to its
  children. Handlers, `ui.Watch` and `ui.Effect` change it; a view body does
  not.
- Elements are durable. Keep the `ui.Element` a constructor returns in a
  variable or with `.Ref(&el)` to reach it from a handler; its methods do
  nothing once the element is gone. Never capture a `*ui.Context` in app
  state — `ui.Current()` returns the window's context only while a view,
  handler, effect, timer or frame runs.

## What this version has

The version protocol every mygo skill points here for:
`MYGO=$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)` names the copy
the app compiles; `go list -m -f '{{.Version}}' github.com/egoist/mygo`
gives its version. The official site documents the newest release, and the
app may **lag** it. A gap between them is an upgrade — `go get
github.com/egoist/mygo@latest`, then `go tool mygo migrate-ui -write .`
(its guide is `$MYGO/docs/ui/migration.md`), then `go tool mygo vet .` —
not code written against a version `go.mod` does not have. A widget the
site shows and the module lacks is that same signal, not a reason to wrap
it.

The newest release (v1.0.0-beta.4) is the **1.0 `ui`**: retained and
signal-based. Views run once; state is `Signal`, `Store` and `Async`; looks
are `style` attributes; elements live while mounted; `ui.Show`/`For`/`Dynamic`
change structure, and `mygo vet` checks the model. The 1.0 additions —
stores, async boundaries, group states, the command palette, date ranges,
scrub, one-time codes, preview cards and shortcut recording — are in
`../mygo-components/SKILL.md` and `$MYGO/docs/ui/migration.md`.

A pre-1.0 copy is a migration, not another API to learn here:
`$MYGO/docs/ui/migration.md` lists the gaps and `go tool mygo migrate-ui`
ports them. The version protocol above decides which copy you have.

## Choosing a widget

Reconcile each need against `../mygo-components/SKILL.md` before writing a box.
A view that hand-rolls a status dot, a tab row or a confirm dialog is a bug: it
costs keyboard, focus, disabled and screen-reader behaviour at once, and it is
the behaviour, not the pixels, that was being bought.

A gap that survives that reconciliation becomes one wrapper in whatever package
the app keeps for it — not a copy in the page, and not a second copy elsewhere.

## State, identity, input

In framework terms, the rules that bite:

- `ui.NewSignal(v)` holds a comparable value; `ui.NewSignalFunc(v, eq)` one
  that `==` cannot compare (a slice or map), with `eq` or `nil` to wake on
  every set. `Get` reads and follows; `Peek` reads once without following.
  `Set`/`Update` change. A set to an equal value wakes nothing.
- `ui.NewMemo(fn)` derives a value; readers wake only when the derived value
  changes. `ui.NewMemoFunc(fn, eq)` for values `==` cannot compare.
- `ui.NewStore(model)` holds plain Go data. `Update` edits a draft in place
  and wakes only readers of the parts that changed; `Select` derives a part.
  Server replies go through `ui.Reconcile` rather than replacing the store.
- `ui.NewAsync(source, fetch)` runs I/O off the main thread, cancels on a new
  key or unmount, and delivers back. Read it like a memo; `ui.Loading` and
  `ui.Errored` are the boundaries that show placeholders and failures.
- Write signals in handlers and in a `Watch`'s apply. Not in a view's body,
  not in an `Effect`, not in a binding, not from a goroutine: development
  builds report each, and `tt.OwnedWrites()` catches them.
- Writes batch: what a handler woke runs once as it returns. `ui.Flush()`
  applies it sooner when the rest of the handler needs the new value.
- Structure is `ui.Show`, `ui.For`, `ui.Dynamic`/`ui.DynamicOn` — not a plain
  `if` or `for`, which runs once. A `For` key must be stable and unique; rows
  whose items changed under the same key are made anew, and `ui.ForStore`
  keeps the row and its focus, caret and scroll while the key stays.
- Identity is the element: `.Ref(&el)` for a handle, `.Key(k)` where a
  collection needs one. `el.Focus()` gives focus once, from a handler;
  `.AutoFocus()` in a view focuses the element as it first shows.
  `Focused`, `FocusVisible` and `FocusWithin` are read as signals in
  bindings; they are not answered by the build.
- Input is handlers: `.OnClick`, `.OnKey`, `.OnPointer`, `.OnScroll`,
  `.OnTouch`, `.OnFileDrop`. `OnKey` gets a `ui.KeyEvent`: `ev.Code` names the
  key by position on any keyboard (`ui.CodeShiftLeft`), `ev.Key` is
  `ui.KeyUnknown` where the layout types none. Return `true` only for keys the
  app takes — `false` lets the desktop have Alt, Tab and the menu bar.
- A press the system takes commits nothing — no click, drop or drag end.
  `OnPointer` sees `ev.Kind == ui.PointerCancel`; roll a preview back there
  instead of committing it. `ev.Button`, `ev.Clicks`, `ev.Mods`,
  `ev.Pointer` and `ev.Pressure` describe the press.

## Writing a view function

- The body runs once: it makes elements and wires signals. Compute derived
  values in a memo, or read them in a binding; a `fmt.Sprintf` of a signal in
  the body is frozen at the first value.
- A handler runs between frames on the main thread. Change state there; do
  not make elements there — `ui.Show`, `ui.For` and `ui.Dynamic` are how
  structure follows state.
- `ui.Watch(compute, apply)` follows a value and acts on change;
  `ui.Effect(fn)` reads and acts in one step; `ui.OnCleanup(fn)` stops what
  the component, `Show` branch or `For` row started. A watch whose first run
  returns before reading a signal never runs again.
- A component is a function that makes elements, called where they go; it
  takes what it needs as arguments, no context. Its signals last as long as
  it does; state that outlives it goes in the app's model.
- A collection changed from a handler is changed there; a view body that
  needs a post-build action uses `ui.Watch` or `c.After`, not an edit in the
  loop.

## Threads and frames

- The UI thread makes the view and runs handlers, effects and frames. Slow
  I/O and long computation belong on a goroutine of the app's own.
- A goroutine that changes UI state captures `c := ui.Current()` before it
  starts and calls `c.Post(func() { … })`, which runs on the main thread as a
  handler. Outside a view, `mygo.Window.Update(fn)` does the same for a
  window. A burst of posts paints once.
- `Invalidate` only asks for a repaint; it does not run a view again. Put
  changing state in signals and set it through `Post`/`Update`.
- Cancel obsolete work and drop stale results rather than letting a late
  callback overwrite a newer screen. Compute motion from the clock, never
  from frame counts.

## Testing a view headless

`ui.NewTester(view, w, h)` mounts the view once and drives it without a
window, as fast as a unit test; `tt.Frame()` draws one frame. `ui.
NewTesterWith(view, w, h, ui.TesterOptions{…})` starts with dark mode,
reduced motion, preferences and a virtual start time. Build the smallest
view that carries the risk:

| Layer | What goes under the tester | What it catches |
|---|---|---|
| One widget | the widget in a small view | pixels, via `tt.Image()` — drawing that parses but never renders |
| A page or panel | the page's view, with the app's I/O replaced by the fakes it already has | text, boxes, focus, handlers |
| The whole window | the view that holds the whole window, at the size the app opens at | overlaps, scrolling, dispatch between sections |
| Startup | whatever builds the window, plus its config | wiring: settings, logging, defaults |

What the tester can do — the calls whose behaviour is not guessable; the
full surface is `$MYGO/docs/ui/testing.md`:

| Need | Calls |
|---|---|
| Pointer | `tt.Click("Save")`, `tt.ClickAt`, `tt.RightClick`, `tt.Drag`, `tt.Scroll` (touchpad, immediate) vs `tt.Wheel` (one notch, glides as the clock advances), `tt.Pinch` |
| Touch | `tt.FingerDown/ FingerMove/ FingerUp/ FingerCancel`, `tt.Touch(id, phase, p)` |
| Keyboard | `tt.Key`, `tt.Type`, `tt.Compose`, `tt.Command("copy")` |
| Menus | `tt.RightClick`, `tt.ChooseMenuItem("Move to", "Archive")` |
| The window | `tt.SetScale`, `tt.SetDark`, `tt.SetPreferences`, `tt.SetLocale`, `tt.SetRegion`, `tt.SetDirection`, `tt.SetReduceMotion`, `tt.SetInsets` |
| What it shows | `tt.Find` (a box), `tt.Image()`, `golden.Match(t, tt, "testdata/card.png")` (pixels against a golden file; a failure writes the frame as `*.got.png`), `tt.Texts`/`HasText`/`HasExactText`, `tt.AccessByRole`, `tt.Clipboard`, `tt.OpenedURLs`; announcements after `tt.UseScreenReader()` |
| Work | `tt.Stats` (frames, made, measured, shaped, painted, bindings), `tt.Untracked`, `tt.OwnedWrites`, `tt.StaticEffects`, `tt.StoreWrites` |
| Frames and time | `tt.Frame`, `tt.Advance(d)`, `tt.Timers`/`NextTimer`, `tt.Animating`, `tt.FrameRequested` |

Two clocks, and mixing them up is the usual flake:

- **View time is virtual.** Animations, tooltips, toasts, double clicks and
  `c.After` follow `tt.Advance`. `tt.Advance` runs the frames due on the way,
  then one more, so it moves the clock by `d` + 16 ms. Every input step ends
  with a frame and moves the clock 16 ms. After changing state from outside
  the view, call `tt.Frame()` first.
- **Goroutine time is real.** A job on its own goroutine is not driven by the
  virtual clock: wait for it through whatever the app already has — a done
  channel, a queue it drains — instead of sleeping to let a frame happen.

Signals worth asserting, because they catch bugs nothing else does:

- `tt.Untracked()`: a signal read in a body outside a binding — a value that
  will never update. `tt.OwnedWrites()`: a signal written where 1.0 forbids
  it. `tt.StaticEffects()`: a watch or effect that read no signal and never
  runs again.
- The window at its **minimum** size as well as its default. A control laid
  out under a fixed bar is invisible and unclickable, and only a `tt.Find` box
  comparison notices.
- `tt.FrameRequested()`/`tt.Animating()` for a view that never settles: an
  animation that restarts itself, a job that never reports.
- Text and boxes, over renders; `tt.Image()` only where the risk is drawing.

Tests that call `t.Parallel` and use a tester, recorder or signals call
`ui.TakeTurn(t)` first: every view in the process shares one signal graph.

Done when: the test fails before the fix and passes after, it drives the real
interaction rather than a helper, and `tt.FrameRequested()` is false wherever
the view should settle.

## Where the rest is

`$MYGO` is the copy § *What this version has* resolves.

| Material | Reached for |
|---|---|
| `.agents/skills/mygo-maintenance/SKILL.md`, if the project has it (installed by `mygo init`, refreshed by `mygo install-skills`) | the CLI's own guidance at the version the app runs: lifetime, identity, focus handles, input and actions, threading, testing. Where it and this skill overlap it is the copy that upgrades with the module — read it first when the two disagree. |
| `../mygo-components/SKILL.md` | which widget carries the meaning, layout, feedback, the official inventory |
| `../mygo-desktop/SKILL.md` | dialogs, notifications, menus, tray, global shortcuts, secrets, watching files, dark mode, power, network, documents, launchers, lifecycle beyond `Run` |
| `../mygo-web/SKILL.md` | web pages: bindings, the generated client, trust, custom protocols |
| `../mygo-plugins/SKILL.md` | the official plugins — fetch, websocket, sqlite, watch, and the all-Go packages — and writing one |
| `../mygo-motion/SKILL.md` | making a change move: transitions, springs, keyframes, timelines, gestures, animation testing |
| `../mygo-drawing/SKILL.md` | custom painting: `Draw`/`Painter`, canvases, shaders, shaped text, paint cost |
| `../mygo-mobile/SKILL.md` § *Build, run, publish*, § *Interface* | phones and tablets: the dev loop, store builds, the system's tabs and stacks, the phone kit, device APIs and plugins |
| the app's `AGENTS.md`, and the docs it names | its package layout, its environment/harness types, its sizes, its commands |
| `$MYGO/docs/windows.md` and `$MYGO/docs/ui/windows.md` | windows beyond the first: `NewWindow`, `WindowOptions` (`StateKey`, `Parent`, `Modal`, `Hidden`, `Position`), remembered bounds (`App.ClearWindowStates` resets), `SetInputRegion`, flyouts, panels |
| `$MYGO/docs/ui/` (same `$MYGO`) | the UI prose: `views.md` (runs once, elements, signals), `data.md` (signals, stores, async, effects), `styling.md` (style attributes and themes), `layout.md`, `testing.md`, `performance.md`, `accessibility.md`, `browsers.md`, catalogue `README.md`, and `migration.md` for pre-1.0 code |
| `$MYGO/docs/mobile/` (same `$MYGO`) | building for iOS or Android — the CLI targets, signing and store publishing, tabs and pushed windows, fingers and touch, device APIs (haptics, share, battery), the device plugins (maps, location, camera, biometrics, push, purchases), native code of your own |
| `$MYGO/docs/` (same `$MYGO`) | the non-UI prose: `getting-started.md`, `windows.md`, `app.md`, `menus.md`, `documents.md` (document-based apps), `i18n.md` (ICU catalogs, typed strings), `native.md`, `native-modules.md` (Go interfaces in Swift, Rust or Zig; experimental), `data-transfer.md` (clipboard and drag payloads), `audio.md`, `launchers.md` (Spotlight-style apps), `frontend.md`, `bindings.md`, `plugins.md` and `plugins/` (the official plugins), `updates.md` (auto-update via `mygo.Updater`), `distribution.md` (packaging, signing, installers), `github-actions.md` (release CI), `configuration.md`, `cli.md`, `architecture.md` (how MyGo works inside) |

## Verifying a change

```bash
go build ./... && go vet ./...
go test ./...
CGO_ENABLED=0 go test ./...   # the shipped build must not need cgo
go tool mygo vet .            # 1.0 native-UI checks; -json for CI
go tool mygo migrate-ui .     # lists pre-1.0 UI still to port; -write applies it
go run .                      # the real frame, GPU and all
go tool mygo dev -background  # the real app, taking no focus
go tool mygo dev -web         # the same UI in a browser tab; $MYGO/docs/ui/browsers.md
go tool mygo dev -platform ios  # or -platform android: a simulator, emulator or device; $MYGO/docs/mobile/

# Driving the built app from outside, as a screen reader does:
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
mygo-automation skills        # the guide matching the installed version
```

`mygo vet` checks the 1.0 model: signal reads in a body, elements made outside
a view, `Draw` reading signals, `ui.Current()` in a goroutine, writes where
they are forbidden, watches that read nothing, unstable `For` keys and style
attributes that panic. `mygo vet -json` reports both Go vet and these findings
as one JSON object for CI.

The automation CLI needs the app's opt-in: `plugins/automation` imported under
a build tag, run with `MYGO_AUTOMATION` naming a socket
(`$MYGO/docs/plugins/automation.md`). `snapshot` reads a window one line per
element (`@e2 [button] "Add"`), actions take the ref, and `--settle` prints
what changed.

A headless test proves text, boxes, focus, and that a click reached a handler.
It does not prove GPU rendering on the target, a native dialog round trip, or
anything about hardware the app talks to. Report those as unverified, and say
which of them still needs a human.

Done when: `go build`, `go vet` and `go test` pass, the cgo-free test build
passes, `mygo vet` is clean for the packages touched, and every tester-blind
path is named in the handoff as unverified.
