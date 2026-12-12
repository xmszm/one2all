# Community libraries

Part of `mygo-components`: widget choice and structure stay in `../SKILL.md`.
This reference covers the third-party libraries that wrap `ui` in a design
language of their own.

MyGo ships one widget set, `ui`; the libraries below are third-party Go
modules that wrap it. Adopting one is a project decision made once: after
it, the library's components are the project's widget layer, and
`../SKILL.md` still decides structure — reconcile the need against `ui`
first, then take the library's version of that widget.

## Probe the pin first

Each library pins its own MyGo in `go.mod`, often older than the app's.
The probe below decides whether it still compiles; a README's `go get`
line is not a build:

```bash
go list -m -f '{{.Version}}' github.com/egoist/mygo   # what the app compiles
go get github.com/<module>/...@latest && go build ./...
```

Done when: `go build` passes inside the app's own module with the app's
pin, and the library's MyGo version is recorded.

## The libraries

| Library | The look it brings | Import |
|---|---|---|
| onevra | themed components with a packager; the most adopted of these | `github.com/oneo-me/onevra/source` |
| Lobe MyGo | Lobe UI's tokens and components, split by role: `pkg/action`, `field`, `choice`, `display`, `feedback`, `overlay`, `nav`, `layout`, `code`, `markdown`, `theme`, `motion`, `lucide` | `github.com/lobehub/lobe-mygo/pkg/…` |
| CrychicUI | `ui`'s own look at scale, motion built in and synthesized sound on the interactive widgets | `github.com/ELY-Open-Source/CrychicUI` |
| Nuxt UI Go | Nuxt UI v4's language: themes, forms, charts | `github.com/josexy/nuxt-ui-go/ui` |
| Breeze UI | a Tailwind-style system, with a CLI and an MCP server | `github.com/yldm-tech/mygo-breeze-ui` |
| MujicaUI | gothic, court-style components | `github.com/ELY-Open-Source/MujicaUI` |
| 8bit MyGo UI | 16-bit pixel-art components, with a browser demo | `github.com/ELY-Open-Source/8bitMyGoUI` |

The first two are the ones the ecosystem leans on and are worth reading in
full; the rest are looks, and one row each is what they need.

A fork, a mirror and a same-named project that does not import
`github.com/egoist/mygo` are none of them a library to adopt: take the
canonical repo of the table.

## When one fits

A design system earns its dependency when the app's look is that language
throughout. For one screen, or one widget that `ui` lacks, a small wrapper
costs less (`../SKILL.md`, step 4) — and a library pinned far behind
the framework is a dependency to watch, never a reason to hold the app back.

Done when: the probe passed, the library's components and a plain `ui`
widget build in the same screen, and what the library lacks has either a
`ui` widget beside it or a recorded gap.
