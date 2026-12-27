# Decisions

Recorded so future phases do not re-litigate them. New decisions append;
superseded ones get a strike-through note pointing at the replacement.

## D1. Phased delivery: Luau plugin first, native surface second

- **Decision:** Phase 1 ships a Luau-only plugin (palette launches stock
  OpenCode, spawn env groundwork). Phase 3 ships the Go companion.
- **Why:** The Luau scaffold is verifiable in Tern today (`tern plugin
  list`, palette commands) and de-risks install/shim mechanics before the
  large surface work. Each phase is one feature, one commit.
- **Rejected:** companion-only (leaves launch/shim/build mechanics to the
  end, where they are hardest to debug); Luau-only forever (never native).

## D2. Backend: `opencode acp` subprocess, not the server API

- **Decision:** The companion spawns and speaks ACP (protocol v1) to a
  private OpenCode server owned by that subprocess.
- **Why:** Proven shape (`tern-agy` over `agy acp`); OpenCode's ACP covers
  sessions, permissions with diffs, questions, child sessions, compaction,
  and usage; no port, service discovery, or SSE coupling; the user's
  shared service, TUI, and Rune desktop are never touched.
- **Rejected:** server API + SSE (live cross-client sync, but couples us
  to V2 API shapes and a second prompt path while a session is busy);
  scraping `opencode.db` (tern-projects already shows it is a read cache,
  not a control plane; writes would race the real client).
- **Revisit if:** the phase-2 spike shows an ACP fidelity gap that blocks
  a phase-4 feature. A hybrid (ACP for control, DB read-only for history
  richness) is the documented escape hatch.

## D3. Trigger: PATH shim in Tern panes, with layered opt-outs

- **Decision:** `host.luau`'s spawn filter prepends the plugin shim dir to
  pane PATH (only when the binary is built and ready). Typing `opencode`
  in Tern opens the native surface; anywhere else it is the stock CLI.
- **Why:** This is what "native" feels like (`tern-agy` pattern): zero
  behaviour change outside Tern, no new command to learn.
- **Opt-outs:** `--plain`, `TERN_TSP=0`, `TOPENCODE_NATIVE=0`,
  `TOPENCODE_NO_SHIM=1`, non-chat subcommands, non-TTY stdio.
- **Rejected:** explicit-binary-only (`topencode` in PATH, stock
  `opencode` untouched in Tern) — safer, but the user must remember a
  second name forever and palette-only launching is the lesser product.

## D4. Agent-block treatment requires `Chat: true`

- **Decision:** The companion opens its surface with `chat: true` (newer
  tern-sdk), like `tern-agy`, not like `tern-agents-ui`'s pinned older SDK
  which omits it.
- **Why:** `Chat: true` is what makes Tern treat the pane as an agent:
  chat styles, folding, inbox/attention cards, Agents widget, prompt
  delivery via the composer `send` event, workplane sheets. Without it a
  TSP surface is only a styled terminal pane.
- **Consequence:** pin a current tern-sdk and re-check the
  `Chat`/features surface at every Tern upgrade (`tern plugin types`,
  protocol docs).

## D5. Naming: plugin `opencode`, binary `topencode`, role `topencode.chat`

- **Decision:** `plugin.toml` id `opencode` (actions
  `plugin.opencode.*`, data dir `plugin-data/opencode`); binary
  `topencode` (follows `tagy`/`tclaude`); surface role `topencode.chat`;
  env prefix `TOPENCODE_`.
- **Rejected:** id `tern-opencode` (redundant prefix in every action id);
  binary `toc` (cryptic); role `omp.*` impersonation (tclaude borrows
  `omp.*` CSS hooks — fragile and it lies about which agent is running).

## D6. Lean scope: reuse the neighbouring plugins

- **Decision:** Quota stays in `tern-quotadeck`, project/history sidebar
  in `tern-projects`, restart-typing for stock panes in
  `tern-agent-resume`. This plugin owns: native surface, shim, launch,
  resume of its own panes, build status.
- **Why:** Each neighbour already owns that column for OpenCode
  (`research.md`); duplicates double-poll endpoints, double-index the DB,
  and race resume typing.
- **Accepted gap:** users without those plugins get no quota/history UI
  from this one. That is the documented trade, revisit after v0.3.

## D7. No OpenCode-side plugin; user config is read-only territory

- **Decision:** Nothing is installed into `~/.config/opencode` or project
  `.opencode/`. The companion never reads credentials and never writes
  user config; auth and settings remain OpenCode's, reached via ACP.
- **Why:** A companion that mutates user config breaks on upgrades and
  fights the user's own setup (their `cli.json` already loads other TUI
  plugins). ACP was designed for exactly this client role.
- **Rejected:** herdr-style OpenCode server plugin reporting state to
  Tern (useful for the stock TUI, but a second integration to maintain,
  and the native surface makes it unnecessary for our panes).

## D8. Platforms: Linux + macOS first, Windows/iOS fall back to stock

- **Decision:** POSIX shim (symlink), POSIX quoting in Luau launches.
  Windows gets no shim and stock launched panes; iOS gets no commands.
- **Why:** `tern-agy`'s Windows machinery (`.exe` copies, `.cmd` hot-swap,
  PowerShell quoting, Defender retries) is a large share of its host code;
  it earns its place only after the POSIX product works.
- **Revisit if:** phase 5 distribution shows Windows demand; the binary
  dispatch is already argv[0]-based, the work is packaging/quoting only.

## D9. Language: Go companion, Luau glue

- **Decision:** Companion in Go on `stencil-hq/tern-sdk/go/tern`; plugin
  glue in Luau. One `go.mod` at repo root.
- **Why:** Both reference companions are Go; the host-build stamp/shim
  machinery is written around `go build`; Go gives one static binary for
  the shim on every POSIX arch. TypeScript (`@stencil-hq/tern`) would make
  the Luau-adjacent story nicer but adds a Node runtime dependency inside
  every pane.
- **Rejected:** Rust (no reference companion to pattern-match, heaviest
  build); Python (startup + distribution friction in panes).

## D10. Build-on-load first, release binaries at distribution time

- **Decision:** Phase 3 builds via `host.luau` into plugin-data (tagy
  model) behind a build-state segment; phase 5 decides whether prebuilt
  binaries ship alongside.
- **Why:** Build-on-load works from a plain `tern plugin install` of the
  repo with no release pipeline. Its known cost — Go required at install,
  first-launch latency, stamp correctness — is managed by the stamp design
  in `architecture.md` and the stock fallback while building.

## D11. Welcome screen: omp anatomy, OpenCode PNG mark, built-in intro art

- **Decision:** The empty-transcript welcome is a bare `omp.welcome` card
  direct in `main` (no wrapper/spacers): `omp.welcome.lockup` row with
  the embedded OpenCode PNG (`internal/ui/assets/icon.png`, upstream
  `packages/desktop/icons/prod/icon.png`, MIT) as a `topencode.logo`
  image blob beside an `omp.welcome.mark` column (40px wordmark +
  version), then the meta row and suggestions. `styles.css` (manifest)
  scopes the logo/meta/suggestions, hides the omp brand deco, and adds
  an `omp-intro(... band)` animated glyph/braille layer for non-Reader
  skins; Reader gets Tern's built-in slot band/burst for free.
- **Why:** Tern's fresh/compact welcome and intro rules key on the card
  being a direct `main` child with that role anatomy and on
  `[data-role='omp.welcome']:has(.sf-slot)`; the previous wrapper
  column defeated them (no animated ASCII/glyph backdrop, no seating).
  `plugin.toml` `icon` and `tern.chrome.program_icon` accept only named
  Tern icons (unknown -> `puzzle` / raised), so the PNG cannot be the
  tab/plugin icon; it is the welcome mark instead, tabs keep
  `sparkles`.
- **Rejected:** text block-letter `O` as the mark (clipped by the 52px
  lockup, no brand recognition); copying tern-agy's rainbow `A` SVG
  (Antigravity's mark); CSS-repainting tab tiles with the PNG
  (fragile against tile DOM, unrequested once the welcome carries it).

## D12. Composer config without a session: ephemeral catalog API, lazy sessions

- **Decision:** No session is created to learn model/mode/effort. At
  startup the companion spawns a private `opencode serve --port 0`
  (random `OPENCODE_SERVER_PASSWORD`, loopback only), polls the same
  endpoints ACP's own catalog is built from (`/api/model`,
  `/api/model/default`, `/api/agent`, `/api/provider`, location =
  pane cwd; default-model settling polled like ACP does), stops the
  server, and folds the result into the composer exactly as
  `session/new` options would (sorted models with provider-name
  labels, effort variants of the default model, primary agents).
  Session-derived config always wins over the catalog snapshot.
  Choices made before a session exists (bar selects,
  `/model|/effort|/mode`, mode cycling, `/new` carry-over) are queued
  as pending and replayed via `session/set_config_option`/`set_mode`
  right after the first real `session/new` at the first prompt.
  Chat itself stays on ACP (D2 untouched); the API is query-only.
- **Why:** The only ACP source of config options is a session, so the
  previous warm-up created an empty session per pane (polluting the
  resume list and pane state) just to fill three chips.
  `opencode models` lacks agents, defaults, and variants; reading
  OpenCode config files would reimplement config resolution (and
  brush against D7). The ephemeral server resolves providers/auth
  server-side, creates no session, and is killed after the fetch.
- **Composer cwd:** the bar renders no directory text of its own;
  Tern's `.sf-place` decoration already shows the reported cwd
  (folder icon + dir/leaf) in the same bar slot — tern-agy relies on
  it too. Ours duplicated it.
- **Rejected:** transient `session/new` + harvest + delete (creates
  churn other clients can see; still "starting a session to look");
  a long-lived shared query server (lifecycle/port surface for three
  GETs); waiting for the first prompt (chips stay placeholders).

## D13. Attachments and completion: native dialog, caret overlay

> The caret overlay is superseded by D26 (native menus) and the
> picker shape by D23/D40; the attachment flow stands.

- **Decision:** The composer's `+` is a plain icon button (always
  "+"), opening a caret-anchored overlay menu (same overlay as
  `/`/`@` completion). "Images and files" runs the OS file dialog
  (zenity, then kdialog, resolved by PATH *and* absolute locations;
  macOS via osascript) and stages picks under the @-attachment size
  and type rules; clipboard images stay on Ctrl+V/Ctrl+U. Completion
  and the plus menu render as a `ui.Overlay` anchored at the caret
  in the layer (not dock rows), and digit keys pick rows by their
  shown keycaps, completions and plus items alike.
- **Why:** A `ui.Select` used as the `+` menu kept the picked label
  as its value, widening and misaligning the bar, and its attach
  action only tried the clipboard while claiming a file picker.
  Dock-row completion stretched full pane width; the anchored
  overlay is Tern's documented completion shape (tern-agy uses it).
- **Rejected:** keeping the select with a cleared value (still an
  action menu wearing a value control); xdg-desktop-portal from the
  companion (async D-Bus handshake for one dialog; zenity/kdialog
  cover the supported desktops, with an honest notice otherwise).
  *(portal part superseded by D14.)*

## D14. Skills in @ completion; portal FileChooser first

