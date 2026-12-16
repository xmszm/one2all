# one2all Android · 0.5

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
Reuse `mobile.Sheet` with `ui.Segmented` for LAN or account-free Signal v3, `ui.TextInput` for the HTTPS origin, `ui.Button` / `ui.PrimaryButton` for copying and cancellation, and `ui.Show` for progress and errors. Standard MyGo controls cover each interaction; `Row`/`Column` provide structure only. Keep the complete fingerprint readable and display the six-character code only for the built-in service. Distinguish the monitoring route from the route pinned to each connected terminal. See `hub/README.md` for the separate session lifetimes.

The second native `ui.Segmented` selects Windows or macOS/Linux. A separate native button copies just the CLI arguments with the executable name for a preinstalled node. Reuse the standard clipboard action and never show the full installer command. README images are generated with MyGo `ui.NewTester` and synthetic fixtures, not personal device captures.

## D2 identity
Use the approved folded A in `app/brand/light.svg` (black on light) and `app/brand/dark.svg` (white on dark). The reversed mark uses wider eyes and a more open counter, not an automatic filter. Both are original vector paths. `ui.Image` binds the settings mark to `Context.Theme().Dark`, independent of Android launcher's system night mode. `scripts/icons.py` renders the launcher assets from these sources. Keep the D2 silhouette in the 66dp adaptive safe circle.

## Cross-network pairing

The phone uses the existing sheet, native buttons, text and conditional branches for one-time pairing, with explicit authorization on the computer. Default to cross-network pairing, no address or account fields. The route and measured SSH round-trip remain visible after connection. Separate phone fingerprints own separate sessions.

## P2P preview
The cross-network sheet states the P2P-only policy and STUN disclosure in native `ui.Text`. There is no relay switch. Keep the existing route fields on the monitor and terminal. A v1 record is not consent to v2 signaling. Both LAN and P2P installers pin the matching release.

## Version updates
Use a settings row with the existing brand mark, the native router for the update page, `mobile.ListRow` / `mobile.Switch` for opt-in checks and preview selection, and `ui.Spinner` while checking. Keep the action at the bottom. Show only the available newer release notes. Use ui.ProgressBar, cancel, explicit download and install actions; a verified package goes to the Android system installer, never a browser or silent install.

## Signaling preferences
Use mobile.ListRow and the existing router for signaling settings. Segmented selects built-in or custom. Only custom requires an HTTPS TextInput and a connection check. An AlertDialog confirms applying the current preference to one v3 device; changing the default alone does not migrate devices. No new plugin, custom input or drawing is needed.

## Invitation and diagnostics
The standard primary button copies the one-line first installer for the selected platform. The native text under the segmented control names CMD / PowerShell or macOS/Linux (`curl`). Two native secondary buttons offer an extra script digest check or an installed-only short command; explain these trust and installation requirements before copying. Each copy action has independent feedback. The built-in signal test uses the real WSS challenge and displays elapsed time without saving a preference. Native buttons, text and Show cover diagnostics without adding a modal or exposing the full command.

Use the native ui.Badge for a short connection-stage label and ui.Text in monitoring for the actionable explanation. Do not substitute a generic error based on label length. Only fresh monitoring data marks a device online.

The pairing sheet uses native ui.Text for the executable short command. Existing device-row text and the monitor header show the current authenticated LAN endpoint, not the signaling hostname, while the connection is local. No new widgets are needed.

Connection testing uses a native button and secondary status text in monitoring. Use a native mobile.ListRow and Switch for opt-in download acceleration, disclose the third-party host and keep the current progress and system-confirmation flow.

Device monitoring: native Button and AlertDialog for explicit desktop update approval, Text for verified live version and inline feedback, Row/Column for metric alignment. Keep endpoint names out of default settings, invitations, device rows, migration prompts and error messages.

Desktop update approval reuses the native AlertDialog and existing Button. Inline Text reports session retention only when the live node advertises the capability; older nodes still require closing sessions.

Peer route labels use the existing reactive Text in the device row, monitor and terminal. The independent probe reports its own selected transport, not the current pooled route. No new switch or service address is shown.
