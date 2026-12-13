# DOCS

Design truth for tern-opencode. Code rules live in `../AGENTS.md`.

| File | What it holds |
| --- | --- |
| `research.md` | Landscape: how Tern treats `omp`, the Surface Protocol, OpenCode's ACP and server API, and what each reference plugin does |
| `architecture.md` | This plugin's design: components, data flow, fallback matrix, coexistence |
| `roadmap.md` | Phases with exit criteria, from scaffold to distribution |
| `decisions.md` | Decision record: form factor, backend, shim, naming, scope |

## The one-paragraph version

Tern gives `omp` a native chat surface because `omp` speaks the Tern
Surface Protocol (TSP) directly. OpenCode does not, so this plugin brings
the surface to OpenCode: a Go companion binary (`topencode`) renders the
chat natively in Tern and talks to a real `opencode acp` subprocess, a thin
Luau plugin builds and shims that binary into Tern panes only, and
everywhere else `opencode` remains the stock CLI, untouched.

## Status

- Phase 0 (docs): this folder.
- Next: phase 1, the Luau scaffold. See `roadmap.md`.

Verified against Tern 0.9.53 and OpenCode v2.5.0 (the installed builds),
the built-in manual (`tern docs`), <https://docs.stencil.so/tern/guide/>,
<https://opencode.ai/docs/>, and the reference repos listed in
`research.md`. Tern's plugin API is unversioned; re-verify on upgrade.
