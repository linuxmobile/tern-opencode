package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
)

// localCommands are the slash commands the surface handles itself.
var localCommands = []string{
	"help", "usage", "context", "compact", "diff", "export", "copy", "link",
	"clear", "new", "fork", "rename", "undo", "btw", "cd", "open", "mcp", "connect", "login", "feedback", "terminal", "resume", "continue", "model", "effort", "mode", "agent", "reload", "skills", "exit", "quit",
}

// builtinServerCommands are server-defined command templates the
// command endpoint executes but the command list does not report.
var builtinServerCommands = []string{"init", "review", "goal", "automation"}

// commandHelp describes each local command for /help and completion.
var commandHelp = map[string]string{
	"help":     "show this list",
	"usage":    "session, model and context usage",
	"context":  "context window usage",
	"compact":  "summarize older context to free space",
	"diff":     "file changes from this session",
	"export":   "write the transcript to a markdown file (or .json)",
	"copy":     "copy the last reply to the clipboard",
	"link":     "copy a link that reopens this session",
	"clear":    "clear the transcript",
	"new":      "start a new session",
	"fork":     "create a new session from this one and switch to it",
	"rename":   "rename the session (or generate a title)",
	"undo":     "undo the last message",
	"btw":      "ask a one-shot question outside the conversation",
	"cd":       "switch this pane to another directory (fresh session)",
	"open":     "open the session picker (files: @, commands: /)",
	"mcp":      "list MCP servers and their status",
	"connect":  "sign in to OpenCode or connect a provider",
	"login":    "sign in to OpenCode (alias of /connect)",
	"feedback": "report a bug or share an idea on GitHub",
	"terminal": "about running shell commands here",
	"resume":   "pick a session to resume",
	"continue": "resume the latest session here",
	"model":    "show or set the model",
	"effort":   "show or set the effort",
	"mode":     "show or set the mode (build/plan)",
	"agent":    "switch to the next agent (or name one)",
	"reload":   "reload agents, commands, skills and files",
	"skills":   "list the skills available here",
	"exit":     "quit",
	"quit":     "quit",
}

const shellTimeout = 30 * time.Second

// maxShellOutput caps a !shell card, keeping the tail.
const maxShellOutput = 64 << 10

// tailBuffer keeps only the last max bytes written, so a runaway
// command's output never accumulates in memory.
type tailBuffer struct {
	mu        sync.Mutex
	buf       []byte
	max       int
	truncated bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > 2*b.max {
		b.buf = append([]byte{}, b.buf[len(b.buf)-b.max:]...)
		b.truncated = true
	}
	return len(p), nil
}

func (b *tailBuffer) tail() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := string(b.buf)
	if len(s) > b.max {
		s = tailBytes(s, b.max)
		b.truncated = true
	}
	return s, b.truncated
}

// commandHint is one completion candidate for the composer.
type commandHint struct {
	Name   string
	Detail string
}

func isLocalCommand(name string) bool {
	for _, n := range localCommands {
		if n == name {
			return true
		}
	}
	return false
}

// parseCommand reports whether text is a local command, its name and args.
// "!<cmd>" parses as the shell command with cmd as args.
func parseCommand(text string) (name, args string, ok bool) {
	if strings.HasPrefix(text, "!") {
		return "shell", strings.TrimSpace(text[1:]), true
	}
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	rest := text[1:]
	if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
		name, args = rest[:i], strings.TrimSpace(rest[i:])
	} else {
		name = rest
	}
	name = strings.ToLower(name)
	if !isLocalCommand(name) {
		return "", "", false
	}
	return name, args, true
}

// mergeCommandNames folds builtin and catalog command names into
// the known server-command list, deduplicated case-insensitively.
func mergeCommandNames(cmds []catalogCommand) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(name string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "/"))
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		out = append(out, name)
	}
	for _, n := range builtinServerCommands {
		add(n)
	}
	for _, c := range cmds {
		add(c.Name)
	}
	return out
}

// serverCommand reports whether text invokes a known server
// command, with its argument text. Caller holds a.mu.
func (a *App) serverCommand(text string) (name, args string, ok bool) {
	if !a.svcMode || !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	rest := text[1:]
	word := rest
	if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
		word = rest[:i]
		args = strings.TrimSpace(rest[i:])
	}
	if word == "" {
		return "", "", false
	}
	name = strings.ToLower(word)
	for _, known := range a.model.Commands {
		if strings.EqualFold(known, name) {
			return known, args, true
		}
	}
	return "", "", false
}

