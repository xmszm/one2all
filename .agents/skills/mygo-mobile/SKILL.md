---
name: mygo-mobile
description: MyGo on iOS and Android — the dev loop, signing, store publishing, phone navigation and gestures, the ui/mobile kit, device APIs, plugins and Swift/Kotlin. Use when an app targets a phone, builds for a store, uses a phone idiom or reads a device API.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# MyGo on phones

The same app runs on iPhones, iPads, Android phones and tablets: the Go
code, its bound services and its events are the desktop's; windows of web
pages show in the system web view, windows of native UI draw with Metal
(iOS) or OpenGL ES (Android). Native UI is 1.0's retained, signal-based
engine on every platform: a view is `func()` and runs once, elements last
while mounted, and properties follow signals. Scope: what differs on
phones. Widget choice stays `../mygo-components/SKILL.md` (the inventory reconciles
the same); desktop services stay `../mygo-desktop/SKILL.md`, minus what phones lack,
below.

## Where the rest is

| Material | Reached for |
|---|---|
| `$MYGO/docs/mobile/` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | these pages in full: `README.md` (devices, dev loop, behaviour), `building.md` (signing, publishing, links, icons, extensions), `interface.md` (tabs, fingers, text, kit), `plugins.md` (device APIs, plugins, native code) |
| `$MYGO/docs/native-modules.md` | Go interfaces implemented in Swift and Kotlin — the deep half of device code |
| `$MYGO/docs/ui/` | the 1.0 model these pages assume: `views.md` (views run once, bindings), `data.md` (signals, stores, effects), `styling.md` (style attributes), `testing.md` (`ui.Tester`), `migration.md` (what 1.0 renamed or moved) |
| `../mygo-plugins/SKILL.md` | the registration-frame rules a plugin's Go half follows |
| `../mygo-usage/SKILL.md` § *Verifying a change*, § *Testing a view headless*, § *What this version has* | build/test commands, the two clocks in tests, the version protocol |

General 1.0 `ui` changes (style attributes, signals, `s.BreakAll`,
menu styling, `Context.ShapeRichText`, video keyframes) belong to those
UI pages and `../mygo-components/SKILL.md`; page APIs (`Page.Eval`,
`PageOptions.ZoomControl`) are `../mygo-web/SKILL.md`'s. This file carries the
phone deltas.

## Build, run, publish

`mygo` below is `go tool mygo` in a native-UI project, or the CLI from the
project's scripts in a web-frontend project.

```sh
mygo doctor                    # what a phone target is missing, and how to get it
mygo devices                   # what -device takes; -json for scripts
mygo dev -platform ios         # the booted simulator, or -device <name|UDID>
mygo dev -platform android     # the device/emulator adb reaches, or -device <serial>
mygo build -platform ios       # dist/ios-arm64/<slug>-<version>.ipa, signed
mygo build -platform ios/simulator   # dist/ios-simulator/<name>.app
mygo build -platform android   # dist/android/<slug>-<version>.apk and .aab
mygo build -platform android/arm64   # one ABI: arm64, arm or amd64
mygo publish -platform ios     # the .ipa to App Store Connect
mygo publish -platform android -track internal   # the .aab to a Google Play track
```

