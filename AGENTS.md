# tern-opencode

A curated [Tern](https://docs.stencil.so/tern/guide/) plugin that makes
[OpenCode](https://opencode.ai/docs/) native in Tern, aiming for the 1:1
treatment Tern gives its built-in agent `omp`: a native chat surface, agent
blocks, resume after restart, and zero interference outside Tern.

Read `DOCS/` before designing anything. `DOCS/research.md` is the landscape,
`DOCS/architecture.md` the design, `DOCS/roadmap.md` the phases,
`DOCS/decisions.md` why things are the way they are.

For Tern APIs, check the documentation at
<https://docs.stencil.so/tern/> (every page has a `.md` form) alongside
the generated `tern.d.luau` / Go SDK types — never the SDK alone:
docs are normative for behaviour (budgets, refresh rules, which half
may do what), the types only for shapes.

## Hard rules

### Comments

- Narrative comments are banned. No prose that narrates what the code does,
  tells its history, or argues a design inline.
- Doc comments are allowed: `--!strict`, `---` blocks documenting a type or
  function signature, and license headers. Nothing else.
- When code seems to need a narrative, rename, restructure, or put the why
  in `DOCS/` instead.

### Commits

- Subject: conventional and short (`feat:`, `fix:`, `docs:`, `chore:`).
- Body: bullets only, max 5, each one short line. No essays.
- One entire feature is one commit. Finish it, then commit it whole.
- Iterating on the same feature amends its commit (`git commit --amend`).
  Only amend commits that have not been pushed.
- Never leave a finished feature uncommitted. Never pile up several
  features before committing any of them.
- One line is not a feature. A commit is a coherent, working feature or
  none at all.

## What this repo is not

- Not a quota plugin: `tern-quotadeck` owns OpenCode Go quota.
- Not a projects/history sidebar: `tern-projects` owns that index.
- Not generic restart-resume for plain terminal panes: `tern-agent-resume`
  owns that for the stock TUI. This plugin resumes its own native surface.
- No OpenCode-side plugin is installed into the user's config. The user's
  `opencode` setup (config, auth, providers, MCP, skills) stays untouched
  and is driven through `opencode acp` instead.

## Layout

- `plugin.toml`, `host.luau`, `window.luau` — the Tern plugin (Luau halves).
- `cmd/topencode/` — the Go companion binary: native surface, ACP client,
  and the `opencode` shim (same binary, selected by `argv[0]`).
- `internal/` — companion packages (`acp`, `ui`).
- `DOCS/` — research, architecture, roadmap, decisions.

## Commands

```sh
tern plugin link .          # register this checkout where it is
tern plugin list            # must show: opencode ... ready
tern plugin reload          # reload after edits (save also reloads)
tern plugin types .         # regenerate tern.d.luau after Tern upgrades
luau-lsp analyze --platform=standard --definitions=@tern=tern.d.luau host.luau window.luau
go test ./...               # companion tests (from phase 2 on)
go vet ./...
```

`tern.d.luau` is generated and gitignored; regenerate it, never hand-edit.

## Invariants

- Outside Tern, or with `TERN_TSP=0`, `--plain`, or a non-chat subcommand,
  `opencode` must behave exactly like the stock CLI. The shim execs the real
  binary; it never imitates it.
- The `spawn` filter answers from cache only. It never runs processes,
  network, or disk scans: Tern gives it 50 ms per plugin.
- The companion never reads `auth.json` and never writes the user's
  OpenCode config. It talks to the running service (REST+SSE) with the
  loopback service password from `service.json` (D19), or to `opencode
  acp`; auth stays OpenCode's.
- File access through ACP reverse requests stays inside the workspace roots.
- Platform scope until further notice: Linux and macOS. Windows falls back
  to the stock TUI.
