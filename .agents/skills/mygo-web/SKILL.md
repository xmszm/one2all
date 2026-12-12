---
name: mygo-web
description: MyGo web frontends — page loading and trust, bound services, channels and sources, typed events, IPC middleware, the generated TypeScript client, downloads and page window controls. Use when a window shows a page, or its calls, streams, events or client need work.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Web frontends

A window shows a web page in the system webview; the frontend calls Go
through **bound services**, streams values through **channels** (to the
page) and **sources** (from the page), and receives **typed events**;
`mygo.Intercept` wraps every call; `mygo generate` writes the TypeScript
client, checked and documented on both sides. A window of native UI skips
every piece of this: its view calls Go directly.

## Where the rest is

| Material | Reached for |
|---|---|
| `$MYGO/docs/bindings.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it) | bound services, the types table, errors, events, channels and sources, canceling, middleware, the generated client, who may call, `Page.Eval` |
| `$MYGO/docs/frontend.md` | how pages load, custom protocols, trust and untrusted pages, `mygo-runtime`, custom title bars and page-driven window controls, links, downloads |
| `$MYGO/docs/windows.md#pages`, `$MYGO/docs/app.md#sessions` | page options and the user's zoom, permissions, downloads, navigation; cookies and browsing data |
| `$MYGO/docs/i18n.md` | ICU catalogs in Go and in pages |
| `$MYGO/docs/plugins.md`, `../mygo-plugins/SKILL.md` | the official plugins — the four web ones and the nine all-Go packages — and writing one |

## Resolve the version, then read the section

Protocol at `../mygo-usage/SKILL.md` § *What this version has*: read the section you
are about to use in the copy `go list -m -f '{{.Dir}}'` names, prose
included. Done when every option you pass exists in that copy.

## Need → API, and the rule that bites