// commandCompletions lists local commands, then server commands, matching
// the partial slash word in draft.
func commandCompletions(draft string, server []string) []commandHint {
	if !strings.HasPrefix(draft, "/") || strings.ContainsAny(draft, " \t\n") {
		return nil
	}
	prefix := strings.ToLower(draft[1:])
	seen := map[string]bool{}
	var local, remote []commandHint
	for _, name := range localCommands {
		if strings.HasPrefix(name, prefix) {
			local = append(local, commandHint{Name: name, Detail: commandHelp[name]})
			seen[name] = true
		}
	}
	for _, name := range server {
		name = strings.TrimPrefix(name, "/")
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			remote = append(remote, commandHint{Name: name})
			seen[strings.ToLower(name)] = true
		}
	}
	// A bare slash opens the list: the server's commands (custom ones
	// included) come first so they are not buried under the local set.
	if prefix == "" {
		return append(remote, local...)
	}
	return append(local, remote...)
}

func helpText() string {
	var b strings.Builder
	for _, name := range localCommands {
		fmt.Fprintf(&b, "/%-8s %s\n", name, commandHelp[name])
	}
	b.WriteString("!cmd      run a shell command here")
	return b.String()
}

// runLocal executes one local command. It returns tern.ErrStop for /exit.
func (a *App) runLocal(name, args string) error {
	switch name {
	case "exit", "quit":
		a.reportClearResume()
		return tern.ErrStop
	case "help":
		a.commandCard("/help", helpText())
	case "usage":
		a.openUsage("usage")
	case "context":
		a.openUsage("context")
	case "compact":
		a.compactContext()
	case "diff":
		a.showDiff()
	case "export":
		a.exportTranscript(args)
	case "copy":
		a.copyLastReply()
	case "link":
		a.copySessionLink()
	case "clear":
		a.closeToolDetail()
		a.closeUsage()
		a.mu.Lock()
		a.model.Entries = nil
		a.model.touchEntries()
		a.historyActive = false
		a.mu.Unlock()
		a.render()
	case "new":
		a.closeToolDetail()
		a.closeUsage()
		a.setSession("")
		a.mu.Lock()
		a.pendingModel, a.pendingMode, a.pendingEffort = a.model.Model, a.model.Mode, a.model.Effort
		a.sessionConfig = false
		a.model.Entries = nil
		a.model.touchEntries()
		a.historyActive = false
		a.model.Title = ""
		a.model.ContextUsed = 0
		a.model.ContextSize = 0
		a.model.Cost = 0
		a.model.resetCache()
		a.mu.Unlock()
		a.render()
	case "fork":
		a.forkSession()
	case "rename":
		a.renameSession(args)
	case "undo":
		a.undoLastMessage()
	case "btw":
		a.btw(args)
	case "cd":
		a.changeDir(args)
	case "open":
		a.openPicker()
	case "mcp":
		a.showMCP()
	case "connect", "login":
		a.commandCard("/"+name, "Sign-in runs in a terminal. Open a Tern terminal pane and run:\n\n  opencode auth login\n\nThen /reload here to pick up new providers.")
	case "feedback":
		const url = "https://github.com/anomalyco/opencode/issues"
		a.writeClipboard(url)
		a.commandCard("/feedback", "Issues and ideas:\n"+url+"\n\n(link copied to clipboard)")
	case "terminal":
		a.notice("/terminal: Tern owns terminal panes — use !command here for one-off shell commands, or open a terminal pane in Tern")
	case "resume":
		a.openPicker()
	case "continue":
		a.continueLatest()
	case "model":
		if args == "" {
			a.openModelPicker()
		} else {
			a.setConfigArg(name, args)
		}
	case "effort":
		a.setConfigArg(name, args)
	case "mode":
		a.setModeArg(args)
	case "agent":
		if args == "" {
			a.cycleMode()
		} else {
			a.setModeArg(args)
		}
	case "reload":
		a.reloadConfig()
	case "skills":
		a.showSkills()
	case "shell":
		a.runShell(args)
	}
	return nil
}

