# Research

What exists, how it works, and what this plugin takes from it. Sources are
the built-in Tern manual (`tern docs <page>`), the online guides, and the
reference repositories, all read at research time.

## 1. How Tern treats a native agent (`omp`)

`omp` is the agent Tern is built around (`guide/agents`):

- It draws its conversation natively via TSP (Settings › Terminal ›
  Programs › Native program surfaces). `tern plain omp` or `TERN_TSP=0 omp`
  runs its own terminal interface instead.
- Its pane is an **agent block**: chat styles (Reader/Spine/Console), fold
  work and fold thinking, edits review from recorded diffs, a file tree on
  hover over the worked-for count, and `tern://omp?…` copy-link that focuses
  the pane or resumes the session with `omp --resume`.
- Waiting states (approval, question, plan, sign-in) surface as attention
  cards, a Notification Center, system notifications, and "bring to the
  middle" prompts.
- After a daemon restart Tern reopens the chat itself (`omp --restore`),
  and a reopen filter lets plugins rewrite that command.
- Workplanes, subagent rings, `Send selection to agent`, and Carly all key
  off the same agent-block machinery.

Other agents (`claude`, `codex`, `copilot`, `agy`) can open as ACP chats
when Settings › Agents › ACP chats is on, and any ACP command can be added
as a custom agent. That path gets a generic chat, not the native surface:
no TSP kinds, no recorded-diff review, no native resume. OpenCode is not
in Tern's built-in ACP list, but `opencode acp` works as a custom agent
today. This plugin exists to go past that baseline.

## 2. The two extensibility systems

### Tern plugins (Luau)

A plugin is a folder with `plugin.toml` (`schema = 1`, `id`, entry files)
and up to two Luau halves (`guides/getting-started`, `reference/manifest`):

- **Host half** (`host.luau`): runs in the session daemon on its own worker
  thread, for every pane on the machine, even with no window open.
  Sees `tern.on` events (`command_started/finished`, `cwd`, `title`,
  `pane_exited`, `spawn`, `reopen`), `tern.pane.*`, `tern.process.run`,
  `tern.fetch`, `tern.fs`, `tern.kv`, `tern.timer`, blocks and lenses.
- **Window half** (`window.luau`): runs per window. Palette commands
  (`tern.command` → action `plugin.<id>.<command>`), layout/session control
  (`cx.layout:new_tab/split`, `cx.session:pane`), chrome (status segments,
  widgets), routes for custom URL schemes, Carly exports.
- The halves share one `tern.kv` store; that is the host↔window bridge.
- The `spawn` filter runs before every shell pane starts, in plugin id
  order, **50 ms per plugin**, from cache only. It may rewrite program,
  args, cwd, and the env Tern adds (`TERN_PANE`, `TERN_EXE`, …).
- `tern plugin link <dir>` registers a checkout in place;
  `tern plugin install <github-owner>/<repo>` copies it. Saving a file in a
  linked folder reloads the plugin in ~300 ms.
- Type checking: `tern plugin types <dir>` writes `tern.d.luau`;
  `luau-lsp analyze --platform=standard --definitions=@tern=tern.d.luau`.

### TSP programs (the native surface)

Programs in a pane can describe UI as a tree of semantic nodes; Tern lays
it out, animates it, and themes it (`protocol/index`, `protocol/surfaces`):

- Surface modes: `inline` (owns the pane, session-style), `screen`
  (full-screen), `flow` (kept in scrollback as output).
- `chat: true` on open makes Tern treat the pane as an agent: transcript in
  `main`, composer in `dock`, chat styling, inbox/attention, prompt
  delivery through the composer's `send` event. The role `omp.session`
  implies it.
- Program status rides a separate channel, OSC 7501
  (`state=working|blocked|done|error|idle`, `app=`, `msg=`), which drives
  tab badges and the Agents widget even without chat mode.
- The `chatPart`/`composerPart` node markers and the `tool`, `trace`,
  `agent`, `checklist`, `message`, `questions`, `diff` kinds
  (`elements/work`) are what make fold-work, fold-thinking, and recorded
  diff review work. Use `tern.ui.node(kind, props, children)` in Luau, or
  the SDK builders in a program.
