# One2All
<!-- impeccable:product-schema 1 -->
## Platform
android

## Users
Developers using a phone to work with their own authorized computers and CLI agents, especially pi.

## Product Purpose
Copy one link command from the phone, run it on the computer, then return directly to a TUI from the saved device. No desktop control, no extra terminal app.

## Positioning
A phone-first launcher for persistent SSH terminal sessions with device telemetry. Sessions live on the paired computer.

## Operating Context
Chinese interface, touch keyboard, one-handed switching and intermittent LAN connectivity. Keep the terminal spacious. System Back must work. The approved default is device row → terminal; monitoring is a separate action. Switch from the terminal title.

## Capabilities and Constraints
Native MyGo retained UI. Keep existing phone identity, pairing, device names, host fingerprints and the SSH wire protocol. Never send a draft on navigation. A local disconnect is not a remote process kill.

## Phone Agent
The manual computer tab opens an SSH TUI. The Agent tab runs orchestration on the phone and sends explicit chat requests to a user-configured endpoint (HTTPS for public hosts; HTTP allowed for trusted private or loopback destinations). It uses one of OpenAI Responses, Anthropic Messages, Gemini generateContent or OpenAI-compatible Chat Completions. The selected model must support function calling for live data. Only paired, fingerprint-pinned devices are eligible. The Agent may check connectivity or request status/session summaries, not execute model-supplied commands. Only the user opens an interactive terminal. Conversations are in memory, separate from persistent terminal sessions.

## Model selection and usage
Model discovery uses the selected provider's own list endpoint. No external pricing database is contacted. A user can override missing window sizes and USD prices per million tokens. Report the latest request's input against the window separately from per-conversation totals; a tool turn may count twice. Never represent unavailable billing as free. The history budget is approximate, not a tokenizer or a guaranteed maximum.