// showSkills lists the skills discoverable in this workspace.
func (a *App) showSkills() {
	a.mu.Lock()
	skills := append([]skillEntry{}, a.model.Skills...)
	a.mu.Unlock()
	if len(skills) == 0 {
		a.notice("No skills found in this workspace.")
		return
	}
	var b strings.Builder
	for _, sk := range skills {
		fmt.Fprintf(&b, "/%s  %s\n", sk.ID, sk.Desc)
	}
	a.commandCard("/skills", strings.TrimRight(b.String(), "\n"))
}

func (a *App) commandCard(title, text string) {
	a.mu.Lock()
	a.model.AddCommand(title, text)
	a.mu.Unlock()
	a.render()
}

// usageText renders the session state lines for /usage and /context.
func (a *App) usageText(full bool) string {
	a.mu.Lock()
	m := a.model
	a.mu.Unlock()
	var b strings.Builder
	line := func(k, v string) {
		if v == "" {
			v = "—"
		}
		fmt.Fprintf(&b, "%-10s %s\n", k, v)
	}
	if full {
		line("session", a.getSession())
		line("title", m.Title)
		line("cwd", a.cwd)
	}
	line("model", m.Model)
	line("mode", m.Mode)
	line("effort", m.Effort)
	ctx := "unknown yet"
	if m.ContextSize > 0 {
		ctx = fmt.Sprintf("%d%% · %s of %s", m.ContextUsed*100/m.ContextSize, shortTokens(int64(m.ContextUsed)), shortTokens(int64(m.ContextSize)))
	}
	line("context", ctx)
	if full {
		cost := "—"
		if m.Cost > 0 {
			cost = fmt.Sprintf("$%.4f", m.Cost)
		}
		line("cost", cost)
		if m.LastAtMs > 0 || m.CacheRead > 0 || m.CacheWrite > 0 {
			line("cache", fmt.Sprintf("%s hit · read %s · write %s",
				pctText(m.sessionHitPct()), shortTokens(m.CacheRead), shortTokens(m.CacheWrite)))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// createdDiff renders an added-lines diff for a file a write tool
// created, from the content the tool itself sent, or "" when not
// applicable.
func (a *App) createdDiff(t *Tool) string {
	if t.Diff != "" || t.DiffPath == "" || t.InputContent == "" || !strings.Contains(t.Output, "Created file") {
		return ""
	}
	return buildUnifiedDiff("", t.InputContent)
}

// showDiff adds a card with every tool diff of the session.
func (a *App) showDiff() {
	a.mu.Lock()
	var diffs []entryDiff
	for _, e := range a.model.Entries {
		if e.Kind != EntryTool || e.Tool == nil {
			continue
		}
		if e.Tool.Diff != "" {
			diffs = append(diffs, entryDiff{Path: e.Tool.DiffPath, Text: e.Tool.Diff})
		} else if text := a.createdDiff(e.Tool); text != "" {
			diffs = append(diffs, entryDiff{Path: e.Tool.DiffPath, Text: text})
		}
	}
	if len(diffs) == 0 {
		a.mu.Unlock()
		a.notice("No file changes in this session yet.")
		return
	}
	a.model.touchEntries()
	a.model.Entries = append(a.model.Entries, Entry{Kind: EntryCommand, Title: "Session changes", Diffs: diffs})
	a.mu.Unlock()
	a.render()
}

// exportTranscript writes the transcript as markdown inside the
// workspace, or as JSON when the target ends in .json (or is "json").
func (a *App) exportTranscript(args string) {
	fields := strings.Fields(args)
	name := "opencode-export.md"
	if len(fields) > 0 {
		name = fields[0]
	}
	jsonOut := name == "json" || strings.HasSuffix(strings.ToLower(name), ".json")
	if name == "json" {
		name = "opencode-export.json"
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.cwd, path)
	}
	path = resolvePath(path)
	if !withinDir(resolvePath(a.cwd), path) {
		a.notice("/export path must stay inside the workspace: " + name)
		return
	}
	if jsonOut {
		a.exportJSON(path)
		return
	}
	a.mu.Lock()
	content := a.exportMarkdownLocked()
	a.mu.Unlock()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		a.notice("/export failed: " + err.Error())
		return
	}
	a.commandCard("/export", "wrote "+path)
}

// withinDir reports whether path is inside root (or root itself).
func withinDir(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// exportJSON writes the session messages as JSON to path.
func (a *App) exportJSON(path string) {
	sid := a.getSession()
	if sid == "" || !a.svcMode || a.svc == nil {
		a.notice("/export json needs an active service session")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		msgs, err := a.svc.Messages(ctx, sid)
		if err != nil {
			a.notice("/export failed: " + err.Error())
			return
		}
		data, err := json.MarshalIndent(msgs, "", "  ")
		if err != nil {
			a.notice("/export failed: " + err.Error())
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			a.notice("/export failed: " + err.Error())
			return
		}
		a.commandCard("/export", "wrote "+path)
	}()
}

// exportMarkdownLocked renders the transcript as markdown. Caller holds mu.
func (a *App) exportMarkdownLocked() string {
	var b strings.Builder
	title := a.model.Title
	if title == "" {
		title = "OpenCode session"
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	for _, e := range a.model.Entries {
		switch e.Kind {
		case EntryUser:
			fmt.Fprintf(&b, "## You\n\n%s\n\n", e.Text)
		case EntryReply:
			fmt.Fprintf(&b, "%s\n\n", stripBackgroundWait(e.Text, false))
		case EntryThought:
			fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(e.Text, "\n", "\n> "))
		case EntryTool:
			t := e.Tool
			head := t.Title
			if head == "" {
				head = t.Name
			}
			fmt.Fprintf(&b, "### %s\n\n", head)
			if t.Diff != "" {
				fmt.Fprintf(&b, "```diff\n%s\n```\n\n", t.Diff)
			}
			if t.Output != "" {
				fmt.Fprintf(&b, "```\n%s\n```\n\n", t.Output)
			}
		case EntryPlan:
			for _, it := range e.Plan {
				box := "[ ]"
				switch it.Status {
				case "completed":
					box = "[x]"
				case "in_progress":
					box = "[~]"
				}
				fmt.Fprintf(&b, "- %s %s\n", box, it.Text)
			}
			b.WriteString("\n")
		case EntryNotice:
			fmt.Fprintf(&b, "%s\n\n", e.Text)
		case EntryCommand:
			fmt.Fprintf(&b, "### %s\n\n", e.Title)
			for _, d := range e.Diffs {
				fmt.Fprintf(&b, "```diff\n%s\n```\n\n", d.Text)
			}
			if e.Text != "" {
				fmt.Fprintf(&b, "```\n%s\n```\n\n", e.Text)
			}
		}
	}
	return b.String()
}

// sessionLink builds the topencode:// link that reopens a session.
func sessionLink(id, cwd string) string {
	return "topencode://session/" + id + "?cwd=" + url.QueryEscape(cwd)
}

// writeClipboard puts text on the clipboard via OSC 52.
func (a *App) writeClipboard(text string) {
	a.writerMu.Lock()
	fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	a.writerMu.Unlock()
}

// copySessionLink copies a reopen link for the current session.
func (a *App) copySessionLink() {
	sid := a.getSession()
	if sid == "" {
		a.notice("/link: no session yet — send a message first")
		return
	}
	link := sessionLink(sid, a.cwd)
	a.writeClipboard(link)
	a.commandCard("/link", link)
}

// copyLastReply puts the last assistant reply on the clipboard via OSC 52.
func (a *App) copyLastReply() {
	a.mu.Lock()
	text := ""
	for i := len(a.model.Entries) - 1; i >= 0; i-- {
		if a.model.Entries[i].Kind == EntryReply && a.model.Entries[i].Text != "" {
			text = stripBackgroundWait(a.model.Entries[i].Text, false)
			break
		}
	}
	a.mu.Unlock()
	if text == "" {
		a.notice("nothing to copy yet")
		return
	}
	if len(text) > 256<<10 {
		a.notice("/copy: reply too large to copy")
		return
	}
	a.writeClipboard(text)
	a.commandCard("/copy", fmt.Sprintf("copied last reply (%d chars)", len([]rune(text))))
}

// compactContext queues a compaction of the current session.
func (a *App) compactContext() {
	sid := a.getSession()
	if sid == "" {
		a.notice("/compact: no session yet — send a message first")
		return
	}
	if a.svcMode && a.svc != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := a.svc.Compact(ctx, sid); err != nil {
				a.notice("/compact failed: " + err.Error())
			}
		}()
		return
	}
	a.mu.Lock()
	if a.prompting {
		a.mu.Unlock()
		a.notice("/compact: wait for the current turn to finish")
		return
	}
	a.model.Working = true
	a.prompting = true
	a.mu.Unlock()
	a.reportComputed()
	a.render()
	go a.runPrompt([]acp.Block{acp.TextBlock("/compact")})
}