- **Decision:** `@` completion shows skills as skills: one entry per
  skill (`@<id>` + description), sourced from the catalog's
  `/api/skill` list with a workspace `SKILL.md` scan as fallback.
  Files under skill directories collapse into that entry. Picking a
  skill inserts `@<id>`; at submit, `@<id>` and `@<skill-dir>` tokens
  attach the skill's `SKILL.md` as a resource block (ACP attaches
  skills only from a leading `/<id>` prompt, which the `/` picker
  already produces). The file dialog prefers the xdg-desktop-portal
  FileChooser (godbus, async `OpenFile` + `Response` signal) and
  falls back to zenity, then kdialog, then an honest notice.
- **Why:** Enumerating every file under `.agents/skills/<name>/`
  made skills indistinguishable in `@` completion and attached
  stray reference files instead of the skill. Shelling out to
  toolkit binaries first (D13) missed desktops with only a portal
  and depended on PATH; the portal is the session's own chooser.
- **Rejected:** inserting only the `@<id>` text token (ACP would
  send it as plain text and the skill would never load); treating
  skill invocation as slash-form rewriting mid-prompt (breaks the
  sent text; the resource attach carries the same SKILL.md body).

## D15. Chat fidelity pass: tool fields, thought sections, plan checklist

- **Decision:** Tool heads render what ACP already sends: target and
  target kind derived from raw input/locations (command, path,
  pattern, query, text), a path/url href, intent tooltip, meta
  diffstat from the diff text, the exit chip, and age/took timers
  tracked from first sighting to settle (a tool first seen settled —
  replay — shows no timer rather than a fake one). Bash output draws
  as `ansi`, file content as `code` in its file's grammar. Thoughts
  render as a reply block (`chatPart=reply`) holding a collapsible
  section (`chatPart=thought`, `live` while streaming) with an `md`
  body, the shape the chat-capabilities protocol documents; entries
  carry `at`/`took` timing props on the program clock so fold-work
  times whole turns. Plans replace in place as one `checklist`
  entry plus a dock HUD pill while unfinished. The plan is derived
  from `todowrite` tool calls (latest call wins, as upstream's own
  clients do), because OpenCode's ACP emits no `plan` updates for
  them; an ACP `plan` update, if a server sends one, feeds the same
  entry. `todowrite` itself exists only with `experimental.todo:
  true` in the user's OpenCode config (v2.2.0+, off by default;
  D7: ours to document, never to write).
- **Why:** The elements docs give each of these kinds the exact
  behaviour hand-rolled text was faking (fold timing from took,
  thought chaining and the md step rail, checklist local state).
  Verified live: fold heads sum real tool durations and step lines
  show command targets; thoughts chain as rails; with
  `experimental.todo` on in an isolated workspace the checklist,
  per-call targets and HUD pill all track `todowrite` calls.
- **Rejected:** `trace` cards for thoughts (that kind is standalone
  reasoning with sources; it does not get thought chaining, the
  Fold-thinking switch, or the under-thought md rail);
  `composerPart="mode"` (not a valid part; the select keeps its
  role only).

## D16. The `+` block chooser is Luau-block territory; TSP companions use commands, binds, and the Files button

- **Decision:** OpenCode does not appear in the tab bar's `+` block
  chooser, and no spawn takeover is attempted. Instead the window
  half carries the visible affordances: palette commands with
  default keybinds (`ctrl+alt+o` new chat, `ctrl+alt+r` resume
  picker), a Files-pane header button opening a chat in the pane's
  folder, and a Review Changes command delegating to Tern's
  built-in `review_changes`.
- **Why:** The chooser lists block *kinds* — built-ins plus plugin
  `[[blocks]]`, each of which must be implemented in Luau
  (`tern.block.define`). Our surface is a Go TSP program (D9); a
  Luau block cannot hand its pane to the companion, and proxying
  TSP frames through Luau would reimplement the companion. The
  precedent agrees: tern-agy (same architecture) declares no
  blocks (verified against its upstream `plugin.toml`).
- **Rejected:** rewriting the chat as a Luau block (loses the Go
  companion, ACP client and catalog work for one menu slot);
  rewriting the spawn filter to substitute topencode for omp in
  agent blocks (agy-tern's trick — replaces the user's built-in
  agent everywhere, against D6 coexistence).
  *(The spawn takeover was then adopted at explicit user request —
  see D17.)*

## D17. Agent-entry takeover: bare omp spawns open OpenCode

- **Decision:** The spawn filter rewrites a bare login-shell
  `-c omp` spawn to `topencode --agent-block` when the companion is
  built, so the `+` chooser's agent entry (and `new_agent_block`
  however invoked) opens the native surface. Explicit omp commands
  (`omp --resume …`) are untouched. `TOPENCODE_NO_AGENT=1` (pane env
  or daemon env) restores omp.
- **Why:** The chooser lists block kinds only (D16), so this is the
  one supported way for `+` to open OpenCode directly; it is the
  proven agy-tern pattern, gated on build readiness so a missing
  binary can never strand an agent pane. The user asked for this
  trade explicitly and twice.
- **Cost accepted:** omp is no longer reachable from the agent
  entry or its keybind while the plugin is ready; omp itself is
  untouched and still launchable by name. Revisit if Tern grows a
  plugin entry point for the chooser.

## D18. Cross-client freshness: DB-signature watch + ACP reload

- **Decision:** While idle, the companion polls the session DB and
  its WAL (size+mtime signature, 3 s). A change reloads the
  transcript through ACP `session/load`. The baseline refreshes
  after loads and local turns so own writes never self-trigger;
  reloads are throttled and never fire during a local turn,
  question, picker, or child drill-in.
- **Why:** ACP does not broadcast across server instances: our
  private server's session list is in-memory and stays frozen when
  another client (desktop, TUI, `opencode run -s`) drives the same
  session — verified live (updatedAt never moved). The DB files are
  the one signal that always moves, and ACP load remains the only
  reload channel (D2 untouched: no DB scraping for control, no
  credential access; the DB is statted, never read).
- **Rejected:** polling `session/list` updatedAt (frozen for the
  reason above); server-API SSE sync (D2's rejected trade —
  coupling and a second prompt path for a background concern);
  `sqlite3` CLI queries instead of stat (precise per-session
  signal, but an external binary dependency for a coarse flag).
  *(The SSE rejection was revisited at explicit user request —
  see D19.)*

## D19. Migrate to the shared service over HTTP+SSE (staged)

- **Decision:** Move the control plane from a private `opencode
  acp` subprocess to the user's running opencode service (the
  instance Rune/TUI/mobile share), over the v2 `/api` surface:
  REST for sessions/config/prompts/permissions, SSE
  (`/api/event`) for realtime deltas. Staged: (1) SSE read-mirror
  as merge-reload trigger alongside ACP (done); (2) event-driven
  transcript mapping replacing ACP notifications; (3) prompt,
  permission, question, and config writes via REST, ACP retired
  (spawn-own-`serve` remains the no-service fallback, same client).
  Discovery reads `service.json` (url, pid, password) and verifies
  pid liveness; this amends D7 to the extent of that one
  per-service password — provider credentials (`auth.json`) stay
  unread, and user config stays unwritten.
- **Why:** The private-ACP isolation (D2) makes cross-client sync
  impossible in principle — proven live twice (frozen session list,
  invisible external turns). Rune and the mobile clients are
  realtime precisely because they share one server and fold SSE
  deltas; the user asked for that behaviour explicitly. Stage 1
  verified live against the running service: full v2 event
  sequence for an external turn, mirrored into the pane.
- **Cost accepted:** v1/v2 API churn becomes ours (pinned to v2
  `/api`, which the catalog already uses); SSE drops need REST
  snapshot resync (merge-append from D18-era work serves);
  service lifecycle edges (stale record, service restart) need
  reconnect logic the ACP pipe never had.

## D20. Instant service catalog, information-dense composer bar

> The bar's usage segment was removed by D22; usage lives only in
> the meter.

- **Decision:** In service mode the catalog is read from the joined
  service over REST (one shared `readCatalog` reader; the ephemeral
  private serve of D12 now runs only on the ACP fallback). A pane
  joining a discovered healthy service seeds model/mode/effort
  synchronously before its first frame (bounded); async paths keep
  today's behavior. A catalog always populates the option lists,
  and only pre-session values come from it — session config still
  wins, and effort choices rebuild for the session model preserving
  its variant. Picker rows carry `provider · context · $in/$out`
  (or `Free`) from the catalog's cost/limit fields. The bar is
  model-first (`+`, model, effort, mode) with a right-pinned usage
  segment (`% · used/window · $cost`): used = last message's
  input+cache tokens, window = catalog limit, cost = session
  record. The welcome meta row gains a model · effort group.
- **Why:** The placeholder badges were D12's ephemeral-spawn latency
  made visible on every pane, including service panes that already
  hold a live REST client. The omp comparison shows its density is
  data, not chrome: everything in the new segment and picker detail
  already exists in the opencode catalog/session records.
  Session-record tokens are lifetime-cumulative (verified live:
  335M cache reads on one long session), so they must never feed
  the context meter.