- SDKs in Rust, Python, Go, and TypeScript live in
  `stencil-hq/tern-sdk` and agree byte for byte on the wire. The Go SDK
  (`github.com/stencil-hq/tern-sdk/go/tern`) is what both reference
  companions use.

## omp up close: the replication contract

Read from `can1357/oh-my-pi` v19.6.0. omp ships its **own** TypeScript TSP
implementation (`packages/wire` wire types, `packages/tui` framing/backend,
`packages/coding-agent` app UI) and does not depend on
`stencil-hq/tern-sdk`. That is fine for us: the SDKs are byte-equivalent on
the wire, and both reference companions use the Go SDK. What transfers is
the contract omp proves:

- **Chat semantics:** omp never sends `chat:true` or `font:"sans"`. It
  opens `role: "omp.session"`, which Tern special-cases as a chat. A
  third-party program has no such role, so it must send the generic
  `chat: true` (+ `font: "sans"`). Node roles carry the dialect:
  `omp.user`, `omp.assistant`, `omp.thinking`, `omp.tool.<name>`,
  `omp.editor`, `omp.composer.bar`, `omp.composer.context`. omp emits
  `chatPart` only as `"note"`; prompt/reply/thought are roles. For
  `topencode` we emit our own roles (`topencode.*`) **and** the public
  `chatPart`/`composerPart` markers, belt and braces, verified in the spike.
- **Composer send contract:** `sendable: true` only when the submit
  pipeline is actually ready (during bootstrap it stays false and Tern
  retains a pending prompt). A `send` event is an atomic prompt through
  the normal submit path — never appended to the draft, never a simulated
  Enter. This single event powers the Agents widget send, Carly,
  selection-to-agent, and inbox answers.
- **Detection:** the hello reply-before-DA1 is authoritative; env only
  gates probing. Optimistic surface open only in a Tern pane, unconfirmed
  within 1 s means close `keep:false` and fall back. `TERN_TSP=0` outranks
  every force flag. The Go SDK implements this; our dispatch adds the
  passthrough gates before connecting.
- **OSC 7501:** root record `state=…[:kind=permission|question]:app=omp`,
  `msg=` base64 ≤2048 for blocked/error, `state=clear` on exit, support
  probed by feature query (and OSC 133 marks suppressed while a record is
  held). `blocked` overrides the flow state while a dialog is open.
- **Titles:** surface `o` title names the pane until the program's OSC 0
  title lands. Native-form title is just the session name (+ PR) — Tern
  renders run state itself, no spinner glyphs in the title.
- **Session reporting side channels (non-TSP):** OSC 1337 user var
  `omp_session_file=<path>` plus OSC 7 cwd, which Tern uses for `/fork`,
  cloud, and session links; and OSC 7577 resume reporting (token scrubbed
  from env, record cleared only on user quit) which is what lets the
  daemon relaunch a crashed pane with `--restore`. `tern://omp` copy-link
  is entirely Tern-side: omp's contribution is the session-file var and a
  `--resume` that accepts the reported value.
- **Workplane:** omp contributes nothing Tern-specific. Tern draws sheets,
  subagent rings, and `local://` previews from the session's files plus
  `agent` nodes/tray cards. `Chat: true` + agent nodes is our whole entry
  ticket; there is no OpenCode `local://` convention to mirror.
- **Optional daemon channel:** `TERN_PANE_SOCKET` JSON frames
  (`hello` → `welcome{ops}`) carry `fork` placement and browser PiP.
  Parity stretch goal only, not chat.
- **Fallback:** omp maintains a full second ANSI renderer over the same
  component tree. We instead exec the stock OpenCode TUI, which is
  already a first-class renderer — the observable behaviour (outside Tern
  you get the real product UI) is the same.
- **Testing precedent:** omp has a fake-Tern harness plus headless-Tern
  scenario tests (`OMP_REQUIRE_TERN=1`). Our equivalent: Go tests with a
  fake ACP server, plus manual/headless Tern scenarios per phase exit.

## 3. OpenCode surfaces we can build on

OpenCode v2 has three relevant faces (`opencode --help`, `/docs/cli/acp/`):

