---
name: mygo-desktop
description: Reach the desktop from a MyGo app — dialogs, notifications, clipboard, shell, menus, tray, secrets, power, network, displays, auto-update, window lifecycle and shipping. Use when the app must ask the OS, react to the system, manage its process, or build for release.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Desktop services

A MyGo app reaches the operating system through package-level services, each
safe from any goroutine: `mygo.Dialog`, `Notification`, `Clipboard`, `Shell`,
`Screen`, `Theme`, `Power`, `NowPlaying`, `Network`, `Secrets`, `WatchFiles`,
`GlobalShortcut`, and the app's windows, menus, tray icon and lifecycle hooks.
This skill routes a need to its service and carries the rules that bite; the API
surface stays in the module docs.

Scope: services outside the window, and the build that ships it; widgets
inside it are `../mygo-components/SKILL.md`.

## Where the rest is

| Material | Reached for |
|---|---|
| `references/services.md` | every service, its call, and the rule that bites — the route from a need to the module docs |
| `$MYGO/docs/native.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | every service above: options, returns, per-platform notes |
| `$MYGO/docs/native-modules.md` | a Go interface implemented in Swift, Rust or Zig — platform code Go lacks; experimental, may break in any release |
| `$MYGO/docs/windows.md` | `WindowOptions` beyond the content: placement and aspect ratio, corners, activation, taskbar buttons, remembered bounds, page full screen |
| `$MYGO/docs/menus.md` | menu templates, roles, accelerators, context menus, tray icons |
| `$MYGO/docs/app.md` | lifecycle hooks, quitting, single instance, deep links, file associations, recent documents, login, directories, Dock and taskbar |
| `$MYGO/docs/documents.md` | document-based apps: `NewDocuments`, autosave, recovery copies, the File menu, files changed by other apps |
| `$MYGO/docs/launchers.md` | launcher apps in the manner of Spotlight or Raycast: the panel, the shortcut, finding and launching installed apps |
| `$MYGO/docs/data-transfer.md` | clipboard and drag payloads beyond text and images |
| `$MYGO/docs/audio.md` | the `audio` package: sounds, streams, players, codec imports |
| `$MYGO/docs/updates.md`, `$MYGO/docs/github-actions.md` | update signing keys, release sources, publishing from CI |

## Resolve the version, then read the section

Protocol at `../mygo-usage/SKILL.md` § *What this version has*: read the section of
each service you are about to call in the copy `go list -m -f '{{.Dir}}'`
names, prose included — the per-platform notes state behaviour you would
otherwise guess at. Done when every option you pass exists in that copy.

## Need → service

Every service, its call, and the rule that bites: `references/services.md`.
Resolve the module copy first (§ *Resolve the version, then read the
section*); the reference
routes dialogs and shell, windows and displays, system state, files and
shortcuts, menus and tray, documents, launchers, updates and lifecycle
paths.

## Lifecycle beyond `Run`

- `Run` belongs to the main goroutine; windows are created in `WhenReady`.
  Before it, `main` sets the app up: bind, listeners, `SetName`, `SetMenu`,
  `Theme.SetSource`, `SetOpenAtLogin`, `RegisterURLScheme`, and reads of
  `App.Path`, `App.Locale` (`App.ChosenLocale()` reports the language the
  app chose, `""` follows the system), `Power.IsOnBattery`. Everything
  else panics with
  a message naming the call: call it from `WhenReady` on.
- Closing the last window quits, unless `OnWindowAllClosed` has a listener —
  the macOS pattern keeps the app running and reopens on `OnActivate`.
  `Quit` walks `OnClose`, `OnBeforeQuit`, `OnWillQuit`; each may cancel.
  `Exit(code)` skips the events; `Relaunch(args...)` restarts and passes
  the arguments to the new instance.
- The OS ending the session (logout, restart, shutdown; Windows and macOS)
  runs those same listeners with `e.SessionEnding` set: the quit cannot be
  canceled, and the process may end as soon as they return — state saving
  there is synchronous, no dialogs, no goroutines to wait for. Linux hears
  no session end: shutdown arrives as `SIGTERM`, which quits cancelably.

## Ship it

`go tool mygo build` in a native-UI app (`bun run build` with a web
frontend) compiles for production and packages into `build/<os>-<arch>/`.
`-platform` takes `GOOS/GOARCH` targets, `darwin/universal` combining both
Macs; MyGo needs no cgo, so any machine builds every target:

```sh
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

What lands: an app bundle and a disk image on macOS, an executable and an
NSIS installer on Windows, and on Linux an executable, a desktop entry, an
archive with its install script, `.deb`, `.rpm` and a PKGBUILD. Name,
identifier, icon, version and extra resources are the mygo config's,
`resources` included.

The trap: a macOS app is **ad hoc signed** by default and Gatekeeper blocks
it everywhere but the machine that built it. Shipping means a Developer ID
and notarization (`macos.signingIdentity`, `macos.notarize`). `-upload`
puts the artifacts on a GitHub release (created as a draft) or an S3
bucket, update archives with them when `updates` is configured; build each
platform in CI, where macOS runners sign and notarize and the secrets are
`MYGO_WINDOWS_CERTIFICATE_PASSWORD`, `MYGO_UPDATER_PRIVATE_KEY` and the
notary keychain.

Details: `$MYGO/docs/distribution.md`, and `$MYGO/docs/github-actions.md`
for the workflow. Done when: `go tool mygo build` (or the frontend's own
build) succeeded for every platform the app ships, and anything that would
reach users unsigned or unnotarized is fixed or named in the handoff.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says. The tester
covers this skill's surface where it reaches the window: `tt.Clipboard`,
`tt.Announcements`, `tt.OpenedURLs`, `tt.Menu`/`tt.ChooseMenuItem`,
`tt.SetDark`, `tt.SetPreferences`, `tt.SetLocale`, `tt.SetDirection`. It
cannot answer a native dialog, deliver a real notification, touch the
system keyring or the desktop's proxy settings: drive those by hand on the
real platform.

Done when: every service option you passed exists in the copy go.mod
resolves to, and each of those tester-blind paths is named in the handoff
as unverified, left for a human to drive on the real platform.
