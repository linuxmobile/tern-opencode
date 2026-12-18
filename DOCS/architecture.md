# Architecture

Three parts, one binary, no changes to the user's OpenCode setup.

```text
Tern pane (any shell)
  └─ types `opencode …`
       └─ shim (argv[0] = opencode)          plugin-data/shims/opencode
            ├─ passthrough / outside Tern ──► exec real opencode (stock CLI)
            └─ native path
                 Go companion (topencode): TSP surface, Chat:true
                   └─ stdio JSON-RPC ──► opencode acp ──► private server
                                                              └─ opencode.db

Luau host half (daemon)          Luau window half (per window)
  builds binary on load            palette commands, icons, status segment
  spawn filter: PATH shim + env    launches topencode in tab/split
  reopen filter: resume args       reads build state from tern.kv
```

## Components

### `host.luau` — build, shim, spawn, reopen

- **Build on load.** Asynchronously compiles the Go companion into
  `tern.plugin.data/bin/topencode` (`go build -trimpath`, version injected
  from `plugin.toml`), then installs `shims/opencode` as a symlink to it
  (POSIX) and records a stamp: SHA-256 over `plugin.toml`, `go.mod`,
  `go.sum`, all non-test `.go` files, the OS, and the Go toolchain version
  read from `GOROOT/VERSION` (tagy's stamp omits the toolchain; ours
  includes it; the SDK exposes no CPU architecture). Stamp match and
  both files present means ready, no build. Build state is published to
  `tern.kv` key `build_state` for the window half.
- **Locate binaries without scanning in the hot path.** The real `opencode`
  and `go` are resolved once (PATH, then `~/.local/bin`, `~/.opencode/bin`,
  `~/go/bin`, `~/.local/go/bin`, `/usr/local/go/bin`, Homebrew), skipping
  the shim and plugin-data dirs, and cached in memory + `tern.kv`.
  Overrides: `TOPENCODE_BIN`, `TOPENCODE_OPENCODE_BIN`, `TOPENCODE_GO_BIN`.
- **Spawn filter (≤50 ms, cache only).** When the build is ready and
  `TOPENCODE_NO_SHIM` is not `1`, prepend `shims/` (and `bin/`) to the
  pane's `PATH` env and inject `TOPENCODE_DATA_DIR`, `TOPENCODE_BIN`,
  `TOPENCODE_OPENCODE_BIN`. The spawn env carries no `PATH` (the pane's
  base environment is the login environment, which a plugin cannot see),
  so the shim is prepended to the daemon's `PATH` as the only reachable
  base; without it the shim never runs. The filter does no process,
  network, or disk work — all lookups happen in timers.