// reloadConfig re-fetches the catalog and workspace file list.
func (a *App) reloadConfig() {
	a.mu.Lock()
	a.catalogDone = false
	a.mu.Unlock()
	go a.loadCatalog()
	go a.loadFiles()
	a.notice("Reloading agents, commands, skills and files…")
}

// forkSession forks the current session and switches to the fork.
func (a *App) forkSession() {
	sid := a.getSession()
	if sid == "" {
		a.notice("/fork: no session yet — send a message first")
		return
	}
	if a.isPrompting() {
		a.notice("/fork: wait for the current turn to finish")
		return
	}
	if !a.svcMode || a.svc == nil {
		a.notice("/fork: unavailable without the service")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sess, err := a.svc.ForkSession(ctx, sid, "")
		if err != nil {
			a.notice("/fork failed: " + err.Error())
			return
		}
		a.loadSessionByID(sess.ID)
		a.notice("Forked session " + sess.ID)
	}()
}

// renameSession sets the session title, generating one when
// no title argument is given.
func (a *App) renameSession(args string) {
	sid := a.getSession()
	if sid == "" {
		a.notice("/rename: no session yet — send a message first")
		return
	}
	if !a.svcMode || a.svc == nil {
		a.notice("/rename: unavailable without the service")
		return
	}
	apply := func(title string) {
		a.mu.Lock()
		a.model.Title = title
		a.mu.Unlock()
		a.savePaneState()
		a.render()
		a.notice("Session renamed to " + title)
	}
	title := strings.TrimSpace(args)
	if title != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := a.svc.RenameSession(ctx, sid, title); err != nil {
				a.notice("/rename failed: " + err.Error())
				return
			}
			apply(title)
		}()
		return
	}
	excerpt := a.transcriptExcerpt(4000)
	if excerpt == "" {
		a.notice("/rename: nothing to generate a title from yet")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		prompt := "Give this conversation a short title (at most six words, no quotes, no trailing period):\n\n" + excerpt
		text, err := a.svc.GenerateText(ctx, sid, prompt)
		if err != nil {
			a.notice("/rename failed: " + err.Error())
			return
		}
		title := cleanGeneratedTitle(text)
		if title == "" {
			a.notice("/rename: could not generate a title")
			return
		}
		if err := a.svc.RenameSession(ctx, sid, title); err != nil {
			a.notice("/rename failed: " + err.Error())
			return
		}
		apply(title)
	}()
}