- **TUI** (`opencode [dir]`, `-c/--continue`, `-s/--session <id>`,
  `-m/--model`, `--agent`, `--prompt`, `--auto`, `--server`, `--standalone`):
  the stock client. Sessions persist in SQLite at
  `~/.local/share/opencode/opencode.db` (`session`, `message`, `part`
  tables with JSON `data` columns), auth in `~/.local/share/opencode/auth.json`.
- **ACP server** (`opencode acp`): newline-delimited JSON-RPC 2.0 over
  stdio, protocol v1. One process serves many sessions and starts a
  *private* server; it does not use the shared background service and opens
  no port. Supported, per the official protocol reference:
  - Capabilities: `loadSession`, `sessionCapabilities` =
    `additionalDirectories`, `close`, `delete`, `fork`, `list`, `resume`;
    `mcpCapabilities.http`; `promptCapabilities` image + embedded context.
  - Lifecycle: `session/new|load|resume|fork|list|close|delete|cancel`,
    `session/set_config_option`, `session/set_mode`, `authenticate`.
    `load` replays history; `resume`/`fork` do not. `cwd` must be absolute
    and belong to the session's project. One prompt per session at a time.
  - Config options on new/load/resume/fork: `model` (`provider/model`, with
    `/variant` effort suffix), `effort` (`thought_level`, only when the
    model has variants), `mode` (visible primary agents). Updates arrive
    as `config_option_update`, including changes from other clients.
  - Streaming `session/update`s: message/thought chunks, `tool_call(_update)`
    (permission previews can carry `diff` content), `plan`,
    `available_commands_update` (directory commands, built-in `compact`,
    and skills), `session_info_update` (title, retry `_meta`, compaction
    marker), `usage_update`, and the preview compaction RFD.
  - Reverse requests: `session/request_permission` (allow once / always /
    reject), `elicitation/create` in form mode when the client advertises
    `elicitation.form` (choices plus a `<key>_custom` text escape), and
    `fs/*` if the client advertises them.
  - Child (subagent) sessions: their updates ride the parent's stream with
    `_meta["opencode/child-session"]` (`id`, `parentID`, `depth`, `title`)
    and tool-call ids prefixed `<childSessionId>:`.
  - Auth: one method, `opencode-login`. With `_meta["terminal-auth"]` the
    client is told to run `opencode auth login` in a terminal; failures
    surface as `auth_required` with `errorName` on prompt errors.
- **Server API** (`opencode serve`, shared background service, HTTP+SSE,
  `@opencode/client`): what the TUI, web client, and OpenCode Desktop
  (Rune — a from-scratch Rust client of the same server, see
  `anomalyco/opencode-rune`) use. Rich live sync between clients, at the
  cost of coupling to service discovery and SSE event shapes.

Subcommands that must always reach the real binary untouched:
`acp`, `run`, `serve`, `web`, `auth`, `models`, `mcp`, `plugin`, `session`,
`api`, `debug`, `stats`, `service`, `upgrade`/`update`, `machine`, `pair`,
`mini`, `uninstall`, `reload`, plus `-h/--help`, `-v/--version`, and
`--completions`. (`tern-agent-resume`'s parse table for `opencode` is the
reference for flags that take values: `-m/--model`, `--agent`, `--port`,
`--hostname`, `--log-level`, `--server`.)

## 4. Reference repositories