- **Reopen filter.** When Tern reopens a pane whose line was our shim,
  return the relaunch command so the restored pane resumes its session
  (`topencode --session <id>` from the companion's per-pane state file).
  Verify against the spike how daemon restart actually restores TSP panes
  before finalizing this.

### `window.luau` — launch and chrome

- Palette commands (group `OpenCode`): `new-chat`, `split-chat`,
  `resume-last`, `resume-chat` (opens the companion's resume picker),
  `rebuild` (async rebuild via `tern.kv` request key). Until the companion
  exists (phase 1), the launch commands open the stock TUI and say so.
- Launch uses `cx.layout:new_tab` / `cx.layout:split` with
  `{cwd = <focused pane cwd>, command = "<topencode> --agent-block …"}`.
  The companion upgrades the pane itself via `Chat: true`; the window half
  never types into panes and never uses `cx.agents:start` prompt delivery
  (races a TSP binary; see `research.md` on `tern-agents`).
- `tern.chrome.program_icon` for `opencode` and `topencode`.
- A status segment only while building or on build error; nothing when
  ready (quota belongs to QuotaDeck).
- Carly exports (`tern.carly.export`) are a phase-4 stretch goal, mirroring
  `plugins.agents.launch`'s shape so Carly can start chats.

### `cmd/topencode` — the companion (Go)

One binary, two personalities selected by `argv[0]` basename:
`topencode` (explicit) and `opencode` (shim).

**Dispatch order**

1. Strip plugin-only flags (`--plain`, `--agent-block`, `--open-resume`).
2. Passthrough to the real `opencode` when any of these hold:
   - first positional is a non-chat subcommand (`acp`, `run`, `serve`,
     `web`, `auth`, `models`, `mcp`, `plugin`, `session`, `api`, `debug`,
     `stats`, `service`, `upgrade`, `update`, `machine`, `pair`, `mini`,
     `uninstall`, `reload`);
   - `--help`/`-h`/`--version`/`-v`/`--completions` when invoked as the
     shim (as `topencode` they print local help/version);
   - server-shaped flags the ACP path cannot honor: `--server`,
     `--standalone`, `--port`, `--hostname`;
   - non-interactive stdin/stdout, or `--plain`.
3. Native path when usable: inside Tern (`TERM_PROGRAM=tern`, any
   `TERN_PANE`/`TERN_WINDOW_*`/`TERN_EXE`/`TMUX` marker, or
   `--agent-block`), `TERN_TSP`/`TOPENCODE_NATIVE` not `0`, and the SDK
   handshake succeeds. Any failure falls back to exec'ing the stock CLI
   with the original args. Outside Tern the shim is normally not on PATH
   at all, so this is belt-and-braces.

**ACP client** (`internal/acp`)

- Spawns the real `opencode acp` over pipes; NDJSON JSON-RPC 2.0;
  notifications dispatched in order; reverse requests on goroutines;
  stderr ring-buffered for diagnostics. Kill-on-close.
- `initialize`: protocol 1, `clientInfo = topencode/<version>`,
  capabilities `fs.readTextFile` + `fs.writeTextFile` (sandboxed, see
  Security), `terminal: false`, `elicitation.form: {}`, and
  `_meta["terminal-auth"] = true` so auth failures name the login command.
- Session lifecycle, capability-gated with graceful fallbacks:
  `session/new` (absolute cwd), `session/load` (replays), `session/resume`
  (reconnect without replay), `session/list` (100/page + cursor, cwd
  filter, child sessions identified by `_meta`), `session/fork`,
  `session/close`, `session/delete`. `--continue` = first `list` result in
  cwd (then overall); `-s/--session <id>` = `load` that id.
- Warmup is asynchronous: the surface and composer render immediately,
  the session attaches in the background, and a prompt sent early queues
  (ACP allows one prompt per session; the companion owns the queue and
  never sends a second `session/prompt` while one is active). A fresh
  pane creates **no** session at startup (and `/new` creates none
  either): model/mode/effort options come from a session-less catalog
  fetch (see D12), pre-session selections are queued and replayed
  onto the first real session at the first prompt, and one
  session-creation lock keeps a racing prompt from creating two.
- Prompt blocks: images first (base64), then embedded file resources
  (text ≤128 KiB), then the text block last. Client-side slash handling
  intercepts `/new /resume /continue /fork /model /effort /mode /usage
  /context /compact /skills /mcp /diff /export /copy /clear /login /exit`
  locally; everything else (skills, unknown commands) goes to the agent
  verbatim — OpenCode itself treats unknown `/…` as prompt text.

**Update → view mapping**

| ACP update / request | Surface |
| --- | --- |
| `user_message_chunk` | prompt block (`chatPart=prompt`) |
| `agent_message_chunk` | reply Markdown, streamed (`chatPart=reply`) |
| `agent_thought_chunk` | thought inside a `trace` (folded by Tern) |
| `tool_call` / `tool_call_update` | `tool` card; `diff` content becomes `diff` hunks |
| `_meta` child-session on any update | `agent` card; drill-in shows the child |
| `plan` | `checklist` (dock HUD + full list) |
| `available_commands_update` | `/` completion in the composer |
| `config_option_update` / `current_mode_update` | model/effort/mode chips |
| `session_info_update` | pane title; retry banner from `_meta["opencode/retry"]` |
| `usage_update` | context meter in the composer bar |
| compaction updates / marker | notice card (+ summary when available) |
| `session/request_permission` | in-place approval on the tool card (`y/a/n`) |
| `elicitation/create` (form) | `questions` flow in the dock; decline on cancel |

**Surface** (`internal/ui`): inline surface (keeps Tern's animated chat
intro art; a screen surface loses it), `Chat: true`,
`Role: "topencode.chat"`, sans font, title `OpenCode · <dir>` until the
session title lands by OSC 0 after open. Regions
`main` (transcript) / `dock` (composer: editor + model/effort chips +
shell menu + cache and context buttons) / `layer` (pickers, questions, shell view).
Running background shells show as a `N shells` composer menu whose
rows open a live-output modal with Stop (D71); backgrounded shell tool
cards draw as running with Shell output / Stop actions. Transcript nodes carry both
`topencode.*` roles (`topencode.user`, `topencode.assistant`,
`topencode.thinking`, `topencode.tool.<name>`) and the public
`chatPart`/`composerPart` markers — omp proves the roles, the plugin docs
prove the markers; the spike confirms folding with both. `sendable` is
true only once the ACP session is attached and the submit queue is live;
before that Tern retains pending prompts. The empty transcript is a bare
`omp.welcome` card direct in `main` (PNG logo blob + wordmark/version
lockup, meta row, suggestions; see D11). Styling is the manifest
`styles.css` scoped to `[data-surface='topencode.chat']` plus the small
program sheet sent at open; no runtime injection beyond that. OSC 7501 reports `working`, `blocked` (with
`kind=permission|question`), `done`, `error`, `idle`, and is cleared on
exit. Features declared at connect: `edit`,
`undo`, `send`.

**State** (plugin data dir, never user config): per-pane last session id
(for reopen), session title overrides, model history, per-cwd prompt
history (cap 100, recalled with Up/Down in the composer).

**Session reporting (phase 4, omp parity):** OSC 7 cwd updates and an
OSC 1337 user var naming the session (`topencode_session_id`), which is
what Tern-side copy-link/`/fork` machinery consumes; OSC 7577 resume
reporting (token scrubbed from the environment, cleared only on user
quit) so the daemon can relaunch a crashed pane — our equivalent of
omp's `--restore` is `--session <id>` load (an interrupted turn is not
retried; ACP has no restore verb). Tray-drawn subagent cards and the
`checkout` event (Tern shows branch/PR itself) are adopted only if the
hello reply advertises those features.

## Fallback matrix

| Situation | Behaviour |
| --- | --- |
| Outside Tern | stock `opencode` (shim not on PATH; if run explicitly, exec stock) |
| `TERN_TSP=0`, `TOPENCODE_NATIVE=0`, `--plain` | stock TUI |
| Non-chat subcommand or server flags | exec stock with original args |
| No TTY (pipes, scripts, CI) | exec stock; native path requires a TTY |
| TSP handshake unsupported | exec stock |
| Build not ready yet | shim dir not prepended; plain `opencode` runs stock |
| `opencode acp` exits / auth required | inline error card with reconnect and the login command; never a silent hang |
| Windows / iOS | no shim, no commands that launch the companion; stock TUI |

## Coexistence

| Plugin | Boundary |
| --- | --- |
| `tern-quotadeck` | Owns quota segment/detail. We render no quota. |
| `tern-opencode-usage` | Sibling Luau plugin: reads the companion's per-pane cache state files (`plugin-data/opencode-usage/panes/`, D75) for its status segment/widget/canvas, and polls the local service itself for Go windows and range stats. We publish facts only; it derives stages and renders quota. |
| `tern-projects` | Owns history index/search/resume-by-panel. Our resume picker lists via ACP for in-chat use; launching from Projects opens stock `opencode --session`, which the shim then upgrades — paths agree because sessions are shared. |
| `tern-agent-resume` | Owns restart-typing for stock TUI panes. Our `reopen` return must be the signal that makes it deregister our panes (its documented behaviour); verify in the spike. If both fire, reopen wins and typing is cancelled by its "whatever starts first" rule. |
| `tern-agents` | If installed, its `plugins.agents.launch{agent="opencode"}` types prompts into the stock TUI. Users who want native should launch via our commands or type `opencode`; document, don't fight. |
| Tern built-in ACP chats | A user may add `opencode acp` as a custom agent; that generic chat coexists per-pane. Our shim does not intercept ACP-client spawns (args start with `acp` → passthrough). |

## Security

- The companion never reads `auth.json` and never writes OpenCode config.
  Against the running service it authenticates with the loopback service
  password from `service.json` (D19) and holds no other credentials;
  `opencode acp` authenticates with the user's own stored login, and
  sign-in happens through OpenCode's own flow.
- Reverse `fs/read_text_file` / `fs/write_text_file` are confined to the
  session cwd and additional directories (canonicalized, symlink-resolved),
  regular files only, size-capped. Everything else returns method-not-found.
- Permission requests are never auto-allowed except when the user passed
  `--auto`, mirroring stock semantics.
- The spawn filter and shim affect Tern panes on this machine only;
  system PATH, shell profiles, and external terminals are untouched.

## Spike findings (phase 2, verified against opencode 2.5.0)

Probed with a scripted ACP client in a scratch workspace (sessions
created, forked, loaded, and deleted again; nothing in user projects
touched). Deviations and confirmations vs the documented contract:

- `initialize` matches the docs exactly, plus `_meta.steering.supported:
  true` — mid-turn steering exists. The composer queue from phase 3 uses
  queue-while-running first, steer as a later refinement.
- `session/new|load|resume|fork` **require** `mcpServers` in params
  (`[]` when unused); omitting it fails `-32602` with `data.mcpServers`
  "Required value is missing". `session/load` result carries only
  `configOptions`; replay is condensed updates (user/agent/thought
  chunks, tool cards), not a raw re-stream. Live prompts in the spike
  emitted no `agent_thought_chunk` even with thought tokens spent;
  replay synthesized them. Handle both.
- Notifications nest as `params.update.*`. Initial `tool_call` arrives
  `pending` with empty `rawInput`; the following `tool_call_update`
  carries the real input (`path`/`content`, `agent`/`description`/
  `prompt`) and `locations`. A `subagent` tool (kind `think`) completed
  as *background-running*: the parent turn ended while the child kept
  running, and no child-session `_meta` updates were observed during
  the prompt. `session/list` exposes the child with
  `_meta["opencode/child-session"]` after the fact. Design consequence:
  subagents render from the parent tool card; drill-in resolves the
  child id from the card's `rawOutput.metadata.sessionID` or from
  `session/list`, never from a live meta stream.
- Config options verified live: `model` (382 values, `provider/model`),
  `effort` (7 values incl. `default`, only when variants exist), `mode`
  (`build`/`plan` here). `usage_update` arrived with `used`, `size`,
  `cost`. `available_commands_update` mixes commands and skills
  (skill ids as names, long descriptions).
- Elicitation verified live: form mode, `oneOf` consts per choice plus
  the `<key>_custom` text field, `toolCallId` present. Both spike
  prompts (file write, shell touch) were auto-allowed by the user's
  config, so the permission round-trip is **not** yet verified live;
  phase 3 covers it with a fake server plus an isolated-config run.
- Compaction notifications and the `auth_required` shape are likewise
  unverified live (short sessions, valid login). Defensive handling per
  the documented shapes.
- Tern Go SDK: `@latest` resolves `v0.2.0`, whose `SurfaceOptions` has
  **no `Chat` field**. `Chat: true` exists only in the post-release
  pseudo-version `v0.2.1-0.20261202112303-ee7f1fd6c7f5` (the pin
  `tern-agy` uses). Phase 3 pins that pseudo-version or newer and
  re-checks at every bump.
- OSC 7577 (Program Resume Protocol rev 0.6, public spec): the
  terminal puts `OSC7577_TOKEN` in the pane's first process environment;
  reports are `pid=…:time=…:argv=<base64,…>:cwd=<base64>:mac=<sha256 hex
  of body + ":" + token>` (plain SHA-256, not HMAC; `clear=1` removes
  the record). Verified live against an isolated daemon: a reporter
  program's report relaunched it after a daemon restart, and the
  companion's own report (argv = companion `--session <id>`, cwd =
  workspace) exec'd correctly in the restored pane. The `reopen` host
  filter, by contrast, only fires for omp / `tern acp` chats, never for
  shell-launched panes — 7577 is the generic path. Golden vectors from
  the spec are unit tests here.
- Roles vs `chatPart` folding under a real surface: verified in
  phase 3 live runs (fold-work applies with `topencode.*` roles).

## Testing

- Go: unit tests for passthrough table, ACP framing/RPC against a fake
  server, update→view mapping fixtures, fs sandbox. No network, no real
  `opencode` needed.
- Luau: `tern plugin list` must print `opencode … ready` and
  `tern plugin reload` must exit 0; `luau-lsp analyze` clean.
- Manual Tern scenarios per phase exit criteria in `roadmap.md`:
  type `opencode`, deny a permission, answer a question, restart Tern
  mid-session, run outside Tern.