// undoLastMessage reverts the session to before its last user message.
func (a *App) undoLastMessage() {
	sid := a.getSession()
	if sid == "" {
		a.notice("/undo: no session yet — send a message first")
		return
	}
	if a.isPrompting() {
		a.notice("/undo: wait for the current turn to finish")
		return
	}
	if !a.svcMode || a.svc == nil {
		a.notice("/undo: unavailable without the service")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		msgs, err := a.svc.Messages(ctx, sid)
		if err != nil {
			a.notice("/undo failed: " + err.Error())
			return
		}
		lastUser := ""
		for _, m := range msgs {
			if m.Type == "user" {
				lastUser = m.ID
			}
		}
		if lastUser == "" {
			a.notice("/undo: nothing to undo yet")
			return
		}
		if err := a.svc.RevertStage(ctx, sid, lastUser); err != nil {
			a.notice("/undo failed: " + err.Error())
			return
		}
		if err := a.svc.RevertCommit(ctx, sid); err != nil {
			a.notice("/undo failed: " + err.Error())
			return
		}
		a.loadSessionByID(sid)
		a.notice("Undid the last message.")
	}()
}

// btw answers a one-shot question without adding it to the conversation.
func (a *App) btw(args string) {
	question := strings.TrimSpace(args)
	if question == "" {
		a.notice("/btw needs a question, e.g. /btw what changed?")
		return
	}
	sid := a.getSession()
	if sid == "" {
		a.notice("/btw: no session yet — send a message first")
		return
	}
	if !a.svcMode || a.svc == nil {
		a.notice("/btw: unavailable without the service")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		text, err := a.svc.GenerateText(ctx, sid, question)
		if err != nil {
			a.notice("/btw failed: " + err.Error())
			return
		}
		a.commandCard("/btw", truncateRunes(strings.TrimSpace(text), 8000))
	}()
}

