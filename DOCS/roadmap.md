# Roadmap

One phase is one feature is one commit (`AGENTS.md`). Do not start a phase
before the previous phase's exit criteria pass.

## Phase 0 — Docs (this commit)

- `AGENTS.md`, `DOCS/` (research, architecture, roadmap, decisions).
- Exit: docs committed; decisions in `decisions.md` are the ones in force.

## Phase 1 — Luau scaffold (v0.1.0)

- `plugin.toml`: id `opencode`, host + window entries, plugin icon.
- `host.luau`: spawn filter that injects `TOPENCODE_*` env markers only
  (no PATH shim yet — there is no binary to shim), plus binary-location
  caching groundwork.
- `window.luau`: palette commands `OpenCode: New chat`, `OpenCode: Split
  chat`, `OpenCode: Continue last chat` launching stock `opencode` /
  `opencode --continue` in the focused pane's cwd; program icons.
- `README.md` (install via `tern plugin link`, honest scope note),
  `.gitignore` (`tern.d.luau`, plugin-data artifacts).
- Exit: `tern plugin link .` + `tern plugin list` shows
  `opencode 0.1.0 … ready`; commands open a working stock OpenCode;
  `luau-lsp analyze` clean.

## Phase 2 — ACP spike (uncommitted probe, findings into DOCS)

Throwaway Go client in `/tmp/opencode` against the installed
`opencode acp`. Answer, with captured payloads:

- Exact `initialize` response shape and capability advertisement.
- `session/new` + `session/prompt` round-trip; chunk/update interleaving.
- A permission request (allow once / always / reject) and its `diff`.
- An `elicitation/create` form and the `_custom` escape hatch.
- Subagent (`task`) run: child-session `_meta`, id prefixes, `session/list`
  child entries, loading a child session.
- `session/load` replay shape vs `session/resume`; `session/list` paging.
- Config options for the user's real providers (model/effort/mode ids).
- `session/fork`, `session/close`, `session/delete` behaviour.
- Auth failure shape (`auth_required`) and the terminal-auth metadata.
- `usage_update` / compaction notifications in a long run.
- Daemon restart: how Tern restores a pane running a TSP program, and
  whether `reopen` + `tern-agent-resume` interplay behaves.
- SDK surface check: hello reply features (`adopt`, `inline`, `tray`,
  `checkout`, `blobs`) from the pinned Go SDK; render one reply with both
  `topencode.*` roles and `chatPart` markers under headless Tern
  (`tern serve` + `tern ctl` screenshot) and confirm fold-work applies.
- OSC 7577: whether Tern relaunches any reporting program (not just omp)
  after a daemon crash, and with what argv.
- Exit: findings appended to `DOCS/architecture.md` (amend the phase-0
  commit if still unpushed, else a `docs:` commit); open questions ranked.

## Phase 3 — Native surface MVP (v0.2.0)

- `cmd/topencode` + `internal/acp` + `internal/ui`: dispatch/passthrough,
  ACP client, inline `Chat: true` surface, composer with queue, model /
  effort / mode pickers, in-place permissions, `questions` elicitation,
  streaming replies/thoughts/tools/diffs, plan checklist, usage meter,
  OSC 7501, scoped stylesheet.
- `host.luau` grows build-on-load + stamp + shim PATH injection;
  `window.luau` launches the companion (`--agent-block`) instead of stock.
- Go unit tests for passthrough, ACP client, update mapping, fs sandbox.
- Exit: in Tern, `opencode` opens the native chat; `opencode --plain`,
  `opencode run …`, and usage outside Tern are stock; deny-once works;
  `go test ./...` + `go vet ./...` clean; plugin list ready.

## Phase 4 — Native parity hardening (v0.3+)

- Child-session drill-in (screen surface over the inline chat).
- Attachments: paste images/files (`Ctrl+V`), `@file` completion from
  `git ls-files`, inline image thumbnails.
- `!shell` local commands, `/usage`, `/context`, `/diff`, `/export`,
  `/copy` cards.
- Resume hardening: `reopen` return, per-pane session state, picker.
- Session reporting: OSC 7 cwd, OSC 1337 session var, OSC 7577 resume
  reporting + `--restore` (= session load) for daemon-crash relaunch.
- Tray subagent cards and `checkout` event handling, feature-gated.
- Compaction and retry UI polish; reconnect pill for a dead ACP process.
- Carly exports; copy-session-link via the session var / `tern.route.link`
  if it proves out.
- Exit: each item lands as its own feature commit with a manual Tern
  scenario passing; no regressions in phase-3 exits.

## Phase 5 — Distribution

- Decide build-on-load (needs Go at install) vs prebuilt release binaries
  (GoReleaser, `tern-agents-ui` model) — or ship both: releases with
  binaries, build-on-load as fallback when no binary matches.
- Install story: `tern plugin install github.com/<owner>/tern-opencode`.
- Exit: clean-machine install (no Go) reaches a working native chat, or
  the Go requirement is front-and-centre in the README with a graceful
  stock-TUI fallback when unmet.

## Deliberately out of scope

- Quota (QuotaDeck), project/history sidebar (Projects), generic
  restart-typing for stock panes (Agent-Resume), Windows/iOS native
  surface, OpenCode-side plugins installed into user config, server-API
  live sync between clients (ACP sessions are shared via `opencode.db`;
  simultaneous prompting from two clients is unsupported by ACP, one
  prompt per session).
