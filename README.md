# tern-opencode

OpenCode, native in [Tern](https://docs.stencil.so/tern/guide/) — aiming for
the same 1:1 treatment Tern gives its built-in agent `omp`.

![The OpenCode chat in Tern: welcome card, suggestions and the composer](screenshots/chat.png)

Inside Tern, typing `opencode` opens a native chat surface: Tern draws the
transcript, composer, tool cards and diffs itself, while a companion binary
(`topencode`) drives a real `opencode acp` session. Everywhere else,
`opencode` is the stock CLI, untouched.

## What works today

- Streaming replies and thoughts, folded like omp's.
- Tool cards with diffs, detail views and subagent drill-in.
- In-place permission approvals and the question form.
- Model, effort and mode pickers, a context breakdown (with Raw view), a prompt-cache button and sheet.
- `@file` mentions, pasted images and other attachments.
- Resume: the session picker, `/resume`, and per-pane state on reopen.
- Compaction and retry notices, a reconnect pill for a dead ACP process.

![A conversation in the OpenCode chat surface: a tool card with a diff and the reply](screenshots/chat-diff.png)

<p align="center">
  <img src="screenshots/model-picker.png" alt="The model picker with the thinking effort at Max" width="460">
</p>

Still early: distribution (prebuilt binaries) is the next milestone. See
[`DOCS/`](DOCS/) for the design.

## Requirements

- [Tern](https://stencil.so/tern) with shell integration active
- [OpenCode](https://opencode.ai/docs/) (`opencode`) signed in
- Go 1.26+ on `PATH` for the first build (the plugin compiles its companion
  once and caches it in Tern's plugin data)

## Install

```sh
tern plugin install github.com/linuxmobile/tern-opencode
```

For development:

```sh
git clone https://github.com/linuxmobile/tern-opencode
cd tern-opencode
tern plugin link .
tern plugin list   # opencode ... ready
```

The companion builds in the background on first load; the status line
shows **Building topencode…** until it is ready. Outside Tern, or without
Go, `opencode` stays the stock CLI.

## Use

- Type `opencode` in any Tern pane: the native chat opens.
- `opencode --plain`, `TERN_TSP=0 opencode`, or any non-chat subcommand
  (`opencode run`, `opencode auth`, …) stays the stock CLI.
- Palette (group **OpenCode**): **New Chat** (`ctrl+alt+o`), **Split Chat**,
  **Resume Chat…** (`ctrl+alt+r`), **Resume Last Chat**, **Review Changes**
  (Tern's native git review of the focused pane), **Rebuild Companion**.
- The Files pane header carries an **OpenCode Chat** button that opens a
  chat in the folder the pane shows.
- The tab bar's `+` block chooser lists Luau block kinds only, so the
  native surface can't appear there as its own entry — instead the
  chooser's **agent** entry (and the new-agent-block command) opens
  OpenCode: bare `omp` spawns are rewritten to the companion.
  `TOPENCODE_NO_AGENT=1` restores omp there. The binds and Files
  button above remain the direct launchers.
- `topencode --help` shows the surface's own flags.

## How it fits together

- `host.luau` builds the companion on load, keeps a stamp so it builds
  once, and puts an `opencode` shim on the PATH of Tern panes only.
- `window.luau` adds the palette commands, icons and launch entries.
- `cmd/topencode` is the companion: the Tern surface plus the ACP client
  that talks to `opencode acp`.

The companion never reads `auth.json` and never writes your OpenCode
config; sign-in stays OpenCode's own. File access through ACP reverse
requests stays inside the workspace.

## Development

```sh
go test ./...
go vet ./...
tern plugin reload
luau-lsp analyze --platform=standard --definitions=@tern=tern.d.luau host.luau window.luau
```

`tern.d.luau` is generated (`tern plugin types .`) and gitignored.

## Not this plugin

Quota lives in [tern-quotadeck](https://github.com/FR-HL/tern-quotadeck),
project/history search in [tern-projects](https://github.com/thegeneralist01/tern-projects),
and generic restart-resume for stock panes in
[tern-agent-resume](https://github.com/Justar96/tern-agent-resume).

## License

MIT