// transcriptExcerpt joins user and reply texts, capped at max runes.
func (a *App) transcriptExcerpt(max int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var b strings.Builder
	for _, e := range a.model.Entries {
		if e.Kind != EntryUser && e.Kind != EntryReply {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		if e.Kind == EntryReply {
			b.WriteString(stripBackgroundWait(e.Text, false))
		} else {
			b.WriteString(e.Text)
		}
		if len([]rune(b.String())) >= max {
			break
		}
	}
	return truncateRunes(b.String(), max)
}

// cleanGeneratedTitle normalizes a generated title to one line.
func cleanGeneratedTitle(text string) string {
	line := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	line = strings.Trim(line, " \t\"'`")
	line = strings.TrimSuffix(line, ".")
	return truncateRunes(line, 80)
}

// changeDir switches the pane to another directory with a fresh session.
func (a *App) changeDir(args string) {
	target := strings.TrimSpace(args)
	if target == "" {
		a.commandCard("/cd", "current directory: "+a.cwd)
		return
	}
	if a.isPrompting() {
		a.notice("/cd: wait for the current turn to finish")
		return
	}
	path := target
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.cwd, path)
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		a.notice("/cd: not a directory: " + target)
		return
	}
	a.mu.Lock()
	same := a.cwd == path
	a.mu.Unlock()
	if same {
		a.notice("/cd: already in " + path)
		return
	}
	a.closeToolDetail()
	a.setSession("")
	a.mu.Lock()
	a.cwd = path
	a.model.Dir = path
	a.pendingModel, a.pendingMode, a.pendingEffort = a.model.Model, a.model.Mode, a.model.Effort
	a.sessionConfig = false
	a.model.Entries = nil
	a.model.touchEntries()
	a.model.Title = ""
	a.model.ContextUsed = 0
	a.model.ContextSize = 0
	a.model.Cost = 0
	a.model.resetCache()
	a.model.Skills = nil
	a.model.Shells = nil
	a.model.ShellOrder = nil
	a.shellsOpen, a.shellsActive, a.shellDetail = false, "", ""
	a.shellFollow++
	a.catalogDone = false
	a.historyActive = false
	a.historyIdx = 0
	a.mu.Unlock()
	a.reportCwd()
	go a.loadCatalog()
	go a.loadFiles()
	go a.refreshShells()
	a.render()
	a.notice("Switched to " + path + " — fresh session there; the old one stays resumable via /resume.")
}

// showMCP lists configured MCP servers and their live status.
func (a *App) showMCP() {
	if !a.svcMode || a.svc == nil {
		a.notice("/mcp: unavailable without the service")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		servers, err := a.svc.ListMCP(ctx, a.cwd)
		if err != nil {
			a.notice("/mcp failed: " + err.Error())
			return
		}
		if len(servers) == 0 {
			a.commandCard("/mcp", "No MCP servers configured.")
			return
		}
		var b strings.Builder
		for _, s := range servers {
			line := s.Name + " — " + s.Status.Status
			if s.Status.Error != "" {
				line += " (" + s.Status.Error + ")"
			}
			b.WriteString(line + "\n")
		}
		a.commandCard("/mcp", strings.TrimRight(b.String(), "\n"))
	}()
}