| Repo | Shape | Takes from it | Avoids |
| --- | --- | --- | --- |
| `XYZ1024-alt/tern-agy` | Go TSP binary + hand-rolled ACP client + Luau host that builds it on load; shim dir prepended to PATH in Tern panes only | The whole pattern: argv[0] shim, passthrough allowlist, `Chat: true`, scoped `styles.css`, OSC 7501, async warmup with queued prompt, build stamp + `tern.kv` status | Swarm workspace (agy-disk-specific), `~/.gemini` settings sync, Windows quoting machinery (deferred) |
| `saanuregh/tern-agents-ui` | Go TSP binaries (`tclaude`/`tcodex`) over a connector library (Claude stream-json, Codex app-server); release tarballs; window-only Luau plugin | Lazy session start on first message; prewarm spare process idea; feature-gating per backend | Its pinned SDK opens **no** `Chat: true`, so no agent-block treatment; degraded plain-text fallback (we exec the real CLI instead); runtime-injected stylesheet |
| `maxtuzz/tern-agents` | Pure Luau multi-agent launcher: profiles/presets, `cx.agents:start`, Carly exports (`plugins.agents.launch`), status heuristics | Carly export pattern; the warning that typed prompt delivery races a TSP binary (use argv); OpenCode profile data (`--prompt` flag, `--auto` preset) | Building a second launcher/tracking store; its status heuristics are superseded by OSC 7501 once native |
| `FR-HL/tern-quotadeck` | Pure Luau; OpenCode Go quota from `auth.json` → usage endpoint, status segment + detail block | Nothing to copy; coexistence only | Re-polling the same endpoint or rendering a second `OC` segment |
| `thegeneralist01/tern-projects` | Rust indexer over `opencode.db` (root, unarchived sessions; text parts only), FTS sidebar, resume via `opencode --session <id>`, native delete | The reference SQL for reading `opencode.db` when needed; coexistence only | Rebuilding project grouping, search, pins, or a second indexer. It does **not** render transcripts (no preview for OpenCode) — that gap is ours |
| `Justar96/tern-agent-resume` | Pure Luau restart-resume for stock TUIs via `command_started`/`spawn`/`reopen`; for OpenCode it types `--continue` (no session-id lookup) | The `reopen` deregistration pattern; clean-exit and parse-table details | Typing resume commands into panes our surface owns; racing our `reopen` return |
| `anomalyco/opencode-rune` | OpenCode Desktop rewritten in Rust on Rune; consumes the same server API; in-repo JS plugins for its own GUI | Proof the server API is a stable client contract; session-view concepts (timeline, overlays) as UI reference | Depending on Rune internals; it is a client like the TUI, not a backend |

Blind spots the references leave open, which this plugin owns:

- A native surface for OpenCode (nobody ships one).
- Exact session-id resume for OpenCode panes (agent-resume falls back to
  `--continue`, wrong with multiple sessions per folder).
- Rich transcript rendering of OpenCode history (projects indexes text
  only; no tool/reasoning/diff rendering anywhere).

## 5. Native Tern tools (window integrations)

The `scripts/*` doc pages are control-harness command families, but the
features behind them are window built-ins. From `window.luau` they are
reachable as commands (`cx:command`), actions (`cx:action`, `tern.bind`),
or typed sub-APIs (`cx.git`, `cx.docs`, `cx.agents`, `cx.board`, …). The
companion (a TSP program) cannot invoke them; the window half brokers.

| Native tool | Integration | Status |
| --- | --- | --- |
| `review_changes` / git block | Palette command delegates to the built-in (focused pane's checkout) | Adopted |
| Files pane | Header button opens an OpenCode chat in the pane's folder (`tern.files.button`) | Adopted |
| Palette/keymap | `keys` on commands: `ctrl+alt+o` new chat, `ctrl+alt+r` resume | Adopted |
| `cx.git` (status/log/diff/stage/commit/branches) | Could power `/diff` and commit flows later; mutation stays behind explicit user commands, never automatic | Deferred |
| `cx.docs` (open-doc read/write) | Could attach the focused editor's buffer to a chat; needs a window↔companion prompt bridge (Carly exports are one-way in) | Deferred |
| `send_selection_to_agent` | Tern-side; targets agent blocks — ours is `Chat: true`, verify it lands in our composer | Verify opportunistically |
| Notebook/board/database/browser blocks | No ACP counterpart; Carly exports already let Carly open chats beside them | None (by design) |
| `+` block chooser (tab bar) | Lists Luau block kinds (`[[blocks]]` + `tern.block.define`) only. A TSP companion cannot appear there without reimplementing the chat in Lua; tern-agy declares no blocks either (verified upstream). Spawn-filter takeover of the agent entry (agy-tern's trick) rejected: it replaces omp for everyone | Documented, equivalents adopted instead |

The UI-builder reference (`reference/ui.html`) mirrors the Go SDK struct
for struct (the companion is the Go context). Luau-only builders with no
Go counterpart: `diagnostic`, `overflow`, `path`/`link` span helpers,
and every `tern.parse.*` helper — where the companion needs one (path
hrefs, diffstats) it builds the same shapes directly.