- **Rejected:** an omp-style two-pane picker (provider rail, role
  chips, Frontier score chart) — opencode's catalog has no
  intelligence scores, roles are omp's routing concept, and Tern's
  native `Select` popup is the picker surface a TSP companion
  gets; the system stats strip in omp screenshots is Tern chrome
  (quota stays QuotaDeck's, D6).

## D21. Calm tool transcript; grouped model panel with effort inside

- **Decision:** Tool cards always start collapsed with no preview
  tail in the transcript — Tern's fold summary (`Ran …` /
  `Worked for …`) plus one-line heads is the running view, as in
  Rune. A tool's full output opens via its Details head action in
  a bounded screen surface (the subagent drill-in machinery),
  re-rendered live while open; the transcript itself never grows
  (supersedes D15's preview tail). The bar's model and effort
  selects become one model button opening a grouped panel
  (`ui.Picker` in the layer): provider groups are separate
  headers (OpenRouter vs OpenCode vs OpenCode Go are different
  catalogs), Context and $/M are fact columns, the current model
  is checkmarked, and effort is chips in the preview pane —
  click a chip, Tab/←/→, or Enter applies model+effort together
  (one REST call; pending-queued pre-session as before).
- **Why:** Live running tools previously expanded output bodies
  into the transcript (the overwhelm in the user's screenshots);
  Rune keeps the step list to one-liners and puts bodies behind a
  click. Two bar selects also hid which provider a model belongs
  to; the catalog distinguishes providers, the old flat list did
  not. Provider/model splitting must use the first slash:
  OpenRouter model ids themselves contain slashes.
- **Rejected:** inline expansion as the only detail path (grows
  the transcript, the complaint); a provider scope rail inside
  the panel (group headers already separate providers; revisit
  if 381 rows prove unwieldy); omp role chips and score chart
  (no such data in opencode's catalog, see D20).

## D22. Send lives in the bar corner; usage only in the meter

- **Decision:** The editor's floating send button moves to the
  composer's bottom bar, pinned to the right end by CSS flex
  order (after Tern's injected `.sf-place` folder), becoming a
  stop button while working. The bar's usage/cost text segment is
  removed: the meter above the editor is the single usage
  display, and its percentage label is dropped (at full width the
  label collided with the track end). `session.usage.updated`
  tokens are per-step prompt accounting (verified live against
  the shared service), so the live handler feeds the meter
  directly; values are clamped to the window size.
- **Why:** The floating button read as clutter mid-editor; omp
  anchors send in the bar corner. Duplicated context text in bar
  and meter disagreed in rounding and invited the cumulative
  348M misread (session-record tokens are lifetime totals, D20).

## D23. Small anchored model panel; Tab autocompletes

- **Decision:** The model panel is a small `ui.Overlay` anchored
  above the bar's model button (full hierarchical node id;
  a bare key leaves the overlay `lost`), not a layer sheet:
  search head with counts, one suggestions list (Favorites,
  Recent, then provider groups — rows carry effort/price detail,
  `★`/`✓` markers, no number keycaps), effort chips and key
  hints in the footer. ↑/↓ navigate, ←/→ cycle effort, Ctrl+F
  toggles favorite, Enter applies; Tab is deliberately unused
  inside the panel. Recent (cap 12, newest first) and favorites
  persist in companion state (`model-history.json` in the plugin
  data dir), recorded on panel applies, `/model`, and session
  loads. In the composer, Tab accepts the first `/` or `@`
  completion (autocomplete instead of digit-picking); digit
  keys remain only for the `+` menu.
- **Why:** Rune's selector is a compact anchored popover and the
  user asked for that shape, recent support like omp's, arrows
  over Tab in the panel, and Tab reserved for command completion
  rather than `1`-style picking (D13 amended accordingly).

## D24. Service prompt files are data-URI entries; snapshots register blobs

- **Decision:** REST prompt attachments send `uri` as a
  `data:<mime>;base64,…` URI (plus `mime`, and client-supplied
  `name`/`mention` when the file came from an `@token`); the
  earlier `{data, mime, source}` shape is rejected with
  `Missing key at ["files"][0]["uri"]` (probed live). ACP blocks
  carry name/mention as local-only annotations (`json:"-"`), so
  the ACP wire is unchanged. Stored user messages keep files in
  a top-level `files[]` array (`data/mime/name/mention`); the
  snapshot builder parses it and registers Tern blobs at load
  (16 MiB cap, data dropped after registration), so image tiles
  survive resume and cross-client mirror like Rune's.
- **Why:** Image prompts through the service path 400'd, and
  resumed/mirrored bubbles lost their images entirely (only the
  `@filename` text remained) because `files` was never parsed.

## D25. Model panel is the native Picker sheet; welcome trimmed

- **Decision:** The model panel is a `ui.Picker` sheet (the
  element Tern designs for this): scope dropdown rail wired via
  `Action{act:"scope"}` events, grouped rows (Favorites, Recent,
  providers) with unique item ids (favorites/recent models are
  deduped out of provider groups — duplicates rendered blank
  rows and inflated counts), fact columns for context/price,
  provider marks, current-model check, and a two-phase
  `Selected` on open so the widget scrolls to the current model
  through its own change path. Navigation walks display order,
  not catalog order. Effort lives in the bar as its own select
  again (D23's in-panel chips were removed at user request).
  Anchored-overlay variants (above/below, modal or not, needle
  focus calls, timed settle renders) were all tried and reverted:
  in the real split layout the overlay rendered lost/invisible
  while harness renders showed it fine, and the workarounds were
  hacks around frontend timing. The welcome card drops its meta
  row (model line, mode badge/description, key hints): logo,
  wordmark/version, and suggestion chips only.
- **Why:** The Picker needs no anchoring, focus theft, or timers;
  selection shading, scrolling, and search are widget-native and
  behave identically in harness and real Tern. The overlay's
  placement failures only appeared in the real split layout,
  which the harness cannot reproduce — native elements only.

## D26. Effort, mode, and plus are native menus; dismissal is event-driven

- **Decision:** Effort, mode, and the `+` menu are `ui.Menu`
  triggers in the composer bar (dense variant, radio rows with
  checks for effort/mode, icon rows with keycap hints for `+`).
  Menu open state mirrors Tern `toggle` events; picks arrive as
  `action` events routed by node id; keyboard arrows/Enter/Esc
  drive `active` from the key handler. Outside-click dismissal
  is Tern's own `close` Action (dim clicks on sheets and menus),
  wired once in the top-level handler to close every popup.
  The model list stays a Picker sheet (D25) — 381 rows need
  virtual scrolling and fact columns a menu cannot do. Picker
  `Size` tiers are responsive breakpoints, not literal sizes:
  `md` measured smallest for small lists, `xs`/`sm` render
  larger sheets. No custom overlays, focus calls, or timed
  re-renders remain in the panel paths.
- **Why:** `Select` dropdowns and a Picker sheet for two-row
  mode/effort choices both read as foreign; the menu element is
  the documented native dropdown (frosted sheet, radio groups,
  outside-press dismissal) matching omp/Rune proportions.

## D27. Tool-result media: file content items, reads gallery

- **Decision:** Upstream tool results carry files as content
  items `{type:"file", uri, mime, name?}` beside the text
  (`Tool.Content` union; REST snapshot `state.content`, DB
  `state.attachments[]`, SSE `session.tool.success`, ACP
  image/file blocks). The companion keeps them as `Tool.Media`:
  ingest binds `uri` (not `url`), dedupes, and registers Tern
  blobs at load/merge (16 MiB cap, data dropped after). The
  expanded tool body renders pictures as native `image` nodes
  (height-bounded, click-to-zoom) and other files as
  `attachment` chips. Each run of tools' media also renders
  omp's reads gallery after the run: `col[role="omp.reads",
  chatPart="reply"]` with a wrapping row of `image` thumbnails
  (deduped by path) plus attachment chips, flushed before the
  next reply or prompt, so pictures a session showed are
  visible without expanding anything. Replay merges enrich
  matched entries' media instead of rebuilding.
> The v2 API snapshot this companion reads exposes media as
> `state.content` file items; `state.attachments[]` is a field
> of the stored DB record, which it does not read.
- **Why:** Assistant `read` results held only the text
  `"Image read successfully"` on screen because ingest bound
  `url` instead of `uri` and kept only text — pictures the
  model saw never reached Tern. Note: Tern's fold-head
  extraction (`sf-work-shots`, pictures over the "Worked for…"
  head) did not trigger for our sibling gallery in the
  harness; it renders inline. Moving the gallery inside the
  ending reply (omp's structure) is queued with the native
  audit batch 4.
  > The reads gallery was removed by D72; media stays on its tool.

## D28. Native editing is applied by the protocol, not around it

- **Decision:** The companion declares `edit`/`undo`/`send` but
  applied `edit` events wrong: `text` was assigned as the whole
  draft (it is the inserted chunk replacing UTF-16 `[from,to)`),
  the `len` guard was ignored, the UTF-16 event cursor was
  stored into the rune-based model cursor, and undo restored a
  single slot set at submit. Now: edits splice by UTF-16 range
  under the `len` guard (composer and question other-fields),
  cursor converts rune↔UTF-16 only at the editor boundary
  (model interior stays rune indices), and undo pops a real
  per-edit stack (100 steps, pushed at every draft mutation
  including submit-clear, so a cleared draft comes back).
  The dead `.model-search` edit branch is deleted (the Picker
  draws no field).
- **Why:** A caret-click edit (`from==to`, empty text) would
  have wiped the draft, astral characters desynced the caret,
  and ⌃Z restored the last sent prompt instead of the last
  edit — all visible with Settings › Terminal › Native
  composer editing on.

## D29. Diffs come from the server patch; synthesis is a real diff

- **Decision:** Edit tools carry the authoritative diff in
  `state.metadata.files[]` (`{file, patch, status, additions,
  deletions}`, probed live); snapshot and SSE ingest take
  `patch` (Index: banner stripped, `---`/`+++`/`@@` kept) as
  the tool's `Diff`. The previous input-based path bound
  `oldText`/`newText` keys upstream never sends (`oldString`/
  `newString`), so resumed edits showed no diff at all. Where
  no patch exists (ACP diff items), `buildUnifiedDiff` is now
  a minimal LCS line diff emitting hunks with three context
  lines and `@@` headers, so Tern's diff node folds and
  word-diffs it and `diffstat` counts real changes. Write
  creations diff from the tool input's own `content` (kept as
  `InputContent`) instead of re-reading the file from disk at
  `/diff` time. Tool output kind routes by tool kind, not by
  sniffing output for escape sequences.
- **Why:** A one-word edit in a long file rendered as an
  all-lines red/green wall with inflated `+N −N` stats, and
  resumed sessions lost edit diffs entirely; the server's own
  patch is exact and free.

## D30. Reads gallery lives inside the ending reply

- **Decision:** The `omp.reads` gallery is now the first child
  of the reply that ends the run (omp's structure: a part of
  the assistant message), role-only with no explicit
  `chatPart`, instead of a sibling block. Thumbnails are
  direct `image` children of the wrapping row carrying
  natural `w`/`h` (decoded at blob registration) and stay
  height-bounded. Five harness variants were tried for
  Tern's fold-head extraction (`sf-work-shots`): sibling vs
  inside-reply placement, direct vs wrapped images, with and
  without `max.h`, explicit `chatPart` vs `omp.assistant`
  role reply. None triggered it; the gallery renders inline
  in the reply. The remaining unknowns are Tern-side (its
  hovercard/href image props are not exposed by the Go SDK),
  so extraction stays an open item, not a placement hunt.
  The bespoke tool-detail surface stays until a real-pane
  click test proves the fold opens steps in place (harness
  clicks on fold lines do not open them).
- **Why:** Inside-reply is omp's actual structure and keeps
  dedupe/picture-before-answer behavior identical, with
  natural sizes for Tern's own layout; chasing the extraction
  trigger further without the missing SDK props is guessing.
  > The reads gallery was removed by D72; media stays on its tool.

## D31. Identity and anchoring: stable keys, native anchored sheet

- **Decision:** Transcript node keys prefer upstream IDs
  (snapshot parts now carry part IDs; streamed entries carry
  message IDs) with position fallback, deduped in
  `transcript()` for multi-segment replies sharing an ID —
  replacing pure index keys so Tern keeps node identity
  across append-merge reloads. The model sheet's display
  order has one derivation (`modelDisplayGroups`) shared by
  rendering and keyboard navigation, and rows carry `hits`
  so query matches bold. The sheet anchors at the composer
  (`anchor="composer"` via raw `Props`; the Go SDK Picker has
  no Anchor field yet) — a drop-up sheet in docked panes,
  dropping below in fresh panes, exactly as documented.
  Gallery thumbnails gained omp's hover peek card
  (`omp.reads.peek`: full picture + path) via the SDK's
  `Hovercard` common prop. The refocus-after-modal state
  machine was deleted: harness-proven the editor keeps its
  `focused` caret through picker open/close (the Picker
  draws no field; the focus op persists). The two-phase
  `Selected` on open stays — probed: single-frame does not
  move the selection bar (scroll works, bar adoption needs
  a post-mount change).
- **Why:** Index keys + prefix merging existed to protect
  scroll position; stable IDs give Tern the identity it
  needs natively. Anchoring is the documented Picker mode
  omp's model switcher uses, replacing the centered sheet.

## D32. Completion is the inline Picker at the caret

- **Decision:** `/` and `@` completion is an inline
  (`modal=false`) `ui.Picker` anchored at the editor caret
  with `search="bar"` and a `query{from,to}` UTF-16 range over
  the token after `/`/`@` (the documented omp shape: the bar
  pill holds the query, the editor leaves that range out).
  The Go SDK Picker has no Anchor/Search/Modal fields, so
  they ride `Props` (verified accepted by Tern in harness).
  Arrows move the selection, Enter/Tab accept, Escape
  dismisses until the token changes; digits are typed text
  again. Deleted: the caret `ui.Overlay`, `ui.Suggestions`
  rows, and digit/Tab pick simulation. Model sheet anchoring
  (D31) uses the same Props path.
- **Why:** The overlay placement is the mechanism that
  rendered lost/invisible in the real split layout (D25);
  the anchored picker is Tern's own completion surface and
  renders identically in harness and real panes.

## D33. Mechanical cleanup: rune-safe cuts, catalog-only modes

- **Decision:** Byte-slice truncations that could split UTF-8
  (tray lines, resume titles/dates, report message, shell
  output tail) go through `truncateRunes`/`tailBytes`.
  `nextMode` with no catalog options keeps the current mode
  instead of hardcoding a `build`/`plan` pair. Dead CSS
  (the never-emitted `topencode.model.rail` rules) deleted;
  the bar `order` rules stay — harness-verified the send
  button slides before the cwd text without them.
  `Messages` errors after 32 pages instead of silently
  truncating a transcript.
- **Why:** Mojibake mid-character, a phantom mode pair when
  the catalog is absent, and silent transcript loss are all
  correctness issues hiding in "cosmetic" code.

## D34. Transport gating (6b): SSE leads, DB watch is ACP-only

- **Decision:** Incremental consolidation, not deletion. In
  service mode the SSE feed folds events directly, so the
  DB-stat watch (3s poll + 800ms baseline) now skips entirely
  (`svcMode` gate in `watchSession`/`refreshBaseline`); it
  remains the cross-client signal only for the ACP fallback,
  whose private server hides external writes. On SSE
  reconnect (`server.connected`) in service mode the pane
  resyncs via the idle-only, throttled snapshot reload
  (append-merge), covering events missed during the gap;
  the 2s prompt-done poll stays as a bounded safety net.
  The two divergent serve-spawn/URL-scrape implementations
  collapse into one `opserver.Spawn` (catalog ephemeral
  serves included), `pidAlive` is deleted (`Healthy()` is
  the liveness proof; `kill(pid,0)` passes on recycled
  pids), and service auth username lives in one helper.
  ACP deletion (6a) still waits on the live permission-path
  test.
- **Why:** Polling a database file forever in a mode that
  already receives every event is pure waste and wakeups;
  reconnect-without-resync silently lost turns.

## D35. Usage events are cumulative; question submit was a no-op

- **Decision:** `session.usage.updated` carries
  session-cumulative tokens (probed: fresh session events
  441 → 491 = cumulative, last-message prompt is 50 + cache).
  The meter and turn notice now use the per-step delta
  against the previous cumulative (seeded from the session
  record at load), matching what the snapshot path already
  derived from the last message. Separately,
  `questionAction`'s `submit` case was empty — mouse Send
  merged answers and did nothing, so questions could only be
  answered by keyboard Enter (which calls `questionSubmit`
  directly) or from another client. It now routes to
  `questionSubmit`.
- **Why:** The meter clamped to a permanent red 100% as
  cumulative input+cache grew past the window, and
  tern-opencode questions were unanswerable by mouse —
  both reported live against this session.

## D36. Batch 8 filed upstream (tern-sdk #583–#590)

- **Decision:** The native-audit's upstream asks are filed in
  `stencil-hq/tern-sdk`: Go `ui.Picker` Anchor/Search/Modal
  fields (#583), `ui.Image` overlay children (#584), kv
  change subscription (#585), file-picker API (#586),
  agent-block chooser entry for external programs (#587),
  manifest prebuilt binaries (#588), `sf-work-shots`
  extraction trigger clarification (#589), Picker
  single-frame `Selected` adoption (#590). Until they land,
  the `Props` workarounds (D31/D32), polls, spawn takeover,
  and build-from-source stay as documented tradeoffs.
- **Why:** Every remaining hack in the audit traces to one
  of these eight gaps; centralizing them upstream keeps the
  plugin's workaround surface explicit and shrinkable.

## D37. Transcript nodes are cached; keystrokes don't rebuild 3000 entries

- **Decision:** `transcript()` memoizes its node list on the
  model (`entriesSeq` vs `transcriptSeq`), invalidated by
  `touchEntries()` at every mutation site (streaming appends,
  tool folds, notices, plans, command cards, merges, blob
  registration, cancel/interrupted). Measured on the
  3092-entry live session: full build 17.7ms under the model
  lock (delaying key handling and leaving Tern's optimistic
  typed-text draw visible in the editor for a frame before
  the completion pill claimed it) → ~1.1ms cached frames.
- **Why:** Per-keystroke full rebuilds made typing lag
  letter-by-letter and flashed each completion character in
  the editor before it landed in the picker pill.

## D38. Keystroke frames go through raw ops, not full Render

- **Decision:** The cache (D37) only removed our node
  building; SDK `Render` still recompiles/remarshals the
  whole tree per call (measured 165–530ms at ~3100 entries),
  so typed characters still flashed in the editor for
  frames before landing in the completion pill. Draft-only
  changes now take a fast path (`renderDraft`): raw frame ops
  via `Surface.Send` — picker `set` (anchor range first, so
  the editor redraws with the current held range) then editor
  `set` (text+cursor) — falling back to full `Render` when
  completion mounts/unmounts, menus/pickers/questions own
  the surface, or items run out. Filed upstream as
  stencil-hq/tern-sdk#591 (compile caching + optimistic
  held-range draw).
- **Why:** Per-keystroke latency was dominated by framework
  recompilation, not our view code; ops are the protocol's
  own incremental path and land within the frontend's
  optimistic-draw window when the session is idle.

## D39. Fast path sends no editor ops while completion shows

- **Decision:** Supersedes the op shapes in D38. Raw text ops
  against the frontend editor's held query range corrupt its
  buffer (settled displays like `/resresume`, `/xresume`
  harness-verified across `OpSet{text}`, `OpText` replace,
  and display-splice variants); the hold only engages
  reliably through reconciler-driven full renders. So while
  completion is shown, keystrokes send only picker `set` ops
  (anchor `{caret}` only, no query range) plus cursor — the
  editor mirrors keystrokes optimistically (token visible in
  both editor and pill, no lag, no jump) and resyncs on the
  next full render (pick, close, empty-items transition).
  Plain typing keeps SDK-shaped append/replace editor ops
  against the last sent text. The frontend-side fixes
  (compile caching, optimistic held-range draw) remain
  tracked in tern-sdk#591.
- **Why:** Correctness of the settled editor state beats
  omp's hidden-token cosmetic during completion; every
  variant that manipulated editor text under an active hold
  corrupted in ways a still frame could catch.

## D40. Completion typing uses full renders + spliced display

- **Decision:** Supersedes the completion half of D38/D39.
  While completion shows, keystrokes take full renders (no
  raw ops): the frontend editor's buffer corrupts under
  every raw-op shape tried (`OpSet{text}`, `OpText`
  append/replace, picker-first or editor-first — settled
  displays like `/resresume`, `/xresume` harness-verified),
  and picker-only ops leave the token duplicated in editor
  and pill. Instead the editor node receives the
  token-spliced display text (`editorDisplay`: query range
  removed, cursor at token start) and the picker anchors at
  the caret with no query range — settled states are always
  correct (`/` in editor, query in pill). Plain typing
  (no completion) keeps the D38 fast ops. Remaining cost:
  completion frames pay full `Render` compile (~150–200ms
  at 3100 entries — tern-sdk#591), so token chars can flash
  in the editor for a frame or two on very large sessions
  until the upstream compile cache lands.
- **Why:** Settled-state correctness beats both duplication
  and corruption; the lag is bounded, measurable, and filed
  upstream with numbers.

## D41. Fast-path typing must resync editor text after full renders

- **Decision:** Plain-typing fast ops (D38) move the
  frontend editor buffer past the SDK's sent tree. When a
  later full render's text equals the sent tree's (submit
  clearing `"" → ""`), the reconciler emits no text op and
  the optimistic text stays stuck — undeletable, because
  backspace against an empty model sends nothing. So
  `tryTypingOps` flags `fastDirty` whenever it sends a text
  op, and `renderLoop` after each full `Render` sends one
  authoritative `OpText replace` with the rendered display
  text whenever the tracked sent text diverges from it
  (queued after the diff, so ordering holds under credit
  backpressure).
- **Why:** Any split between reconciler-sent state and
  raw-op state must be reconciled at every full render, or
  the editor silently diverges from the model.

## D42. Narrow composer bar: shrink, fold, pinned place

- **Decision:** At small pane widths the bar overlapped
  itself and pushed send out of the card. The shrink CSS
  still targeted `.sf-select` elements from before the
  native-menu migration (D26); buttons/menus now get
  `flex-shrink: 1; min-width: 0` with ellipsis labels, the
  cwd `.sf-place` gets shrink + `order: 8` (it had jumped
  to the left end when Tern's insertion point shifted),
  and the plus/mode menus carry `composerPart="extras"` so
  Tern's responsive folding can drop them (effort `effort`
  and model `model` parts already did). Verified at
  460/420/340px: labels ellipsize, send stays inside.
- **Why:** Folding parts + shrinkable buttons is the
  documented bar contract; without parts or shrink room the
  row overflows instead of folding.

## D43. The bar's cwd place is hidden (agent-pane overlap)

- **Decision:** `.sf-place` and `.sf-caption` are
  `display: none` in our surface. The overlap lives in the
  *unfocused* composer: Tern folds it to a bar-only row and
  draws the pane caption (`OpenCode · tern-opencode`) at
  the bar's left, exactly where the model button sits —
  harness-reproduced with a split whose right pane loses
  focus (caption rect `[763,454,380,16]` over the model
  button; place itself already hidden). The cwd/title
  remains visible in the pane tab.
- **Why:** A deterministic absence beats an intermittent
  overlap whose trigger lives in frontend bar layout we
  don't control (cf. #589-class clarifications).

## D44. Bar items optically aligned (icon + menu labels)

- **Decision:** Three measured 2px-class misalignments in
  the composer bar, all ink-center-verified in harness
  crops: the icon-only plus glyph sits high in its box
  (translateY +2px on `.only-ic .sf-btn-ic`), and both
  menu-trigger labels (effort, mode) sat 2px above the
  plain model button's label (translateY +2px on
  `.sf-menu-trigger .sf-btn-label`, inline-block so the
  transform applies). Button boxes were always centered;
  these are glyph/layout optical offsets inside Tern's
  button internals.
- **Why:** At bar scale, 2px reads as sloppiness; measured
  ink centers now coincide across plus, model, effort,
  and mode.

## D45. Prompts submitted while busy are queued, not dropped

- **Decision:** Enter (or the editor `send` action) while a
  turn runs captures the prompt — attachments included,
  collected at queue time — into a local queue shown as
  removable pills in the dock (`chatPart="queue"`). Each
  turn finish (`finishPrompt`, the single drain point for
  SSE idle, the done-watcher safety net, and ACP returns)
  pops one queued prompt: user bubble appended, prompt sent.
  Clicking a pill removes that queued prompt.
- **Why:** Previously `submit()` returned silently while
  `prompting`, so a message typed during a long turn could
  not be sent at all — the user had to wait, then re-Enter.
  Queueing is the native chat contract (cf. Rune's queued
  prompts) and the editor's `sendable` flag correctly stays
  true while busy; only sendability-gating was wrong.
- **Verified:** harness — prompt sent while busy shows the
  pill, clears the draft, and auto-sends at turn end
  (second reply received with no further input).
- **Amended by D54:** the user bubble is now appended at
  queue time, not at drain time.

## D46. Clipboard pastes are stock pasted-image-N mentions

- **Decision:** Ctrl+V/Ctrl+U clipboard images stage as
  `pasted-image-N.png` (per-pane counter, skipping any name
  already staged) and insert the `@pasted-image-N.png`
  token at the caret, exactly like the stock TUI paste. At
  submit the token binds as the block's mention (the
  service prompt carries name + mention range; the model
  receives a labelled `Attached file: pasted-image-N.png`
  per image) and is consumed rather than resolving as a
  workspace path. Removing a paste chip strips its token
  from the draft.
- **Why:** Every paste used to stage as `clipboard.png`
  with no mention, so two pasted images were
  indistinguishable downstream — identical names, bare
  unlabelled images — and chip removal (by name) always
  took the first match. Stock paste gives each image a
  unique name anchored by a mention token; matching that
  shape makes OpenCode treat each paste as its own
  attachment.
- **Verified:** unit tests (distinct names, token binding
  and consumption at submit, token strip on unstage,
  two-file mention ranges on the service wire) and a local
  `opencode serve` probe against a mock provider: the old
  shape arrives as two bare images, the new shape as
  labelled attachments, both images intact.

## D47. /compact is a local command on the service endpoint

- **Decision:** `/compact` joins the local commands. In
  service mode it POSTs `/api/session/{id}/compact` (empty
  body; the server defaults to steer delivery, running the
  summary before the next model call, ahead of queued
  messages) and lets the existing SSE compaction notices
  report progress. No session yet is a notice, not a silent
  prompt. The ACP fallback (unused in practice) reuses the
  prompt cycle with the literal `/compact` text, which the
  ACP server itself intercepts.
- **Why:** `/compact` used to pass through as prompt text:
  the service prompt endpoint does not intercept it, so the
  model received the literal string "/compact" and no
  compaction ever ran — despite the context meter
  advertising `/compact to free context`. The endpoint is
  the stock TUI's own trigger.
- **Verified:** unit tests (parse, wire shape, no-session
  notice) and a local `opencode serve` probe against a mock
  provider: POST returns the steer compaction message and
  the summarization calls follow, while prompt text
  `/compact` reaches the model verbatim.

## D48. Server commands run via the command endpoint

- **Decision:** A non-local `/name` draft whose name is a
  known server command (catalog `/api/command` names plus
  the builtin templates `init`, `review`, `goal`,
  `automation`, which the list endpoint does not report)
  submits to `POST /api/session/{id}/command` with the rest
  of the draft as argument text; staged/@ attachments ride
  as command files and skills exactly like a prompt.
  Unknown slash text still goes to the agent verbatim.
  Queued-while-busy commands keep their name/args and drain
  through the same endpoint. The catalog folds command
  names into `model.Commands`, so `/` completion lists
  them in service mode too.
- **Why:** Server commands sent as prompt text reached the
  model literally (verified: `/init` arrives as-is; the
  command endpoint expands the template). This silently
  broke every builtin and user-defined command in service
  mode, and without the catalog fetch they never completed
  either.
- **Verified:** unit tests (detector, name merging, wire
  shape with mention-carrying files, end-to-end submit
  with a staged paste) and a local `opencode serve` probe
  against a mock provider: `/command` expands `init`,
  accepts `review`/`automation`, validates `/goal` args,
  and 404s unknown names.

## D49. /rename and /fork are service session operations

- **Decision:** `/rename [title]` PATCHes the session title;
  bare `/rename` generates one transiently via
  `session/generate` (session context in, history
  untouched) from a transcript excerpt, cleans it to one
  line, and PATCHes it. `/fork` POSTs `/fork` with the full
  history and switches the pane to the fork via the normal
  session load. Both refuse while prompting or without a
  session, and notice as unavailable without the service.
- **Why:** These are plain session mutations stock clients
  expose as slash commands; the v2 API has exact endpoints
  for both (title PATCH verified; location PATCH is
  silently ignored, so `/cd` cannot reuse it).
- **Verified:** wire tests for PATCH and fork bodies, a
  command test for the rename round-trip and the fork
  pane switch, and a local `opencode serve` probe against
  a mock provider (title sticks, fork copies history).

## D50. /undo commits a staged revert immediately

- **Decision:** `/undo` finds the last user message via
  the message list, stages a revert at it, commits, and
  reloads the snapshot. No redo state is kept (the server
  `DELETE /revert` clear path is unused), and file
  reversion rides the stage response's file list, which
  the probe showed empty for a plain exchange.
- **Why:** Revert is the server's own undo-the-last-turn
  mechanism (stage, then commit); committing
  immediately matches the one-shot Rune command and
  avoids a staged-revert limbo in the surface. Draft-text
  undo (Ctrl+Z) is a separate, editor-level path and is
  untouched.
- **Verified:** wire test for stage/commit bodies, a
  command test asserting stage-before-commit order, and
  a local `opencode serve` probe: after commit the
  message list ends before the reverted exchange.

## D51. /btw rides session/generate; /export gains JSON

- **Decision:** `/btw <question>` POSTs `session/generate`
  and shows the answer as a command card. Generate is
  transient by contract — session context in, no history
  mutation (tokens still count toward session totals) —
  which is exactly the one-shot side question. `/export`
  keeps markdown by default and writes the session
  messages as JSON when the target is `json` or ends in
  `.json`, inside the same workspace path rules.
- **Why:** A side question sent as a prompt would enter
  the conversation forever; generate exists precisely for
  context-aware one-shots. JSON export is the stock
  export shape, added beside the existing markdown.
- **Verified:** command tests for the btw card round-trip
  and the JSON file contents, and a local `opencode serve`
  probe: generate returns text with the message count
  unchanged.

## D52. Remaining Rune commands map to honest local surfaces

- **Decision:** `/mcp` lists servers with live status via
  `GET /api/mcp` (the v2 API exposes no connect/disconnect
  toggle — verified by probe: only list and resource
  catalog routes exist). `/connect`/`/login` show the
  terminal `opencode auth login` flow; `/feedback` copies
  the GitHub issues URL and cards it; `/terminal` notices
  that Tern owns panes and `!` runs shell here; `/open`
  opens the session picker (files stay on `@`, commands on
  `/`). `/cd <dir>` switches the pane: session location is
  immutable server-side (PATCH location is silently
  ignored — probed), so it validates the directory, clears
  to a fresh session there carrying model/mode/effort over
  like `/new`, and reports the new cwd.
- **Why:** Each command gets the closest truthful surface
  the Tern companion and the v2 API actually support,
  instead of a literal prompt the model cannot act on.
- **Verified:** command tests for the MCP card, cd switch
  semantics, and the info cards; server probes for the
  MCP route surface and ignored location PATCH.

## D53. Transcript nodes freeze once; streaming rebuilds only the tail

- **Decision:** `transcript()` keeps its typed node cache
  (D37) and now also snapshots the loop state at the last
  entry boundary (pending gallery media, gallery index,
  seen-key counts), so a mutation of only the last entry
  replays that one entry over the cached prefix.
  `AppendChunk` marks only the tail dirty (`touchEntriesFrom`);
  every other mutation still invalidates from the start.
  `frozenTranscript()` resolves the cached nodes once into
  plain `tern.Node`s with generic props, so the SDK's
  `ui.Build` JSON roundtrip per node runs only when a node is
  rebuilt, not on every frame. Measured on a synthetic
  3000-entry transcript (Ryzen 7 5700U): steady `Render`
  compile+diff 73ms → 20.5ms, per-delta streaming frame
  ~80ms → 20.8ms (of which our rebuild+freeze is ~0.3ms).
  A regression test diffs the incremental view against a
  full rebuild after each streamed chunk.
- **Why:** Every delta recompiled the whole tree, and the
  SDK's per-node JSON marshal/decode plus prop normalization
  dominated that compile; freezing once and rebuilding only
  the streaming tail removes both from the hot path without
  changing the view the user sees.

## D54. Queued prompts show in the transcript at queue time

- **Decision:** Amends D45: submitting while a turn runs still
  captures the prompt into the local queue (removable dock
  pills) but also appends its user bubble immediately, tagged
  with a `queued-N` entry id; draining the queue sends it
  without adding a second bubble, and removing a pill removes
  its bubble. A drained command with no attachments now runs
  (the old `next != nil` guard skipped nil block lists).
- **Why:** The prompt was accepted but invisible for the whole
  turn (only a dock pill), which reads as "my message was
  lost"; the user retyped it elsewhere. A queued command with
  no files was silently never sent.
- **Verified:** unit tests (bubble shown at queue time, no
  duplicate after drain, pill removal drops the bubble).

## D55. Subagent tray reflects child-session liveness

- **Decision:** A `subagent` tool completes in the parent the
  moment its child is backgrounded (`metadata.status =
  "running"` + child `sessionID`); the child session then
  runs for minutes more. Tools carry `ChildRunning` from
  that metadata (snapshot and SSE ingest), reconciled every
  3s against each child session record's `time.busy`/`idle`
  (`Session.Busy`) while any child is flagged running. Tray
  cards report `running` (never `quiet`) while a child runs;
  card names fall back to the tool's intent (the parent's
  description), and the doing-line skips upstream's
  background-notice boilerplate. The same `Busy()` check
  replaces the dead `/api/session/status` poll in
  `watchPromptDone` (that route 400s on the current service;
  the safety net silently never fired).
- **Why:** Rune shows running subagents as a pill; before
  this, our cards read `done` instantly, the tray went
  `quiet`, and Tern hid it entirely — no feedback at all
  while subagents worked after the parent turn ended.
- **Verified:** harness — prompt launching two subagents:
  tray shows both cards running (by description) while the
  parent turn is done, flips to checkmarks on completion,
  then hides when quiet.

## D56. Per-cwd prompt history recalled with Up/Down

- **Decision:** Submitted non-local drafts append to a per-cwd
  list in `prompt-history.json` (plugin data dir, cap 100,
  adjacent duplicates skipped, written atomically off the lock).
  Up/Down in the composer walk the list, saving the draft being
  edited and restoring it past the newest entry; entering a
  picker, completion, `/cd`, `/clear` or `/new` ends the walk.
- **Why:** The state contract promised per-cwd history and the
  composer had no line-up/down bindings, so recall was free to add
  without disturbing multi-line editing.
- **Verified:** unit tests (walk forward/back with draft restore,
  cap and dedupe, file round-trip).

## D57. Reopen filter resumes our own panes

- **Decision:** The host half registers `reopen`: when the
  reopened pane's last line named our shim or companion, it
  returns the POSIX-quoted companion with `--agent-block`.
  Anything else (or Windows, or an unknown line) returns nil
  and Tern keeps its default. The session itself comes from
  per-pane state, so Tern's appended `--resume <id>` is
  ignored by the companion.
- **Why:** `architecture.md` promised the filter and the chat
  pane must come back as the native surface after a daemon
  restart, not as whatever line the shell was left with.
- **Verified:** syntax/type analysis of `host.luau`; live
  restart behaviour needs a Tern daemon restart.

## D58. Tool details open in a bounded screen surface

- **Decision:** Every tool card carries a `Details` head action
  (`Tools` entry, activate item `detail`). It opens a
  discarded screen surface (`Role topencode.detail`) that draws
  the tool's full record: name, status, target, exit code and
  duration, the whole diff, the untruncated output and its media.
  The view is rebuilt from the tool each frame, so it stays live
  while the tool runs; Escape or the back button closes it, and
  it closes itself when the tool disappears (`/clear`, `/new`,
  `/cd`, session switch).
- **Why:** D21 promised a bounded detail surface instead of
  expanding everything into the transcript, and long outputs were
  only visible folded inside the chat.
- **Verified:** unit tests (details action present, full record in
  the detail view, view for a missing tool reports closed); the
  screen surface itself needs a live Tern pane.

## D59. Tern 0.9.57's decoration rules outrank the surface sheet

- **Decision:** The `.sf-place` and `.sf-caption` hides in the
  program sheet carry `!important`, and the composer bar passes
  `hostChips: []` so Tern adds no cwd chip of its own.
- **Why:** Tern 0.9.57 styles its composer decorations with
  selectors that beat the scoped surface sheet (even
  `.sf-dock .sf-deco.sf-place` lost), so D42's shrink rules and
  D43's hides stopped applying: the folder chip reappeared and
  the folded caption drew over the plus and model buttons.
  `!important` is the only lever a program sheet has left;
  `hostChips` is the documented way to drop the chip.
- **Verified:** headless serve (`tern serve --control`) with the
  companion in a pane: before, the caption box sat over the bar;
  after, both decorations measure zero and the bar fits at
  340 px.

## D60. Composer bar keeps its send and its carets inline

- **Decision:** The bar's menu triggers are inline flex with the caret in
  flow, their anchors center themselves in the row, and the send button
  opts out of shrinking.
- **Why:** Tern stacks a menu's caret under its label in this bar, and
  the D42 shrink rule also applied to send, which can collapse it to zero
  width in a narrow pane with long model and mode names.
- **Why (alignment):** Tern sets the menu anchor's own alignment, so the
  row's `align-items` cannot center it; `align-self` on the anchor does.
- **Verified:** headless serve at 460 and 340 px: carets share their
  labels' line, every item's center is the row's, send stays 28 px, and no
  item overlaps.

## D61. Busy Enter interrupts, Ctrl+Enter queues

- **Decision:** Enter while a turn runs queues the prompt and cancels the
  running turn; Ctrl+Enter only queues. The queue and its pills stay as
  in D45.
- **Why:** Tern 0.9.55 aligned ACP chats with omp: a message sent while
  the agent works interrupts it, and Ctrl+Enter sends after the turn.
- **Verified:** unit tests (Enter marks the streaming reply interrupted
  and queues; Ctrl+Enter queues without marking it).

## D62. Effort is one glyph, one picker

- **Decision:** The bar shows Tern's effort glyph inside the model chip
  (`composerPart` `model`) instead of a text menu; clicking the chip opens
  the model picker, which chooses model and effort together. `/effort`
  still sets the level directly.
- **Why:** Tern 0.9.57 moved ACP chats to one thinking-level picker, and
  the separate effort menu duplicated the model panel's.
- **Verified:** unit tests (glyph carries the mapped level and levels;
  a click opens the model panel).

## D63. Context is the last assistant step, cleared by compaction

- **Decision:** `ContextUsed` comes from each assistant step's own tokens
  (`session.step.ended`, counted as Tern's session view does: input, output,
  reasoning and cache read/write), not from the delta of the session's
  cumulative usage. A completed compaction clears it until the next step,
  and compaction messages replay as notices when a session resumes.
- **Why:** Cumulative usage never shrinks, so the compaction request's own
  large usage was shown as the context left behind (563k after compacting),
  and the compaction vanished from the conversation on reopen because the
  snapshot skipped its message type. Tern's own TUI reads the last
  assistant message after the last completed compaction and draws the
  compaction as a divider.
- **Verified:** unit tests (usage alone moves nothing; a step sets the
  meter; compaction clears it and its usage is ignored; a snapshot with a
  trailing compaction hides the meter, keeps the notice, and a later reply
  restores it).

## D64. Shift+Enter breaks the line; a parted edit resyncs

- **Decision:** Shift/Alt/Meta+Enter insert a newline in the composer
  (Ctrl+Enter still queues). When an `edit` event cannot be folded into
  the draft (length or completion range mismatch), keep the model's text,
  mark the editor dirty and take a full render, which ends with an
  authoritative text replace. Every full render after fast-path typing
  also ends with that replace, whatever the rendered text says.
- **Why:** The fast path sends raw text ops past the SDK's sent tree, and a
  parted frontend buffer left the drawn text duplicated with no way to
  delete it; the old resync only ran when the rendered text differed, which
  is exactly not the case when the buffers have already parted.
- **Verified:** unit tests (Shift+Enter inserts at the caret; a mismatched
  edit keeps the draft and marks the resync). The duplicate itself has no
  deterministic repro yet; headless typing and a full render keep the
  editor text exact.

## D65. The app owns a thought's fold

- **Decision:** A thought draws its own head (`topencode.thinking.head`, a
  quiet chevron button) and the app keeps each thought's open state,
  defaulting to open. The Markdown body sits in a plain `section` with
  `chatPart = thought`; Tern's local `collapsible` fold is not used.
- **Why:** Tern's chat capability drops a finished thought's head when
  *Fold thinking* is off, so the thought could not be opened, and the
  local fold state was lost across the frequent streaming renders. The
  head and body must survive both, and stay visible in a split pane.
- **Verified:** headless Tern: the head reads `Thought · 2.6s`; a click
  hides the section, another brings the whole 211 px body back. Unit
  tests cover the head, the closed state and the default-open body.
  > Default-open is superseded by D73: thoughts fold by default and
  > show their first line in the head.

## D66. Tool details float over the chat

- **Decision:** A tool's Details action draws a modal `overlay` in the
  main surface's layer (`anchor center`, `size lg`) instead of opening an
  in-place screen surface. Escape or its close button dismisses it; the
  transcript underneath is untouched.
- **Why:** The screen surface replaced the whole view just to read a
  command's record, and leaving it meant rendering the chat again.
- **Verified:** unit tests: the overlay carries the full record and
  takes the layer; the chat view stays as it was.

## D67. Server commands lead the slash list; default effort is unresolved

- **Decision:** A bare `/` lists server commands (custom ones included)
  before the local set. Nested command names such as `git/commit` match.
  The `default` effort variant maps to the unresolved `auto` ring, and a
  level just chosen from the picker survives the catalog refresh.
- **Why:** Custom commands sat under 17 local rows and read as unmapped;
  `default` drew a medium ring though it names no depth; `effortChoicesFor`
  could reset the chosen level back to the catalog's current value.
- **Verified:** unit tests (bare-slash order, nested server command, effort
  mapping, default glyph). Live: a `hello` command from
  `.opencode/command/hello.md` led the list and ran.

## D68. A clicked level applies at once; the effort survives row moves

- **Decision:** Clicking a thinking level in the model panel applies it
  to the current model immediately (the panel stays open), and a chosen
  effort is kept when moving to another model that offers it. The
  composer's effort ring and label sit in an explicitly centered row
  with the standard small gap.
- **Why:** A level was only a pending value: dismissing the panel after
  clicking one discarded it, so the composer kept the old ring. Row
  moves reset the effort to default. The ring touched the label with no
  gap.
- **Verified:** unit tests (level click sends the model update and keeps
  the panel open, effort survives selection, chip row geometry). Live:
  clicking the top level then closing with Escape left the session at
  `max` and the composer ring at max.

## D69. Thought bodies are plain Markdown, not Tern thought parts

- **Decision:** A thought renders as our own head button over a plain
  Markdown body; the body carries no `chatPart` marker. Tern's thought
  treatment is not used.
- **Why:** Tern draws an `md` under a thought as a step rail and folds
  every step to a one-line head once the turn moves on, so the text was
  clipped to a single line - worst in a split, where the pane is narrow.
  Our head already owns the disclosure, so the rail added nothing but
  the clamp.
- **Verified:** unit tests on the thought body (no thought marker, live
  and took props, stream flag). Live in the running session
  `ses_d853...`: at a 500px split width the body wraps to two lines at
  full width instead of clipping, and the reply message is untouched.

## D70. Question submit carries answers in Value; other edits are path-qualified

- **Decision:** The Questions submit action's answers ride `Value` (a
  map), not `Values`; the handlers merge both. Other-field edit/undo
  events carry path-qualified ids (`dock.questions.q0.other`), so the
  item key resolves by matching known question ids (last segment as
  fallback), never by trimming the whole prefix. The rendered
  `Answers` map carries other text under its question id. Form and
  ACP answers are built under the lock, other text winning.
- **Why:** All three paths dropped a typed answer: submit read only
  `Values` (empty), other edits stored under the qualified prefix
  (`dock.questions.q0`) while submit and render keyed by `q0`, and
  `Answers` never showed the other text to the host. The form reply
  went out as `{"answer":{}}`, which the server renders as
  `"Unanswered"` — the agent continued as if the user had dismissed
  the question.
- **Verified:** unit tests reproduce the live failure first (qualified
  edit stores under `q0`, a `Value`-only submit reaches the form
  reply, other text renders in `Answers` and reaches the server).

## D71. Background shells live in the composer bar and tool cards

- **Decision:** In service mode, the surface tracks the running shells
  for the pane's directory from REST (`/api/shell` list/record/output/
  delete) and SSE (`shell.*`, `session.shell.*`), bounding retained
  entries and output. The composer bar shows a `1 shell`/`N shells`
  menu of running commands; picking one opens a centered modal with
  command, cwd, live paged output and a Stop button. Backgrounded
  `bash`/`shell` tool calls (`metadata.status = "running"`, `shellID`,
  `pid`) draw as running with an age and gain Shell output and Stop
  shell actions until their shell exits; snapshot replay registers
  each tool's shell so reload keeps that action. Output is drained
  before a stop and on exit so it survives deletion; `/cd` resets
  tracking and SSE reconnect or session reload reconciles against the
  running list (shells under 3s stay provisional).
- **Why:** OpenCode runs long commands in the background, but the
  surface showed nothing once the tool call was accepted and had no
  way to see output or stop the process. The service owns those shells
  outside the ACP session, so the state has to come from its shell API
  and events. The shell REST routes require a `location[directory]`
  query; without it the output endpoint 404s.
- **Verified:** unit tests cover event folding, snapshot tools and
  merge, directory filtering, paged output capture/follow, stop and
  kill failure, reconciliation, menu selection and the detail overlay;
  live in headless Tern with a shell spawned against the shared
  service: the bar showed `1 shell`, the modal streamed output, Stop
  killed the shell while keeping its output, and a relaunch restored
  the chip from the running list.

## D72. Tool media stays on its tool; no pooled reads gallery

- **Decision:** The transcript no longer accumulates tool media into
  an `omp.reads` gallery at replies or the end. Each tool renders its
  own pictures and attachments in its body, and Tern's work fold
  previews tool pictures natively. The gallery node and its tail
  accumulators are removed; the transcript cache keeps only the entry
  prefix, seen-key counters, and frozen nodes.
- **Why:** Pooling every image read since the previous reply flushed
  all of them together at the bottom, so old images resurfaced at the
  end after 20 image-free messages and duplicated the inline preview.
  Supersedes the gallery placement in D27 and D30.
- **Verified:** unit test shows tool media stays inline, a reply gets
  only its body, and no trailing gallery is emitted; `go test ./...`
  and `go vet ./...` pass.

## D73. Thoughts fold by default and preview their first line

- **Decision:** A thought starts closed unless the app's per-thought
  open map explicitly says otherwise; the toggle defaults to closed, so
  the first click opens it. The head keeps `Thought · elapsed` and
  appends the first non-empty line (truncated like the task prompt
  head), so a folded thought still says what it was about.
- **Why:** Thoughts rendered fully open by default, flooding the chat;
  folding them matches Tern's Fold thinking on behavior while the first
  line keeps them scannable without clicking.
- **Verified:** unit tests cover default-closed rendering, the first-line
  preview, explicit open/closed overrides, and the first toggle opening
  the thought.

## D74. The context window follows the active model

- **Decision:** `ContextSize` is refreshed from the catalog model's
  `limit.context` whenever the active model changes or the catalog
  arrives: model picker, `/model`, session record load, `config_option_update`,
  `session.model.selected`, `session.step.started`, and ACP session loads.
  `ContextUsed` clamps to the new window; an unknown model clears the
  window instead of keeping the previous model's size.
- **Why:** `ContextSize` was only filled when zero or from ACP
  `usage_update`, so switching from a 4.2M model to a 200k model kept
  showing `/ 4.2M`; service steps report usage without a size.
- **Verified:** unit tests cover `/model` selection, picker selection,
  session record backfill, late catalog arrival, and service
  `session.model.selected` / `session.step.started` clamping.

## D75. Prompt-cache meter in the companion; usage is a floating sheet

- **Decision:** The companion tracks per-step and session-cumulative
  prompt tokens (`input`, `cache.read`, `cache.write`): seeded from the
  session record, summed over snapshot messages, and accumulated from
  `session.step.ended`. A ⛁ chip beside the context meter (foldable
  `extras` part) shows the last request's hit rate with the expiry
  countdown when a TTL is known (env `TOPENCODE_CACHE_TTL`, anthropic
  5-minute heuristic, unknown otherwise); `/usage` and `/context` open
  a modal `ui.Overlay` sheet in the layer (the tool-detail pattern)
  instead of appending a transcript card — stage, split meter, session
  hit and list-price savings, last-eight requests, and the session
  block. Countdowns are Tern-clocked `elapsed` nodes (negative age),
  so the sheet needs no periodic re-render; it also closes on an
  outside press. Facts are
  published atomically to `<plugin-data>/opencode-usage/panes/<pane>.json`
  (deleted on exit) for the sibling `tern-opencode-usage` plugin;
  stage derivation stays the publisher's (raw facts, `v: 1` schema).
  Compaction stamps `CompactedFrom/At`; the first post-compact step
  stamps `CompactedTo`, and the compacted stage supersedes the old
  countdown until then.
- **Why:** Cache hit and rebuild cost change what you do next (send
  now, wait, or `/compact` first), unlike turns/steps/TPS. The
  meter-plus-sheet shape follows `horizon-loop/agent-cache-meter`
  (last-request split, stage badges, pane state files for a Tern
  window plugin); the sheet replaces the transcript card because a
  usage lookup is not part of the conversation.
- **Cost accepted:** the TTL is an estimate — OpenCode exposes neither
  cache lifetime nor a warmer, so unknown-TTL providers show no
  countdown rather than a wrong one; prices are catalog list prices
  for the current model, so savings is an estimate after a mid-session
  model switch. Go quota stays QuotaDeck's (D6 untouched): nothing
  here polls a limits endpoint.
- **Verified:** unit tests cover step/snapshot accumulation, stage
  transitions, TTL resolution, chip labels (warm/cold/unknown),
  `/usage` opening the sheet with no transcript entry, and the
  published state file's schema, expiry, and deletion.

## D76. Composer input: word keys, compact queue pills, settled typed-ahead text

- **Decision:** Ctrl/Alt+Backspace, Ctrl/Alt+Delete, Ctrl/Alt+←/→
  (and Ctrl+W, Alt+B/F) edit or move by word, Ctrl+Home/End jump to
  the text's ends; a word is a letter/digit/underscore run, separators
  skipped. Queue pills show only an × and their index: the queued
  prompt already has its transcript bubble (D54). Raw editor text ops
  keep a 120 ms debounce that ends the burst with one coalesced full
  render, and every full render whose snapshot draft moved underneath
  it ends with an authoritative text+cursor replace.
- **Why:** Ctrl+Backspace/← reached the app and were swallowed; the
  pill repeated the bubble's text (a screenshot showed the same path
  twice); Tern draws typed-ahead text until a full frame shows it, so
  raw-op-only frames left the ahead text drawn over text the app had
  already read, and a render built from a stale draft could rewind the
  editor. The debounce settles the editor after each burst without a
  render per keystroke.
- **Verified:** unit tests for word edit/move/delete and compact pill
  labels; headless serve with a deliberately slow app: the typed-ahead
  span stayed drawn past 7 s before, and is gone 1 s after the burst
  with the editor holding the full draft after.
  > The raw-op debounce and resync in this decision are removed by D77.

## D77. Composer input is reconciler-only; no raw editor ops

- **Decision:** Every keystroke, native edit, and undo takes the one
  full-render path (`App.render` → `Surface.Render`). The raw-op fast
  path (`tryTypingOps`, `renderDraft`, the post-render text replace,
  the debounce settle) is deleted, along with its sent-tree tracking.
  Native `edit` events keep the documented contract: apply by splice
  only when `len` matches the held text (the spliced display text
  while completion shows), otherwise drop the edit and let the next
  frame resync. Supersedes the op shapes in D38–D41, the resync in
  D64, and the debounce in D76.
- **Why:** Raw `text`/`set` ops move the frontend editor buffer past
  the SDK reconciler's sent tree. The next full render then diffs
  against a tree the frontend no longer holds: an append of the same
  suffix the frontend already drew as typed-ahead text (protocol:
  typed text draws at once and goes when a frame shows it), or a
  replace under completion's held query range, corrupts or doubles
  the drawn text — the recurring "keys duplicate in the composer"
  reports, ours alone. omp, tern-agy, and the SDK chat example all
  use the single reconciler path (full render per key, native edits
  spliced by `len`). The performance reason for the fast path is
  gone: the frozen transcript (D53) brings a steady full render to
  ~20 ms, and `renderLoop` coalesces bursts.
- **Verified:** `go test ./...` and `go vet ./...` pass; the stale-len
  edit case keeps the model draft (unit test).

## D78. Shells are owned per session, not per directory

- **Decision:** A shell record reaches tracking (events and the
  reconcile list) only when it belongs to this pane: its recorded
  session is the pane's session, a tool in this session references
  it, or the record carries no session. Amends D71's directory
  tracking.
- **Why:** The directory filter admitted subagent children's shells
  (same cwd): every short command a child ran flashed the `1 shell`
  chip in the parent, show/hide constantly, while the parent session
  itself ran nothing. Shells of other sessions in the same folder
  blinked the same way.
- **Verified:** unit tests (child-session `shell.created` and
  `session.shell.started` ignored and no chip; a tool-referenced
  shell stays tracked).

## D79. Subagents are named by task and agent type, never session id

- **Decision:** Subagent tools capture the input's agent type
  (`Tool.Agent`, from `agent`/`subagent_type`). Every surface that
  names a subagent — tool head verb, tray card name and doing-line,
  drill-in title — uses description, then agent type, then a human
  title, and never a raw `ses_…` id (a title equal to the child id
  is discarded; tray doing-lines skip lines carrying a session id).
  The assistant's own prose is upstream text and is not rewritten.
- **Why:** Subagents surfaced identified by session id in the tray,
  tool heads, and drill-in titles whenever no human title arrived
  (service ingest never sets one), while the id is in every record
  as the one string that must never become a display name.
- **Verified:** unit tests (name fallback order never yields the
  id; `agent`/`description` inputs land on the tool and its head).

## D80. Context lives in a bar button; the sheet leads with the window

- **Decision:** The meter row above the editor is gone. The bar
  carries a quiet gauge button (`composerPart="usage"`, so Tern's
  responsive folding owns its narrow-pane life) showing the used
  share of the window — the prompt-cache glance (stage countdown,
  hit rate) while no window is known — opening the context sheet.
  The sheet leads with the window: ring meter, used-of-total line
  with the session cache hit, free space, and the last request's
  prompt split as stacked parts of the window; then the existing
  cache stats, stage countdown, split donut and request table; the
  session block becomes a table (rows scaled to the largest, share
  of session tokens) with mode/effort/cost/session as one muted
  meta line. The send button's arrow-up becomes Tern's return
  glyph (`corner-down-right`, ⏎). Supersedes the meter placement
  in D63/D75 (facts and sheet unchanged).
- **Why:** The meter line cost a row above every draft for one
  number, and its chip duplicated the sheet's first fact. A button
  in the bar is where omp-scale composers keep usage, and the
  sheet's old key/value block buried the window share under
  session trivia.
- **Verified:** unit tests (button label/title/tone and nil cases,
  bar order with the button beside send, sheet graphics counts,
  return glyph on the send button).
  > The cache fallback in the context button and the window-first
  > sheet are superseded by D83.

## D81. Completion elision is the picker's query anchor, not a splice

- **Decision:** The completion picker anchors with
  `AtCaretQuery(editor, from, to)` over the token's UTF-16 query
  range, and the editor node always carries the full draft.
  `editorDisplay` splicing and the edit-range remapping under
  completion are deleted; native edits apply to the full draft.
  Supersedes the display half of D40.
- **Why:** Splicing our own copy of the text meant two buffers for
  one field: the frontend's typed-ahead draw kept the token drawn
  in the editor while the pill also carried it, and every raw-op
  variant explored under D38–D40 corrupted that parting. The
  query anchor is the documented mechanism (the editor elides
  that range itself, `.sf-editor.elides`), and with reconciler-only
  frames (D77) there is no second buffer left to part.
- **Verified:** unit tests (anchor carries the query range; edits
  under completion apply in full-draft coordinates).
- Also in this change: the send button is Tern's native `enter`
  keycap (`ui.Kbd`, the tern-agy shape) — a button icon, `Keys`,
  or the ⏎ text glyph all draw the same bent arrow pointing
  right at bar size, correcting D80's icon choice.

## D82. Subagent back bar floats in the layer

- **Decision:** The drill-in's back bar (back button + title) is a
  non-modal top-anchored `overlay` in the child surface's layer,
  not the first row of `main`. The row carries a standard gap and
  the title truncates with grow.
- **Why:** As a `main` row the bar scrolled away with a long child
  transcript, so going back meant scrolling to the top; the row
  also had no gap between button and title. The layer floats
  above the scrolling transcript (the documented overlay
  placement), so the way back is always on screen.
- **Verified:** unit test (layer holds one top-anchored non-modal
  overlay with a gapped row; transcript alone in `main`).

## D83. Context is Rune's breakdown; cache stays its own sheet

- **Decision:** The gauge button is context-only: the used share of
  the window, opening a sheet built from the server's experimental
  context endpoints (`/api/experimental/session/{id}/context/usage`
  and `/raw?includePrompt=true`, anomalyco/opencode#68429) — the
  same data source as Rune's `plugins/context`. The sheet mirrors
  that plugin: ring + used-of-total + session cache-hit header with
  Raw/export actions, segmented rail with the auto-compact tick,
  proportional category map, Added/Total/Cache temporal chart, and
  Session / Setup & rules ledgers with drilldown rows; `Raw` opens
  the full-screen modal (wire tape, slot-filtered rail, per-part
  reader with tool input/output/error sections and copy). Estimates
  reconcile against the measured prompt exactly as Rune's
  `analyze.js` does (scale within tolerance/drift, suppress on
  mismatch, unattributed residual). Prompt-cache facts are not
  folded into the context button: the separate cache button (stage
  countdown / hit rate, `composerPart="extras"`) and `/usage` keep
  the D75 cache sheet — stats, stage countdown, split donut,
  request history, and session totals — while `/context` opens the
  context sheet. Supersedes D80's combined button/sheet.
- **Why:** The combined button conflated two questions (“what fills
  the window?” vs “is my prefix cached?”) and the old sheet could
  not answer the first at all: per-category attribution, growth
  over time, and raw parts exist only behind the context endpoints,
  probed live at server 2.5.1 (buckets, steps, prompt parts, and raw
  text all present). The cache sheet's facts remain the local
  per-step accounting from D75, published for tern-opencode-usage
  unchanged.
- **Cost accepted:** the map is a proportional flex row rather than
  Rune's squarified treemap (Tern has no absolute box layout for
  tiles), and older servers without the endpoints get the upgrade
  notice with retry, matching Rune.
- **Verified:** wire tests for both endpoints and the single-message
  fetch; unit tests for reconciliation (scale/mismatch), formatting,
  sheet graphics, raw-part matching, and the `/usage` vs `/context`
  split; headless Tern against a live session for button, sheet,
  and Raw rendering.

## D84. Hover dims siblings via stylesheet; pinning dims the chart

- **Decision:** Tern delivers no hover events to programs (hover
  is the frontend's), so hover highlighting is stylesheet-driven:
  `:has(:hover)` rules in the program sheet dim every other bucket
  row, map tile, and Added-chart bar the instant a category row,
  drilldown item, tile, or bar is hovered (the aggregate small tile
  is exempt), with `Title` tooltips showing what is being checked.
  Chart bars are matched by their title prefix (`Shell · 2.2k`),
  scoped to Added mode via a role on the chart. Clicking also pins
  a category — tile, rail segment, chart bars, and ledger row keep
  their color and the rest mute program-side. Foldable bucket rows
  carry a `›`/`⌄` glyph before the label, and drilldown items sit
  under a `↳` guide with aligned Show-more / View-all-in-Raw
  footers. The ledger buckets are native collapsible bare cards
  (head row = icon, label, meter, tokens, share), so fold/unfold
  animates with Tern's card transition instead of snapping table
  rows in and out. Amends D83.
- **Why:** Rune dims on hover through its framework's hover
  callbacks; Tern keeps hover frontend-side by design, and CSS
  `:has()` is the frontend mechanism for the same effect — instant,
  no program round-trip. The manifest sheet did not reach this
  surface in harness runs, so the rules live in the program sheet
  sent at open, which always applies.
- **Verified:** unit tests (dimming/group logic, ledger tones and
  fold glyphs, drilldown guide rows, hover-rule generation);
  headless Tern — hovering the Shell row fades sibling rows/tiles
  and all 40 non-Shell chart bars to 45% opacity (layout JSON)
  while the 8 Shell bars stay full, and hovering a Shell bar dims
  rows/tiles in return; clicking Shell pins tile, rail, chart
  bars, and ledger row while the rest mute.

## D85. Model picker applies on the first click

- **Decision:** The picker's `select` event applies a model row at
  once (select, then activate). Tern sends `select` for a click and
  `activate` only for a second click on the selected row or a
  double-click, so activate alone made picking take two clicks.
  Keyboard arrows never arrive as `select` (they move via
  `modelMove`), so Enter still applies the effort chosen with
  ←/→; clicking the already-selected row keeps that effort instead
  of resetting it to the model's default.
- **Why:** Picking a model is a one-gesture choice; the two-click
  dance read as sluggish even though each step was the widget's
  documented event split.
- **Verified:** unit test (one `OnSelect` on another model applies
  it and closes; a scope select only filters); headless Tern — one
  click on a non-selected row logged `select` + `close` and
  dismissed the sheet.

## D86. Finished subagents fold into the tray's done card

- **Decision:** Tray cards are individual only while failed or
  running. Every finished agent collapses into one
  `item:"done"` card (ref `done`, `count` = finished total, line =
  latest finished agent), sent last; quiet still folds the tray
  to its dots. `tray.dismiss` on the done card clears the
  finished agents it stands for (per-ref, so a later finish
  forms a fresh done card); dismissing a failed card removes
  just that card.
- **Why:** The tray derived one card per subagent tool in the
  whole transcript, so a long session accumulated dozens of
  finished cards and a new subagent hours later re-unfolded the
  entire history (2 running beside 71 done in the lane). Tern's
  tray protocol already defines the fold: individual live cards,
  one done card with a count, quiet dots at rest.
- **Verified:** unit tests (finished agents fold to one counted
  done card after failed/running; dismissing `done` clears it
  and a later finish re-forms it; dismissing a card ref removes
  only that card).

## D87. Context tiles share one height

- **Decision:** The Context used tile row stretches its wrapped
  lines (`align: stretch`) and every tile carries a 5-line
  minimum height, enough for a two-line label plus the value
  line, so tiles render at one height across rows.
- **Why:** The row aligned start, so a tile whose label wrapped
  (a file bucket) stood taller than its one-line neighbours.
- **Verified:** unit test (map row wraps with stretch alignment;
  every tile's min bounds are 16ch × 5lines).

## D88. Context tiles take their line's tallest height

- **Decision:** Supersedes D87's fixed minimum. Tiles carry no
  height bound; the wrapping stretch row sizes each line to its
  tallest tile (the one whose label wrapped).
- **Why:** The 5-line minimum left empty space under the value
  in every one-line tile, in lines whose tallest tile was
  shorter than the fixed height.
- **Verified:** unit test (stretch row; tile min bounds are
  width-only, no fixed height).

## D89. Aborted steps replay as interrupted replies

- **Decision:** Snapshot replay reads the assistant message's
  stored `error` (`type: "aborted"`, v1 `MessageAbortedError`
  likewise): its text reply is marked interrupted, and an
  aborted step with no text part (empty or reasoning/tool only)
  gains an empty interrupted reply entry. Interrupted replies
  render the `interrupted` prop plus an `Interrupted` status
  line. The live `session.execution.interrupted` event marks
  the streaming reply the same way, and replay merging enriches
  a retained live reply with the replayed interrupted flag.
- **Why:** Killing and restarting the server left no trace in
  the transcript: replay produced no entry at all for an aborted
  step with empty content, and an unmarked partial reply
  otherwise — while OpenCode desktop shows Interrupted.
- **Verified:** unit tests (snapshot aborted with text, empty,
  reasoning-only, and v1 shape; provider errors stay unmarked;
  live interrupted event settles the streaming reply as
  interrupted; replay merge enriches the flag; interrupted
  reply renders the status line).

## D90. Tern 1.0.5: notes, SDK pin, regenerated types

- **Decision:** `DOCS/tern-release-notes.md` gains 1.0.5, 1.0.4
  and 1.0.3 verbatim. The Go SDK pin moves from the Dec 15
  pseudo-version to Dec 20 (`a8267a4291ec`, the current main
  tip): a paste-scan fix in `keys.go` (slow pastes finish
  sooner; cut-off clipboard data no longer blocks input) and a
  reconciler fast path for unchanged subtrees. The 1.0.5
  hang-on-input-close fix is Tern-side (`session.go` is
  unchanged between the pins). `tern.d.luau` is regenerated
  under Tern 1.0.5 (the 1.0.3 luau-lsp rejection is gone).
  The new optional plugin APIs (`cx.git:review`/`annotate`,
  block-scoped commands, the strike style) are not adopted:
  Review Changes delegates to the built-in command, no command
  is block-scoped, and nothing here strikes text. The SDK's
  new `Memo` is likewise not adopted; the frozen-transcript
  cache (D37) already covers the hot path.
- **Why:** The plugin must track the host it runs on: a stale
  SDK pin misses the paste and reconcile fixes, and stale
  types let Luau drift from the 1.0.5 API unchecked.
- **Verified:** `tern plugin types .`, `tern plugin list`
  (ready), `tern plugin reload` exit 0, `luau-lsp analyze`
  clean, `go test ./...` and `go vet ./...` pass on the new
  pin.
  > The `Memo` sentence above is superseded by D92; the rest
  > stands.

## D91. Attachment trays wrap instead of overflowing

- **Decision:** Both attachment containers are wrapping rows
  with the `sm` gap: the composer's staged-paste tray
  (`composerPart="attachments"`) and the sent user bubble's
  tiles, which move out of the message's direct children into
  one wrapping row ahead of the prompt text. Tern's data
  kinds page documents exactly this shape for a composer tray
  (`{gap: "sm", wrap: true}`), and the queue pills (D45)
  already wrap the same way.
- **Why:** The staged row had neither `wrap` nor a gap, so a
  handful of pasted images ran past the composer card's edge
  and overlapped it; sent tiles stacked as direct message
  children, one full-width slot each.
- **Verified:** unit tests (staged row wraps with the `sm`
  gap; a three-image prompt renders one wrapping `sm` row of
  tiles ahead of its text).

## D92. Tern 1.0.3–1.0.5 audit: Memo adopted, the rest needs nothing

- **Decision:** The frozen transcript's nodes are now wrapped
  in the SDK's `tern.Memo` (the Dec 20 pin's reconciler fast
  path): unchanged subtrees are compiled once and reused,
  which is the compile cost D38 measured at 165–530 ms on a
  3100-entry session. Cache invalidation is unchanged — a
  full `touchEntries` rebuilds fresh memos, a tail-only touch
  keeps prefix memos whose entry keys (hence node ids) are
  stable. The remaining 1.0.3–1.0.5 plugin/SDK items need no
  code here, verified one by one: keypad Enter decodes to
  `enter` and F13–F20/Alt+Escape arrive as named keys the
  existing `onKey` consumes (pinned SDK `keys.go`); the
  1.0.4 sound and Dock badge ride the OSC 7501
  `working`/`blocked`/`done`/`error` records already
  reported; the 1.0.5 missed-event fixes are host-side, and
  this plugin subscribes only to `spawn`/`reopen`/`unload`;
  `cx.git:review`/`annotate`, block-scoped commands and the
  strike style are optional APIs with no surface here (`/diff`
  renders session records in the companion; annotating Tern's
  Review pane would need the deferred window↔companion
  bridge).
- **Why:** Memo is the one release change that maps onto
  this codebase's known hot path; adopting it under the
  existing cache invalidation keeps events and ops identical
  while removing per-render recompilation of the transcript.
  The rest are host-side fixes the plugin inherits by running
  on Tern 1.0.5 and the new pin.
- **Verified:** unit tests (incremental transcript ops equal
  a full rebuild across streaming chunks, prefix memo
  identity survives tail appends, approval replies still
  invalidate the cached tool node); `go test ./...` and
  `go vet ./...` pass.

## D93. The mode label never renders empty or squeezed

- **Decision:** `applyCatalog` defaults `Mode` from the
  catalog's mode option whenever it is empty, including when
  session config already landed (a service session record
  may carry no agent, and the catalog can arrive after the
  attach). `modeMenu` additionally falls back to the first
  option's label, so its trigger text is never empty while
  modes are known. The bar stylesheet keeps the mode menu
  and its trigger unshrunk (`flex-shrink: 0`) and lets the
  model button and its label truncate instead
  (`min-width: 0`).
- **Why:** A menu trigger with no text and no icon draws as
  a square `…` button (elements docs), which is what a pane
  showed instead of Build/Plan; at narrow widths the
  shrinkable mode trigger also ellipsized before the long
  model label gave up any room.
- **Verified:** unit tests (catalog defaults the mode with
  session config landed and keeps a session mode; menu
  label falls back to the first option; surface CSS carries
  the mode/model shrink rules).
