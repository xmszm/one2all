# one2all Android · 0.4

## Navigation
Use one retained MyGo window. Computer, Agent, sessions and settings share a Material bottom bar. Keep tab trees mounted, hide inactive nodes from focus, pointer and accessibility. Use `ui.Router` for full-screen terminal and monitoring routes, including Back. The title opens a transient device/session sheet, not a row of permanent tabs. Bind each terminal to its pinned host fingerprint and session name, never to a tab index. A disconnect closes the local attachment only.

## Presentation
Use system Chinese UI fonts, 28 DIP page titles, 16 DIP section labels, 13 DIP secondary data, monospace only for terminal and commands. Light background #f2f5fb, dark #101623; paper #ffffff / #1c2433. Cobalt #2657ce / #a7c4ff for actions, green for online with an explicit label. Terminal #0c111d, separate blue-toned key strip and contrasting interrupt key. Use 18 DIP outer gutters, 14 DIP group gaps and 48 DIP primary touch targets. Device identity and monitoring are separate actions. Prefer short visible metrics and one selectable main plot over tiled dashboards.

## Components and motion
`mobile.BottomBar`, `mobile.Sheet`, `mobile.ListRow`, `mobile.Switch`, `ui.SearchField`, `ui.Badge`, `ui.Segmented`, `ui.StepSlider`, `ui.AlertDialog`, `ui.Meter` and `ui/chart` own standard controls. The device item needs independently clickable regions and live data beyond ListRow's two static slots; compose two ButtonBase elements. Use the router's depth transition, built-in sheet drag and a 155 ms ease-out for peer changes, respecting reduced motion. Terminal text is tier 3: native glyphs on a measured grid because the desktop terminal plugin cannot ship on Android. Use inline SVG icons, not an additional icon font. No new raster assets.

## Verification
Run `go tool mygo vet .`, `go test ./...` and `go tool mygo build -platform android/arm64` in app. Cover the device body vs monitor, system Back, tab state, named sessions, switching and draft isolation with the tester. On a paired Android phone, check the actual OS keyboard, status bar, quick switching, and stale/offline states. Never send test text into a user's running agent.

## Agent controls
Keep device selection and the growing `ui.TextArea` above the bottom bar. Use `ui.List` with `FollowEnd` for the transcript, a separate label for verified results, and `mobile.Sheet` for device and history choices. Use `ui.SelectBase` to give the four protocol choices full-height touch targets. A model change does not forward the previous conversation. Never send a draft from a suggestion tap.

Model configuration uses a searchable `mobile.Sheet` with a virtualized `ui.List`, retaining manual ID entry if discovery is unavailable. Keep the usage line compact and open the full breakdown on tap. Use the native `ui.Meter` only when the last input and a model limit are known.

## Connection setup
Reuse `mobile.Sheet` with `ui.Segmented` for LAN vs Hub, `ui.TextInput` for the HTTPS origin, `ui.Button` / `ui.PrimaryButton` for copying and the two approval choices, and `ui.Show` for progress and errors. Standard MyGo controls cover each interaction; `Row`/`Column` provide structure only. Keep the complete fingerprint readable and never render the online bearer invitation in the sheet. Distinguish the monitoring route from the route pinned to each connected terminal. See `hub/README.md` for the separate session lifetimes.

The second native `ui.Segmented` selects Windows, macOS/Linux or a preinstalled client. Reuse the standard clipboard action and show only the fingerprint, not the invitation. README images are generated with MyGo `ui.NewTester` and synthetic fixtures, not personal device captures.

## D2 identity
Use the approved folded A in `app/brand/light.svg` (black on light) and `app/brand/dark.svg` (white on dark). The reversed mark uses wider eyes and a more open counter, not an automatic filter. Both are original vector paths. `ui.Image` binds the settings mark to `Context.Theme().Dark`, independent of Android launcher's system night mode. `scripts/icons.py` renders the launcher assets from these sources. Keep the D2 silhouette in the 66dp adaptive safe circle.
