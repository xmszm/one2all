---
name: mygo-motion
description: Add motion to MyGo native UI — style transitions, enter and exit, animated values, poses, keyframes, timelines and gestures, and the tester's clock. Use when something should move, appear, disappear, glide, fly or be dragged.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Move it with MyGo

The view says where things are; motion finds the way. A 1.0 view runs
once: elements last while mounted, and motion comes from style changes,
signal bindings and animated values. A `ui.Transition` steps retained
tracks and repaints without running a binding or a component; an
animated value moves at paint time, followed only by the bindings that
read it. Nothing draws while the window is out of sight.

Scope: making a change move. Which widget carries the meaning is
`../mygo-components/SKILL.md`; painting beyond widgets is `../mygo-drawing/SKILL.md`; build
and test commands are `../mygo-usage/SKILL.md` § *Verifying a change*.

## Where the rest is

| Material | Reached for |
|---|---|
| `$MYGO/docs/ui/motion.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | everything here in depth: gestures, staggering, frame loops, out-of-sight rules |
| `$MYGO/docs/ui/transitions.md` | style transitions, layout-change motion, enter/exit, shared elements |
| `$MYGO/docs/ui/transforms.md` | `s.Pose`/`s.X`/`s.Scale`/`s.Rotate`/`s.Skew`, 3D, `s.BackfaceHidden`, `ui.Transforms`, `ui.Matrix` |
| `$MYGO/docs/ui/drawing.md` | `Draw`, `p.AnimationFrame()`, `p.RepaintAfter(d)`, `p.ReduceMotion()` |
| `$MYGO/examples/timeline`, `$MYGO/examples/gallery` (same `$MYGO`) | one playhead driving an intro; the Motion page — springs retargeted and thrown, keyframes, timelines, shared elements |

Version protocol at `../mygo-usage/SKILL.md` § *What this version has*: read what you
use in the copy `go list -m -f '{{.Dir}}'` names.

## Reconcile first

Most motion is already built in; hand-rolling it repeats the hand-rolled
widget mistake:

| The change | Already moves by |
|---|---|
| Element moves, resizes or recolours because layout or a state says so | `ui.Animate(&ui.Transition{…})` on the element; `Position` for layout movement, `Size`/`Width`/`Height` for size |
| Text, icon or image content swaps | `ContentTransition` — fade, icon grow, `Numeric` rolling digits, or `Morph` turning one text into another character by character |
| Rows enter or leave a `For` or list | `s.Enter`/`s.Exit` on the rows with a `Transition`; `For` neighbours glide with `Position: true`; a `List` glides with `.MoveAnimation(a)` |
| Spinner, progress, pressed and hover states | the widget's own — check before adding any; by hand, `s.Hover`/`s.Pressed` for states and `ui.Loop` for a spinner |

`ui.Transition` animates what paints by default — `Colors`, `Opacity`,
`Radius`, `Shadow`, `ClipInset` and `Pose` — and `Position`, `Size`,
`Width` or `Height` only when named. A change of `s.ClipInset` wipes the
element in or out; the zero `Animation` is `ui.Smooth`'s spring.

Done when: every motion in the change names the mechanism it uses — a row
above, or why none covers it.

## The timing table

Durations live as package-level named values, not inline literals — motion
as spec, tuned in one place. The gallery's motion page does this (`slide`,
`pop`, `rise`):

```go
var (
	slide  = ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseInOut}
	pop    = []ui.Keyframe{{Value: 0}, {At: 100 * time.Millisecond, Value: 1.2, Ease: ui.EaseInOut}, {At: 200 * time.Millisecond, Value: 1}}
	riseIn = []ui.Keyframe{{Value: 0}, {At: 600 * time.Millisecond, Value: 1, Ease: ui.EaseIn}}
)
```

Springs: presets `ui.Smooth` (no bounce), `ui.Snappy` (a little),
`ui.Bouncy` (visible); describe them as perceived —
`SpringOptions{Duration, Bounce}` — over physical
`Stiffness`/`Damping`/`Mass`. A spring's `Duration` is its period, not
the time it takes to rest. A spring keeps its velocity when its target
changes mid-flight. A curve's `Delay` holds a new target before heading
for it; `Oklab` mixes colours on the way in Oklab.

Done when: no duration literal appears twice, and every spring is a preset
or a named value.

## Target, not tween

State holds the target; a transition or an animated value goes there;
MyGo draws frames until it does. Nothing schedules frames by hand:

```go
x := ui.NewAnimated(0, ui.Snappy)
ui.Box().Style(s.Of(
	s.Width(40), s.Height(40), s.Background(s.Palette.Accent),
	s.X(func() float32 { return x.Get() }),
))
ui.Button("Move").OnClick(func() { x.Set(200) })
```

`ui.AnimateTo(func() float32 { … }, a)` follows a function of signals
instead, heading to each value it returns; `ui.Spring(fn, opts...)` is
`AnimateTo` with a spring. Make the value once, in the component; it
belongs to the window that made it and stops when the component, branch
or row goes. `Get` reads it tracked, `Peek` untracked; `Target` says
where it is going, `Velocity` how fast, and `Settled` whether it rests;
`Jump(v)` moves it at once, and `Stop` stops it where it is. To act on
arrival, watch `Settled` —
`ui.Watch(x.Settled, func(rest, _ bool) { … })`:

| Need | Mechanism | The rule that bites |
|---|---|---|
| A value a style cannot say — a `Draw`'s number, a text's number, a drag handed to a spring | `ui.NewAnimated(v, a)`, `ui.AnimateTo(fn, a)`, `ui.Spring(fn, opts...)`; `Set`/`Get`/`Peek`/`Target`/`Velocity`/`Settled`; `Jump`/`Stop`; `ui.NewAnimatedColor`/`ui.AnimateColorTo` for colours | `Get` in a binding (or `ui.Textf`) runs it every moving frame; `Peek` in `Draw`; a style colour animates with its `Transition` |
| Move or fade one element with an animated value, no binding or layout | `ui.LivePose(ui.AnimatedPose{X: x, …})` and `ui.LiveOpacity(fade)` | Give each once per element, out of states and `s.When`; they go over the style's pose and opacity so `Enter`/`Exit` still play |
| A style changes with a state, binding or theme | `ui.Animate(&ui.Transition{Animation: a, Position: true, Size: true, …})`; `s.Hover`, `s.Pressed`, `s.Focused`, `s.Disabled`, `s.Checked`; `s.Dynamic` for a bundle from signals | Paint properties by default; `Position`/`Size`/`Width`/`Height` must be named; window resizes never animate |
| Appears or disappears | `s.Enter(…)`, `s.Exit(…)`; `s.Collapse` in one; `s.Blur`; `ExitDuration`/`ExitEase`/`ExitDelay`; `AfterExits`; `Flip` for an overlay; `el.ChildExit(attrs…)` | `Enter` plays only in a parent that existed last frame; a leaving element takes no layout, input, focus or access; without both an `Exit` and a `Transition`, it is gone at once |
| Flies from where another element showed | `ui.Animate(&ui.Transition{Match: yourID, Fly: true, ScaleContent: …})`; pages: `router.Transition = ui.PageMatch` | Give the identity a type of your own; with `Fly` on both, the old goes with the new, fading out under it |
| A pose, 3D or a face turning over | `s.Pose(s.Transform{…})`, its parts `s.X`/`s.Scale`/`s.Rotate`, `ui.Transforms([]s.Transform{…})`, `s.BackfaceHidden` | A pose translates, then rotates, skews and scales; `ui.Transforms` keeps the order written |
| Lift on hover, press scale — no relayout | `s.Hover(s.Y(-4), s.Scale(1.02))`, `s.Pressed(s.Scale(0.97))`, with `ui.Animate(&ui.Transition{Pose: true})` | Pose moves at paint; siblings stay where layout put them |
| Brought into view, gliding | `el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, Animation: &a})`, `el.ScrollTo(x, y, a)`; `ui.NewScrollState()` with `ui.ScrollView().TrackScroll(st)` | `ScrollIntoView` needs its options and returns nothing; read `ScrollState` in bindings |
| Brings itself in as it scrolls | `el.InView(ui.InViewOptions{Margin, Amount})` → `Reader[bool]`; a binding or `ui.Watch` | Read it in a binding or effect, not a `Dynamic` that would remount the part |
| Timed sequence on one value | `ui.Keyframes(frames, opts...)`; replay with `x.Play(frames, opts...)` | First `At` zero, times strictly increase; `Repeat`/`Alternate`/`Delay`/`RepeatDelay` |
| Many values, one playhead | `tl := ui.NewTimeline(ui.TimelineOptions{…})`; `tl.Tween(ui.Tween{…}, ui.AfterPrevious(…))` | Returns a `*ui.Memo[float32]`; placements are `ui.TweenPlacement` (`AfterPrevious`, `WithPrevious`, `AtTime`, `AtLabel`); `Repeat`/`Alternate`/`Delay`/`RepeatDelay` configure it, `Paused` only starts it paused; `Play`/`Pause`/`Restart`/`Reverse`/`Seek`/`SeekProgress` control it |
| Drag, throw, swipe away | `el.Draggable(offset, ui.DraggableOptions{Axis, Bounds, Rigid, Snap, Animation, Dragging, OnDragEnd, Shown, OnSettle})`; phones: `mobile.SwipeRow` | Commit the removal in `OnSettle`, not on release; `Dragging` follows the press and `Shown` the glide; `ui.Project` and `ui.Rubberband` for gestures of your own |
| A change must not show as motion | `c.DisableAnimations()` before changing it | Restoring state, jumping to a search result |

An element leaving with `s.Exit` stays painted where it was until its
tracks reach `Exit`; its siblings take its room at once, or `s.Collapse`
gives the room back over the animation instead. Given a `Transition`,
`Enter` and `Exit`, a `Dialog`'s panel fades its backdrop in and out with
it. `AfterExits` holds a newcomer until its siblings have left;
`ChildExit(attrs…)` sends leaving children to a style chosen as they go,
and applies only to children with their own `Exit` and `Transition`.
`ExitDuration`/`ExitEase`/`ExitDelay` time the way out apart from the
way in; `s.Blur` crosses an element through a blur; `Flip` mirrors an
overlay's `Enter`/`Exit` pose when it opens on the other side of its
anchor.

`Match` takes a type of your own: the element appearing comes from the
box and colors of the one with an equal `Match` that showed before, even
from another parent. `Fly` makes it come from that one's whole look too,
fading in over the old one, which goes with it, fading out under it
rather than as its `Exit` says; `ScaleContent` scales the element laid
out once rather than at each size.

`ui.Keyframes` returns an `*Animated`; `ui.Loop(period, ease)` repeats
0→1 for the component's life, resting at 1 under Reduce Motion, as the
loading plugin's spinners stand still. A timeline's `Time`, `Progress`
and `Settled` are tracked reads; `Duration` and `Playing` are not.

`Draggable` takes the `*Signal[ui.Point]` directly: the offset is where
the element goes, `Shown` where it shows as it glides, and `OnSettle`
runs as it rests. `Dragging` follows whether the pointer drags;
`OnDragEnd` gets the release velocity; `Animation` (Smooth when zero)
takes over at that velocity; `ui.Nearest(...)` chooses the nearest of a
sheet's rest points. `Transitioning()` returns a `Reader[bool]`, so a
pager settles from `ui.Watch(moving.Get, …)`. A cover flow turned by
`Shown` needs no pointer handler of its own. A `List` row joins a
`Match` as its items change, so an element can animate from one row to
another.

A `Watch`, `Effect` or memo follows only the signals its last run read:
read them first. A compute that returns on a plain Go value before
reading a signal — `if !dragging { return ui.Point{} }` on a captured
`bool` — depends on nothing and never runs again; keep the flag in a
signal.

## Frames and cost

- A `ui.Transition` steps retained tracks: moving frames repaint, and
  lay out only for `Size`/`Width`/`Height`; a `ContentTransition` paints
  only. Neither runs a binding or a component.
- An animated value's moving frames run only the bindings that read it.
  `ui.LivePose(ui.AnimatedPose{…})` and `ui.LiveOpacity` of an
  `*Animated` run none, set no style and lay nothing out; a
  function/signal/memo form runs a small binding that sets only the pose
  or opacity. An attribute given a function runs a binding and merges the
  style.
- `Draw` does not track signals. Read with `Peek`, and call
  `el.Repaint()` from an `Effect` or handler, or pace it from `Draw` with
  `p.AnimationFrame()` or `p.RepaintAfter(d)`; a repainting `Draw` runs
  no binding and lays nothing out.
- `ui.OnFrame(fn)` runs a simulation, game or hand-moved drawing once a
  frame while the window shows: `fn` gets `f.Now` and `f.Delta`, returns
  whether to keep going, and the `*FrameLoop` has `Start`, `Stop`,
  `Running`. All loops run in one batch before the frame's transitions.
- Out of sight, nothing draws. Transitions and animated values are
  solved by wall-clock time and resume where time puts them; `OnFrame`
  pauses, and its next `Delta` includes the time the window was hidden.
- Compute motion from timestamps — `c.Now()`, `p.Now()`, `f.Now` — never
  from frame counts.
- Polling, saving and jobs: never from the view, `After`, or `Draw` —
  they stall out of sight. Run them from the app, and show results with
  `c.Post` or `Window.Update`.

## Less motion

`c.Preferences().ReduceMotion`: `Pose`, `Position` and `Size` snap to
their ends; `Colors`, `Opacity`, `Radius` and `Shadow` still ease, and a
`ContentTransition` crossfades instead of rolling, morphing or scaling.
Animated values go to their targets at once, keyframes and timelines end
at their last values, and `ui.Loop` rests at 1. For a value that moves
nothing on screen, such as an opacity, set `Animation.NonMotion`,
`KeyframeOptions.NonMotion` or `TimelineOptions.NonMotion` to keep it
moving. Motion computed by hand reads `p.ReduceMotion()` too.

## Testing

Protocol and `ui.NewTester` at `../mygo-usage/SKILL.md` § *Testing a view headless*;
the two clocks apply in full. A tester's virtual clock starts at
`time.Unix(1_000_000, 0)`; `tt.Advance(d)` moves it by `d`, runs the frames
due on the way at their times, then runs a frame (so `d` + 16 ms in all), and
every input step also ends with a 16 ms frame. `tt.Animating()` is true while a
transition, an animated value, a timeline or a frame loop moves;
`tt.FrameRequested()` is whether the last frame asked for another or
callbacks are posted. A timer waiting is neither: `tt.Timers()` counts
them, `tt.NextTimer()` says how long to advance for the first.

`tt.Stats()` counts the work — `Frames` that laid out or painted,
`Bindings`, `Made`, `Reused`, `Painted` and the rest — so snapshot it
before and after an action to assert a budget. `tt.SetReduceMotion(true)`
toggles the preference. `tt.Frame()` drains posted callbacks, advances
16 ms, runs due timers, and lays out and paints. A test that runs in
parallel and uses a `Tester`, a `Recorder` or signals calls
`ui.TakeTurn(t)` first.

`ui.Recorder` runs the view once and makes the frames you name at their
times, deterministic run to run: `rec.Frame(at, fn)` runs `fn` to change
state first, and a frame that changes nothing returns the scene of the
frame before; `rec.Do(fn)` batches state for the next frame;
`rec.Animating()` and `rec.Stats()` answer as a tester's do.
`plugins/render` encodes the scenes.

Done when: the test advances the clock rather than sleeping, drives the
real gesture (`tt.ClickAt`, `tt.Drag`, `tt.Scroll`) rather than a helper,
and settles — or asserts the loop that intentionally never does.

## Renamed in 1.0

| Pre-1.0 | 1.0 |
|---|---|
| `ui.Effect`, a shader effect | `ui.ElementEffect`; `ui.Effect(fn)` is a reactive effect |
| `ui.Motion{Enter, Exit}`, `Transition(ui.ElementTransition{…})` | `s.Enter(…)`/`s.Exit(…)` and `ui.Animate(&ui.Transition{…})` |
| `ui.Transition`, router page transitions (`ui.TransitionFade`…) | `ui.PageTransition` (`ui.PageAuto`, `ui.PageFade`, `ui.PageMatch`, `ui.PageNone`) |
| `ui.Transform` | `ui.Matrix`; `ui.Identity` is the one that changes nothing, the zero collapses |
| `ui.Placement` | `ui.TweenPlacement`; `ui.Placement` now places popovers and menus |
| `ui.Current` (aria-current) | `ui.AccessCurrent`; `ui.Current()` is the window's `*ui.Context` |