| Need | API | The rule that bites |
|---|---|---|
| Pages call Go | `mygo.Bind(v)`, `mygo.BindAs("Name", v)` | Every call runs on a goroutine of its own — guard shared state with a mutex; `Bind` panics at startup on a taken name or a type JSON cannot encode, including a channel or source inside another value |
| Stream values to the page | a `*mygo.Channel[T]` parameter, `Send`/`Close`; the page passes `new Channel<T>()` and iterates or sets `onmessage` | One channel serves one call; it closes when the method returns; `Send` backpressures past 1 MiB; the page's `close()`, or breaking its loop, fails `Send` with `mygo.ErrChannelClosed` and cancels the method's context |
| Stream values from the page | a `*mygo.Source[T]` parameter: `Recv`, `Values`, `Close`; the page passes `new Source<T>()`, `send(value)`, `close()` | `Recv` returns `io.EOF` once the page closed and its values are taken; `Values` ends cleanly there and yields an error only when something else ended it; the page's `close()` ends sending, not the call, whose result still arrives; `send` backpressures past 1 MiB (each value's JSON text plus 64); navigating away or closing the window gives `Recv` the context's error; a source is a parameter only, one per call |
| Push changes to pages | `mygo.NewEvent[T]("name")` + `Emit`/`Broadcast`/`EmitPage` | Events emitted before the page is ready deliver once it is; `Emit`'s error ends the loop feeding a closed window; names are unique and `mygo:` is reserved |
| Wrap every call | `mygo.Intercept(ms ...mygo.Middleware)`, `mygo.CallInfo` | Runs on the call's goroutine after trust checks and argument decoding, before the method; `CallInfo.Method` is `"Service.Method"` and `Args` the decoded arguments without the leading context — read them, do not modify; each `next` runs at most once, and returning without it short-circuits; `Intercept(a, b)` runs `a` around `b`; plugin calls (`plugin:<name>.<Method>`) and page-to-window calls (`mygo:window.<Method>`) pass through too |
| Run code in the page | `Page.Eval`, `Page.EvalContext`, `mygo.EvalAs[T]` | Expressions return a value, promises awaited; statements run as an async function body on every backend, `return` producing the value; a throw is an `*mygo.EvalError`; a script waiting when the page navigates away or the window closes returns an error, while `history.pushState` and a new fragment stay in the page; not subject to the page's Content Security Policy, Android included |
| Screenshot the page | `win.CapturePage()`, `webView.CapturePage()` | A PNG of the visible page (or the window's `Content`); errors when the window closes before the shot is ready |
| Attach to the caller | `mygo.CallerWindow(ctx)`, `mygo.CallerPage(ctx)` | A leading `context.Context` cancels when the page navigates away or its window closes — pass it to slow work |
| The page cancels a call | the client method's `.with({ signal })` — an `AbortSignal`, as `fetch` takes; untyped `callWith(method, args, options)` | Aborting cancels the method's context and closes the call's channel or source; a method that takes none runs to its end while the promise rejects with the signal's reason |
| Decide who may call | `PageOptions.TrustedOrigins`, `PageOptions.Untrusted` | Trust follows the page's URL as it navigates: the frontend and dev server, custom-scheme pages, `file:`/`about:` pages and `TrustedOrigins` are trusted; frames never call; `"*"` trusts every site the page shows; `Untrusted` fixes a page as someone else's — its calls and `Broadcast` never reach it (`EmitPage` does), and permissions, windows, downloads and navigation need handlers |
| Serve app content at a URL | `mygo.Protocol.Handle`, `HandleFunc`, `mygo.FileServer` | Handlers run on their own goroutines and stream; each scheme is its own origin with its own CORS; an iframe of another origin loads its subresources through the scheme too (WebView2 127+ on Windows); WebKitGTK plays no media from a custom scheme — serve it from a loopback HTTP server |
| Drive the page's window | `mygo.BindWindowControls()` + `currentWindow` | Opt-in, and only calling it links the extra controls: `setSize`, `setPosition`, `getBounds`, `center`, `focus`, `isFocused`, `isMinimized`, `setFullScreen`, `isFullScreen`, `setAlwaysOnTop`, `isAlwaysOnTop`; a title bar's controls need no call; lengths are DIPs, non-finite ones refused with a `TypeError`; Wayland ignores `setPosition` |
| Let the user zoom a page | `PageOptions.ZoomControl` | Off by default; Ctrl+wheel only on Windows, plus Ctrl+Plus/Minus where the inspector's keys are on; macOS and Linux give the page no user zoom; `Page.SetZoomFactor` works either way and `Page.ZoomFactor` reports the user's zoom |
| Control a download | `mygo.ControlDownload(e)` from `OnWillDownload` | `OnProgress`, `Pause`, `Resume`, `Cancel`; they act once the download runs, not inside the listener; `Pause`/`Resume` are unsupported for the engine's downloads on macOS and Linux (`errors.Is(err, errors.ErrUnsupported)`), while the app's own scheme downloads pause everywhere |
| A Windows build without the webview | the `mygo_nowebview` build tag | links no WebView2 — a page window becomes a build-time decision |
| Values across the boundary | Go `encoding/json/v2` rules | `[]byte` arrives base64, `time.Duration` in nanoseconds, ids past 2⁵³ carry `json:"id,string"`, named constants become unions (constants typed by a conversion join it), `MarshalJSON` becomes `unknown`, `uintptr` is a `number`, a slice of a named byte type is `number[]`, a text-appender map key is `Record<string, T>`; a field without a `json` tag keeps its Go name, so tag fields as `json:"title"` |
| Report a Go error to the page | return the error | The promise rejects with a `CallError`; its message is the error's text and `err.method` names the call |
| The page's language | `mygo-runtime`'s `locale()`, `direction()`, `onLocaleChange`; `mygo.locale`, `mygo.dir`; `mygo-runtime/i18n` | The page has the app's language and direction from document start; `onLocaleChange` only says to draw again |
| Page without a build step | `window.mygo.call/on/channel/source` | Missing arguments arrive in Go as zero values |

## The generated client

`mygo generate` builds the app and runs it with `MYGO_GENERATE` set:
`main` runs up to `App.Run`, which writes the client and returns without
opening a window. Work that must not happen then — migrating a database,
claiming a device — goes in `App.WhenReady`. An app that binds no service
and declares no event gets no client.

Each method binds to a typed call — `add: bind<[string], Note>("Notes.Add", (t) => [t])` —
whose `.with(options)` carries an `AbortSignal`; channel and source
parameters are typed `Channel<T>` and `Source<T>`, so an aborted streaming
call stops its stream too. Go doc comments become TSDoc; generation fails
when two methods or events map to one client property; `mygo dev` and
`mygo build` regenerate it, so it is rarely run by hand.

## Plugins

A plugin's calls ride on this skill: trust decides who may call,
`mygo.Intercept` wraps them as `plugin:<name>.<Method>`, `Allow` where a
plugin has one gates what leaves, and the npm half typechecks against the
generated client. The plugins themselves, and writing one, are
`../mygo-plugins/SKILL.md`.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says. The generated
client is checked by compiling it: keep the frontend's typecheck in the loop. The tester cannot
answer for the browser side — a page's rendering, real navigation, custom
protocol behaviour, Linux media, `ZoomControl`, `CapturePage` while a window
closes: drive those by hand or through the automation plugin.

Done when: the frontend typecheck passes on the regenerated client, and
each of those browser-side paths is named in the handoff as unverified,
left for a human or the automation plugin to drive.
