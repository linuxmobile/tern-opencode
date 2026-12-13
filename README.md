# tern-opencode

OpenCode, native in [Tern](https://docs.stencil.so/tern/guide/) — aiming
for the same 1:1 treatment Tern gives its built-in agent `omp`.

**Status: v0.1.0 scaffold.** The plugin loads in Tern and its palette
commands open OpenCode chats (stock TUI for now). The native chat surface
(`topencode`, a Go companion speaking the Tern Surface Protocol to
`opencode acp`) lands next. Design: [`DOCS/`](DOCS/).

## Requirements

- [Tern](https://stencil.so/tern) with shell integration active
- [OpenCode](https://opencode.ai/docs/) (`opencode`) signed in

## Install (development)

```sh
git clone <this-repo> tern-opencode
cd tern-opencode
tern plugin link .
tern plugin list   # opencode 0.1.0 ... ready
```

From the command palette, under **OpenCode**:

- **New Chat** — `opencode` in a new tab, in the focused pane's folder
- **Split Chat** — same, split right
- **Resume Last Chat** — `opencode --continue` in a new tab

## Not this plugin

Quota lives in
[tern-quotadeck](https://github.com/FR-HL/tern-quotadeck), project/history
search in [tern-projects](https://github.com/thegeneralist01/tern-projects),
and generic restart-resume for stock panes in
[tern-agent-resume](https://github.com/Justar96/tern-agent-resume). This
plugin owns the native surface, its shim, and resuming its own panes.

## License

MIT
