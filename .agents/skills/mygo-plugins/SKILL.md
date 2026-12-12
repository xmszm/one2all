---
name: mygo-plugins
description: MyGo's official plugins for pages and native UI. Use when a page needs HTTP, a WebSocket, sqlite or file watches, or native UI needs an update window, a terminal, glass, a game loop, loading, symbols, permissions, rendered video or automation.
license: MIT
metadata:
  mygo: "1.0.0-beta.4"
---

# Plugins

A plugin adds a feature in a Go package under `plugins/` the app registers
with `mygo.Use(…)` before `App.Run`; the four web plugins in
`references/packages.md` also have an npm half the frontend imports — the
rest are all Go, for native UI and Go code, with no npm package; only
updater among them registers with `mygo.Use`. Each plugin's page
`$MYGO/docs/plugins/<name>.md` (`$MYGO` as `../mygo-usage/SKILL.md` defines it)
lists its options and per-platform notes: read the one you are about to
register or `New` (version protocol at `../mygo-usage/SKILL.md` § *What this version
has*).

## Where the rest is

| Material | Reached for |
|---|---|
| `references/packages.md` | the four web plugins and the nine all-Go packages, each with the rule that bites; read before `mygo.Use` or `New` |
| `../mygo-web/SKILL.md` | page loading, trust, bindings, the generated client — what a web plugin's calls ride on |
| `../mygo-desktop/SKILL.md` | permissionflow's guide UX in the desktop services, `mygo.Updater`'s signing keys and release sources |
| `../mygo-components/SKILL.md` | widget choice; sfsymbols's SVG fallback in the icon row |
| `../mygo-motion/SKILL.md`, `../mygo-drawing/SKILL.md` | render's retained frames (`ui.NewRecorder`, `Frame`), glass's and shaders' frame cost |
| `../mygo-usage/SKILL.md` | the automation CLI in the verify loop, and the version protocol |

## Choose a plugin

The four web plugins and the all-Go packages, each with its rule:
`references/packages.md`. Read the plugin's page in the module copy before
you register it or call `New`.

## Writing a plugin

A `mygo.Plugin{Name, Service, Setup}` — the service is bound like those of
`mygo.Bind`, as `plugin:<name>`, outside the generated TypeScript client;
`Setup` is a `func() error` that runs when the app uses it. The JavaScript
package calls it through `call` of `mygo-runtime`, listed as a peer
dependency (so it uses the app's copy) and a development dependency (for
its own builds), and only the app's trusted pages may call, as with every
bound method. `mygo.Use` panics at startup on a taken name, a service
method whose types cannot cross to JavaScript, or a `Setup` error, so
mistakes show before the first window.

## Verify

Build and test as `../mygo-usage/SKILL.md` § *Verifying a change* says. A web plugin's
npm half is checked by the frontend typecheck against the regenerated client
(`../mygo-web/SKILL.md`);
the tester cannot answer the browser side — drive it by hand or through
the automation plugin. The all-Go plugins verify as their domain skills
say: the widgets, motion and drawing skills for view material, the desktop
skill for dialogs and permissions, `mygo-automation` for the e2e path.
Done when: every option passed exists in the copy `go list -m -f
'{{.Dir}}'` names, and the browser-side paths of a web plugin are named in
the handoff as unverified.