// setConfigArg shows the current value or sets it when args are given.
func (a *App) setConfigArg(name, args string) {
	a.mu.Lock()
	current := a.model.Model
	if name == "effort" {
		current = a.model.Effort
	}
	a.mu.Unlock()
	if args == "" {
		a.commandCard("/"+name, "current "+name+": "+current)
		return
	}
	if a.getSession() == "" {
		if name == "model" {
			a.recordRecent(args)
		}
		a.mu.Lock()
		if name == "model" {
			a.pendingModel = args
			a.model.Model = args
			a.rebuildEffortLocked()
			a.pendingEffort = ""
			a.refreshContextSizeLocked()
		} else {
			a.pendingEffort = args
			a.model.Effort = args
		}
		a.mu.Unlock()
		a.render()
		return
	}
	sid := a.getSession()
	if a.svcMode && sid != "" {
		a.mu.Lock()
		curModel := a.model.Model
		a.mu.Unlock()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ref := a.modelRefFor(args, "")
			if name == "effort" {
				ref = a.modelRefFor(curModel, args)
			}
			if err := a.svc.SetModel(ctx, sid, ref); err != nil {
				a.notice("/" + name + " failed: " + err.Error())
				return
			}
			if name == "model" {
				a.recordRecent(args)
			}
			a.mu.Lock()
			if name == "model" {
				a.model.Model = args
				if ref.Variant != "" {
					a.model.Effort = ref.Variant
				}
				a.refreshContextSizeLocked()
			} else {
				a.model.Effort = args
			}
			a.mu.Unlock()
			a.render()
			a.notice(name + " set to " + args)
		}()
		return
	}
	client := a.getClient()
	if client == nil || sid == "" {
		a.notice("/" + name + ": no session yet — send a message first")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.SetConfigOption(ctx, sid, name, args); err != nil {
			a.notice("/" + name + " failed: " + err.Error())
			return
		}
		if name == "model" {
			a.recordRecent(args)
		}
		a.mu.Lock()
		if name == "model" {
			a.model.Model = args
			a.refreshContextSizeLocked()
		} else {
			a.model.Effort = args
		}
		a.mu.Unlock()
		a.render()
		a.notice(name + " set to " + args)
	}()
}

// setModeArg shows the current mode or sets it when args are given.
func (a *App) setModeArg(args string) {
	a.mu.Lock()
	current := a.model.Mode
	a.mu.Unlock()
	if args == "" {
		a.commandCard("/mode", "current mode: "+current)
		return
	}
	if a.getSession() == "" {
		a.mu.Lock()
		a.pendingMode = args
		a.model.Mode = args
		a.mu.Unlock()
		a.render()
		return
	}
	if a.svcMode {
		sid := a.getSession()
		if sid == "" {
			a.notice("/mode: no session yet — send a message first")
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := a.svc.SetAgent(ctx, sid, args); err != nil {
				a.notice("/mode failed: " + err.Error())
				return
			}
			a.mu.Lock()
			a.model.Mode = args
			a.mu.Unlock()
			a.render()
			a.notice("mode set to " + args)
		}()
		return
	}
	client := a.getClient()
	sid := a.getSession()
	if client == nil || sid == "" {
		a.notice("/mode: no session yet — send a message first")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := client.SetMode(ctx, sid, args); err != nil {
			a.notice("/mode failed: " + err.Error())
			return
		}
		a.mu.Lock()
		a.model.Mode = args
		a.mu.Unlock()
		a.render()
		a.notice("mode set to " + args)
	}()
}

// runShell runs a local ! command in the workspace and fills its card.
func (a *App) runShell(cmdline string) {
	if cmdline == "" {
		a.notice("! needs a command, e.g. !ls")
		return
	}
	a.mu.Lock()
	cwd := a.cwd
	a.shellSeq++
	id := fmt.Sprintf("shell-%d", a.shellSeq)
	a.model.touchEntries()
	a.model.Entries = append(a.model.Entries, Entry{Kind: EntryCommand, ID: id, Title: "$ " + cmdline, Text: "running…"})
	a.mu.Unlock()
	a.render()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cmdline)
		shellProcessGroup(cmd)
		cmd.WaitDelay = 5 * time.Second
		cmd.Dir = cwd
		out := &tailBuffer{max: maxShellOutput}
		cmd.Stdout = out
		cmd.Stderr = out
		err := cmd.Run()
		text, truncated := out.tail()
		if truncated {
			text = "[… earlier output omitted]\n" + text
		}
		if text == "" {
			text = "(no output)"
		}
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				text += "\n[timed out]"
			} else {
				text += "\n[" + err.Error() + "]"
			}
		}
		a.mu.Lock()
		for i := range a.model.Entries {
			if a.model.Entries[i].Kind == EntryCommand && a.model.Entries[i].ID == id {
				a.model.Entries[i].Text = text
				a.model.touchEntries()
				break
			}
		}
		a.mu.Unlock()
		a.render()
	}()
}

// pickCommand puts a completed command word into the composer.
func (a *App) pickCommand(name string) {
	a.mu.Lock()
	a.plusOpen = false
	a.pushUndoLocked()
	a.model.SetDraft("/" + strings.TrimPrefix(name, "/") + " ")
	a.mu.Unlock()
	a.render()
}