| Step | The rule that bites |
|---|---|
| Tooling | iOS needs a Mac with Xcode — the only cgo MyGo ever needs; Android needs Android Studio's SDK and NDK and a JDK from 17 on, on any system; `mygo doctor` warns, never fails, and a desktop build needs none of it |
| Dev loop | A Go change rebuilds and relaunches in about two seconds and **restarts the app** — `mygo.KeepState(a)` brings unexported fields and signal values back across restarts and system kills; `App.OnSaveState` / `App.RestoredState` for more control; a change of the host, a plugin, the resources or the configuration rebuilds the whole app; the development app is "<name> Dev" with identifier "<identifier>.dev" |
| `devUrl` on a device | The simulator reaches the Mac's dev server; a device is off its network stack — the dev server must listen on the network (`vite --host`) and Android reaches it through `adb reverse`; without `devUrl` the app embeds `frontendDist` |
| Build flags | `-version` sets the build's version in place of the config, as a release tag gives it; `-max-size` fails the build over a compiled program's MB budget; `-debug` keeps development features (web inspector, native-UI inspector) and makes Android's APK debuggable, still signed as a release; `-platform` takes `GOOS/GOARCH`, `ios/simulator` or `android/<abi>` |
| Signing, iOS | The `.ipa` takes the installed provisioning profile that best fits the identifier and `ios.distribution` (`app-store` by default, TestFlight's too); it carries a privacy manifest made from what the code uses unless `ios/PrivacyInfo.xcprivacy` exists; the CLI refuses a build naming Apple's private methods; a device's development build uses the profile that fits "<identifier>.dev", and a wildcard profile leaves `ios.associatedDomains` out |
| Signing, Android | Release builds need `android.keystore` with `MYGO_ANDROID_KEYSTORE_PASSWORD` and `MYGO_ANDROID_KEY_PASSWORD` — else they sign with the debug key, which Google Play refuses; from `minSdk` 24 the build leaves out the JAR signature (v1) unless `android.v1Signing`; the build checks native libraries for 16 KB pages and names any 64-bit library that is not (Google Play refuses it) |
| Publishing | App Store Connect needs `MYGO_ASC_KEY_ID`, `MYGO_ASC_ISSUER_ID`, `MYGO_ASC_KEY` (a `.p8` path, never on the command line); Google Play needs `MYGO_PLAY_SERVICE_ACCOUNT` (a JSON path or the JSON itself), `-track internal/alpha/beta/production/<closed track>`, and `-status draft` for an unreviewed app; `-file` uploads a build other than this version's; Play takes a first upload only from its own console, and `android.identifier` names the package it updates |
| Platform config | `ios`: `infoPlist` (permission strings), `team`, `provisioningProfile`, `associatedDomains`, `launchScreen`, `backgroundModes`, `multipleWindows`, `extensions`; `android`: `permissions`, `keystore`, `identifier`, `adaptiveIcon` (keep the mark in the middle 72/108), `appLinks`, `splash`, `abis`, `v1Signing`, `extractNativeLibs`; deep links need the host's `apple-app-site-association` / `assetlinks.json` |
| App extensions | Build one apart with Xcode; `ios.extensions` names its path and provisioning profile, the CLI copies it into `PlugIns/` and signs it with the app's certificate; its identifier must start with the app's and a dot, and its version and build should match; the development app `<id>.dev` carries it as `<id>.dev.<suffix>` |
| Executables | An app that execs a program ships it as `jniLibs/<abi>/lib<name>.so` and sets `android.extractNativeLibs` (Android execs only `nativeLibraryDir`, from targetSdk 29); link it with `-Wl,-z,max-page-size=16384`; `android.abis` limits the build to the ABIs it has |

## How phones behave

- **One screen**: the window shown last fills the screen; `Window.Push` /
  `Pop` is the navigation. Sizes, positions and title bars have no say;
  `Window.Bounds` is the screen's. A pushed window can hide the tab bar
  with `WindowOptions.HideTabsWhenPushed`; a router page with
  `Route.HideTabs`.
- Native UI lays out inside the safe area (`Context.SafeArea` reads the
  bars, cutout and keyboard); pages lay out inside the bars and above the
  keyboard on Android. `Sheet`, `Drawer` and `BottomBar` pad or reach
  under those edges themselves.
- **Android's back** pops the pushed window, then goes back in a page,
  closes what Escape closes in native UI, goes back in a `ui.Router`, then
  backgrounds the app — and the system's predictive back follows the
  gesture.
- **Lifecycle**: the app never quits itself. Background is
  `Power.OnSuspend`, return is `App.OnActivate` and `"resume"`; frames
  stop in between. The system may end a backgrounded app:
  `App.OnSaveState` keeps what the next launch finds in
  `App.RestoredState`. `App.OnMemoryWarning` fires as memory runs short —
  native UI drops its textures and text caches and makes them next frame.
- **Deep links** (`urlSchemes`) open the app with `App.OnOpenURL`.
- **What phones lack does nothing**: menu bars, trays, the Dock, global
  shortcuts, the updater (stores update apps).
- Dialogs: `Dialog.Open` gives copies of chosen files in temporary files;
  `Dialog.Save` a temporary file to write; `Dialog.SaveCopy` asks where a
  file the app made goes. `WatchFiles` watches the app's directories as on
  the desktop. Secrets go to the Keychain (iOS) and to storage encrypted
  with a keystore key (Android). Notifications ask the first time.
- **Android loads no custom schemes**: the app's frontend and other
  schemes are served at `https://<scheme>.localhost`; a form posted to an
  app scheme arrives without its body — post with `fetch` or through bound
  methods.

## Interface

A view is `func()` and runs **once**; elements go into the implicit
current parent and last while mounted. State is signals; a property takes
a value, or a function, `*ui.Signal` or `*ui.Memo` giving one (a
**binding**), and handlers are methods (`.OnClick`, `.OnSubmit`,
`.OnChange`, `.OnKey`, `.Focus`, `.Ref`). State that changes what the view
makes goes through `ui.Show`, `ui.For` and `ui.Dynamic`; a plain `if` or
`for` over a constant is fine. Looks are style attributes from package `style`,
imported as `s`. Give the view to a window with `ui.View`:

```go
func (app *fruits) view() {
    ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
        ui.Text(app.title)
        ui.Textf("%d fruits", app.count)
        ui.Show(app.empty, func() {
            ui.Text("Nothing here").Style(s.TextColor(s.Palette.TextMuted))
        })
        ui.For(app.items, func(f Fruit) int { return f.ID }, func(f Fruit) {
            mobile.ListRow(mobile.RowOptions{Title: f.Name}).OnClick(func() { app.open(f) })
        })
    })
}
// mygo.NewWindow(mygo.WindowOptions{Content: ui.View(app.view)})
```

State: `ui.NewSignal`, `NewSignalFunc`, `NewMemo`, `NewMemoFunc`, `NewStore`
with `Select`/`Update`, `NewAsync`/`NewAsyncFunc` with `Loading`/`Errored`,
`Watch`, `Effect`, `Flush`, `OnCleanup`. `Get` reads and follows, `Peek`
reads untracked; `Set` and `Update` write. `ui.Current()` returns the
window's `*ui.Context` while a view, handler, effect, timer or frame runs;
capture it before a goroutine and return with `c.Post`; `c.After`,
`c.Theme()` and `c.Preferences()` are there too.

- **Tabs and stacks**: `mygo.NewTabs(TabItem{Title, Symbol|Icon, Window},
  …)` shows the system's tab bar; call it once the app is ready
  (`App.WhenReady`), with the windows it names made `Hidden`.
  `list.Push(win)` pushes onto a tab's stack; the back button / iOS edge
  swipe / Android back pops and closes it. `tabs.SetBadge(i, "3")`
  counts, `tabs.SetTitle(i, title)` retitles after `NewTabs`, and
  `tabs.OnSelect` hears changes. A tab names an SF Symbol for iOS and a
  72×72 PNG (template-drawn) for Android and iOS without the symbol.
  `WindowOptions.HideTabsWhenPushed` hides the bar while a pushed window
  shows, as UIKit's `hidesBottomBarWhenPushed`; on desktops the same calls
  degrade (a tab selects a window, a push shows one).

  ```go
  tabs, _ := mygo.NewTabs(
      mygo.TabItem{Title: "Fruits", Symbol: "leaf", Icon: leafPNG, Window: list},
      mygo.TabItem{Title: "Web", Symbol: "globe", Icon: globePNG, Window: web},
  )
  tabs.SetBadge(1, "3")
  list.Push(mygo.NewWindow(mygo.WindowOptions{
      Title: fruit, Content: ui.View(app.detail(fruit)), Hidden: true,
      HideTabsWhenPushed: true,
  }))
  ```

- **System stack**: `app.router.SystemStack = true` makes the router's
  history the system's navigation, `Route.Title` naming the bar; show no
  bar of your own while `router.InSystemStack()`. `Route.HideTabs` hides
  the tab bar for the page while it shows; it takes a bool, or a signal,
  memo or function giving one. On desktops and in browsers, nothing
  changes.

  ```go
  app.router.SystemStack = true
  if !app.router.InSystemStack() {
      ui.Row().Children(func() {
          ui.BackButton(app.router)
          ui.Text(app.router.Title)
      })
  }
  app.router.View(func(r *ui.Route) {
      switch {
      case r.Match("/"):
          r.Title("Notes")
          app.list()
      case r.Match("/notes/{id}"):
          r.Title("Note")
          r.HideTabs(true)
          app.note(r.Param("id"))
      }
  })
  ```

- **Fingers**: a tap is a click, reaching what it nearly touches by
  14 DIPs; a moving finger locks to its axis and the innermost scroller of
  that axis, flings on lift, and stops on landing without tapping; past
  the ends content rubber-bands. Held still for half a second, a finger
  long-presses: `Element.OnLongPress(func())`. Two fingers pinch and turn
  through `Element.OnPinch(func(ui.Pinch))`; `Pinch.Scale` is relative
  and `Pinch.Rotation` is in radians. From the left edge on iOS, a finger
  follows a router page back; a tap on the status bar scrolls to the top.

  ```go
  c := ui.Current()
  ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).PullToRefresh(app.refreshing, func() {
      go func() {
          items := fetch()
          c.Post(func() { app.items.Set(items); app.refreshing.Set(false) })
      }()
  })
  ```

  `Element.PullToRefresh(refreshing *ui.Signal[bool], fn func())` adds the
  pull; setting `refreshing` back to false dismisses the indicator.

- **Keyboard**: the input's client speaks to the system's suggestions and
  input methods; steer with
  `ui.TextInput(app.email).Keyboard(ui.KeyboardEmail).ReturnKey(ui.ReturnNext).Capitalize(ui.CapitalizeNone).Autocorrect(false).Autofill(ui.AutofillEmail)`.
  `ReturnNext` moves focus on, `.Password(true)` is a secure entry, and a
  hardware keyboard's keys work as on the desktop.

### Widgets of phones

Package `ui/mobile` is what phones' interfaces are made of and desktops'
aren't, built on `ui`'s public API; apps that don't import it don't pay
for it. `mobile.SetLook(mobile.Cupertino)` chooses a design whatever the
system (`Material`, or `Automatic` to follow it); `mobile.Current()` reports
the look. `Sheet` and `Drawer` pad their content for `Context.SafeArea`;
`BottomBar` draws under the home indicator and hides while the keyboard
shows.

| Widget | It is |
|---|---|
| `Sheet(open *ui.Signal[bool], o SheetOptions, content func())`, `ActionSheet(open *ui.Signal[bool], o ActionSheetOptions, actions ...Action)` | Bottom panels. `SheetOptions.Detents []float32` are fractions of the window's height (`{0.45, 0.9}`), plus `NoGrabber`, `NoDismiss`, `Background`, `Label`; a finger drags among detents and away, setting `open` false |
| `Drawer(open *ui.Signal[bool], o DrawerOptions, content func())` | A panel sliding from the side; `DrawerOptions{Width, End}` |
| `PageView(page *ui.Signal[int], count int, build func(i int))`, `PageDots(page *ui.Signal[int], count int)` | Pages a finger swipes between, built only as they come near |
| `SwipeRow(s *SwipeState, o SwipeOptions, content func())` | A row swiped aside to reveal `SwipeOptions{Leading, Trailing []SwipeAction}`; a nil `SwipeState` is the row's own, and `Close()` / `Open()` inspect or reset it |
| `Wheel(value *ui.Signal[int], items []string)`, `DatePicker(value *ui.Signal[time.Time])`, `TimePicker(value *ui.Signal[time.Time])` | Spinning wheels with a haptic tick as the choice changes; `DatePicker` keeps the time of day, `TimePicker` the date, and times write 12 or 24 hours as the user's region does |
| `TopBar(o TopBarOptions)`, `BottomBar(selected *ui.Signal[int], buttons ...BarButton)`, `FloatingButton(label string, icon func(p *ui.Painter, r ui.Rect, color style.Color))` | Bars the app draws, for one window that routes within it |
| `ListRow(o RowOptions)`, `Section(header string, rows func())` | Rows and their groups, with a press's look; `RowOptions{Title, Subtitle, Leading, Trailing, Disclosure}` |
| `Ink(el ui.Element) ui.Element` | Material's ripple |
| `Switch(on *ui.Signal[bool], label string)` | The system's switch |
| `Zoomable(z *ui.Signal[Zoom], o ZoomOptions, content func())` | Content fingers pinch, turn and drag, as a photo; `ZoomOptions{Min, Max, DoubleTap, Rotate}`, and `Zoom.Rotation` is in degrees |

On iPad a window can be a scene of its own beside the app's others:
`"ios": {"multipleWindows": true}` in the config and `OwnScene: true` on
the window. Pictures from the network take `ui/netimage.Image`
(`../mygo-components/SKILL.md`), which caches on disk and shows offline; it loads
the URL it was made with, so key it by the URL.

## Device APIs and plugins

The device APIs are package-level, as on desktops, except the window's
`Context.SafeArea`; they do nothing on desktops, or report
`errors.ErrUnsupported`:

| | |
|---|---|
| `mygo.Haptics` | `Selection`, `Light`, `Medium`, `Heavy`, `Success`, `Warning`, `Error` — a choice's tick, an impact, or how a task ended, felt |
| `mygo.SystemBars` | `SetStyle(BarStyleAuto/Light/Dark)` for the bars' icon color, and `SetHidden(bool)` |
| `mygo.SetOrientations` | How the screen may turn: `OrientationPortrait`, `OrientationPortraitUpsideDown`, `OrientationLandscapeLeft/Right`, `OrientationLandscape`, `OrientationAny` |
| `mygo.Share` | The system share sheet of `ShareOptions{Text, URL, Files, X, Y}` |
| `mygo.Network` / `mygo.Power.Battery` | Online and metered; the battery's level and low power mode |
| `mygo.SetBarItems` | The window's system navigation bar's buttons |
| `Context.SafeArea` | What covers the window's edges, a `ui.Reader[ui.Insets]` — draw above the view with `ui.Overlay` |

What needs permissions or a large dependency is a plugin, which the app
has only if it imports it, and which adds its usage descriptions and
permissions to the app:

| Package (`plugins/…`) | What it does |
|---|---|
| `maps` | A map in native UI with pins — MapKit; osmdroid with OpenStreetMap tiles, no key |
| `location` | Where the device is, and following it |
| `imagepicker` | The system's photo/video picker, no permission needed, and its camera screen |
| `camera` | A live native-UI preview, photos, and QR codes: `camera.Options.OnCode` receives a `camera.Code` for every code in a frame, once each, on both iOS and Android, and again after it was out of view for a second |
| `videoplayer` | Video in native UI |
| `biometrics` | Face ID, Touch ID, fingerprints, the passcode |
| `sensors` | Accelerometer, gyroscope, magnetometer |
| `push` | APNs and Firebase tokens, messages and taps; iOS needs the Push Notifications capability in the profile, Android a Firebase project |
| `purchases` | In-app purchases and subscriptions |
| `permissionflow` | Whether the app may use the camera, microphone, photos…, asking, and the system's settings |
| `preferences` | Small values kept between runs, every platform |
| `sqlite` | SQLite with full-text search, 64-bit, compiled into the app |
| `background` | Go code run while the app is closed, as the system finds time |

## Native code

Device code is best a **native module**: a Go interface, implemented in
Swift (iOS) or Kotlin (Android), that Go calls as any Go value —
`mygo native new -lang swift,kotlin torch`, the interface marked
`//mygo:native` (and `//mygo:mainthread` where it belongs there), built
from its sources by `mygo dev` and `mygo build`, its Info.plist keys,
entitlements and Gradle dependencies joining the app's.
A plugin can also bring Swift and Kotlin that Go calls with JSON
(`mygo-plugin.json` names the sources and the class), through
`mygo.Native("torch").Call(ctx, "set", args, &out)` and `.On` for events;
`PluginHost.registerView` registers a type of system view;
`mygo.NewPluginView(w, "kind", args)` makes one for a window of native UI,
and `ui.WebView` places it under the content, as `plugins/videoplayer`
does. Both are `$MYGO/docs/mobile/plugins.md` and
`$MYGO/docs/native-modules.md`'s to detail; desktop native modules are
`../mygo-desktop/SKILL.md`.

C reaches phones in a native module (Kotlin builds it with CMake and the
NDK, Swift takes C targets or a binary framework). A C library linked
into Go with cgo may need Android's JVM: `mygo.JavaVM()` returns the
process's `JavaVM*`, and `mygo.AndroidContext()` a JNI global reference to
the application's `Context`, valid for the process's life. Both are 0 on
other platforms and may be 0 before `main`; call them from `main` or
later, attach C threads with `AttachCurrentThread` and detach them, keep
a `JNIEnv` within one call or `runtime.LockOSThread`, never delete MyGo's
context reference, and expect `FindClass` there to find the system's
classes but not the app's.

## Testing

Unit tests run views in a `ui.NewTester` as on the desktop, with a virtual
clock that starts at `time.Unix(1_000_000, 0)`:

```go
func TestSheet(t *testing.T) {
    tt := ui.NewTester(app.view, 390, 844)
    tt.SetInsets(59, 0, 34, 0) // status bar, bottom indicator
    tt.SetLocale("fr")
    if err := tt.Click("Open"); err != nil {
        t.Fatal(err)
    }
    tt.FingerDown(ui.Point{X: 200, Y: 700})
    tt.FingerMove(ui.Point{X: 200, Y: 400})
    tt.FingerUp(ui.Point{X: 200, Y: 400})
    tt.Advance(400 * time.Millisecond)
    if tt.Animating() || tt.FrameRequested() {
        t.Error("the sheet keeps asking for frames")
    }
    if !tt.HasText("Fermer") {
        t.Errorf("texts %q", tt.Texts())
    }
}
```

`tt.Advance` and the frames input steps run follow
`../mygo-usage/SKILL.md`. For fingers, `tt.FingerDown`/`FingerMove`/
`FingerUp`/`FingerCancel` and `FingersMoving` drive pans, flings and
overscroll; `tt.Pinch(p, scale)` two fingers; `tt.SetInsets(top, right,
bottom, left)` the phone's bars and cutout.

`golden.Match(t, tt, "testdata/card.png")` compares pixels — generate
goldens **on the platform that runs the tests** (`MYGO_UPDATE_GOLDEN=1`),
text differs from one to another.

`ui.NewRecorder(view, ui.RecorderOptions{Width: 390, Height: 844, Scale: 3})`
makes frames without a window, as `plugins/render` does. Its view runs
**once**, as a window's; `Recorder.Do(fn)` sets signals between frames,
and `Recorder.Frame(at, fn)` runs `fn` as a handler before the frame; the
view is not rebuilt. A frame that changes nothing returns the scene of
the frame before. `plugins/render` draws frames on several cores with
`Options.Workers`, and holds still frames unless
`Options.ConstantFrameRate`. On iOS the display link ticks at the
content's frame rate and frames are paced by the display; on Android a
frame that changes nothing draws nothing.

Frame stats reach a simulator through
`SIMCTL_CHILD_MYGO_FRAME_STATS=1` and a device through
`adb shell am start … --es mygo.env MYGO_FRAME_STATS=1`; `MYGO_FRAME_STATS=1`
logs frames slower than 8 ms with what took the time. End-to-end tests
drive the running app from another process, simulators and devices alike,
through the automation plugin (`$MYGO/docs/plugins/automation.md`); a
four-finger tap opens the inspector in a development build.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says. The tester
proves views, fingers, text and frame cost; it does not prove store signing,
a real device's permissions prompt, or the stores' review rules — report
those as unverified for a human with the credentials. Done when: `mygo build`
for each target succeeds, the tests pass on the platform they target, and
each service the change calls is supported on every target the app ships,
or guarded by `ErrUnsupported` and named in the handoff. The version protocol, including which
release `go.mod` pins, is `../mygo-usage/SKILL.md` § *What this version has*.
