package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	server "github.com/linuxmobile/tern-opencode/internal/server"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// shellOutputCap bounds the output kept per shell for display.
const shellOutputCap = 128 << 10

// shellEntry is one shell command the surface tracks: running, exited,
// or retained after exit so its output stays readable.
type shellEntry struct {
	ID          string
	Command     string
	CWD         string
	Status      string
	Exit        float64
	HasExit     bool
	Signal      string
	PID         int
	File        string
	SessionID   string
	CallID      string
	StartedMs   int64
	CompletedMs int64
	Output      string
	Cursor      int
	Size        int
	Truncated   bool
	OutputGone  bool
}

// shellFromInfo converts one service shell record.
func shellFromInfo(info server.ShellInfo) *shellEntry {
	sh := &shellEntry{ID: info.ID}
	sh.applyInfo(info)
	return sh
}

// applyInfo folds a service record into the entry, keeping locally
// accumulated output when the record carries none.
func (sh *shellEntry) applyInfo(info server.ShellInfo) {
	if info.Command != "" {
		sh.Command = info.Command
	}
	if info.CWD != "" {
		sh.CWD = info.CWD
	}
	if info.Status != "" {
		sh.Status = info.Status
	}
	if info.File != "" && sh.File == "" {
		sh.File = info.File
	}
	if info.PID > 0 {
		sh.PID = info.PID
	}
	if info.Time.Started > 0 && sh.StartedMs == 0 {
		sh.StartedMs = info.Time.Started
	}
	if info.Time.Completed > 0 {
		sh.CompletedMs = info.Time.Completed
	}
	if sid := info.SessionID(); sid != "" {
		sh.SessionID = sid
	}
	if cid := info.CallID(); cid != "" {
		sh.CallID = cid
	}
	if info.Signal != "" {
		sh.Signal = info.Signal
	}
	if sh.Status != "" && sh.Status != "running" {
		sh.Exit = info.Exit
		sh.HasExit = sh.Status == "exited" && info.Signal == ""
		if sh.CompletedMs == 0 {
			sh.CompletedMs = time.Now().UnixMilli()
		}
	}
}

// running reports whether the shell still runs.
func (sh *shellEntry) running() bool { return sh.Status == "running" || sh.Status == "" }

// durationMs is how long the shell ran, or has been running.
func (sh *shellEntry) durationMs() int64 {
	if sh.StartedMs == 0 {
		return 0
	}
	end := sh.CompletedMs
	if end == 0 {
		if !sh.running() {
			return 0
		}
		end = time.Now().UnixMilli()
	}
	return max(0, end-sh.StartedMs)
}

// shellByID finds one tracked shell. Caller holds mu.
func (m *Model) shellByID(id string) *shellEntry {
	if m.Shells == nil {
		return nil
	}
	return m.Shells[id]
}

// referencesShell reports whether any tool entry points at id.
func (m *Model) referencesShell(id string) bool {
	for i := range m.Entries {
		e := &m.Entries[i]
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ShellID == id {
			return true
		}
	}
	return false
}

// putShell adds or merges one shell, returning the stored entry.
func (m *Model) putShell(sh *shellEntry) *shellEntry {
	if sh == nil || sh.ID == "" {
		return nil
	}
	if m.Shells == nil {
		m.Shells = map[string]*shellEntry{}
	}
	if cur := m.Shells[sh.ID]; cur != nil {
		cur.merge(sh)
		return cur
	}
	m.Shells[sh.ID] = sh
	m.ShellOrder = append(m.ShellOrder, sh.ID)
	return sh
}

// merge fills empty fields from a newer record, never dropping
// output or timing the entry already has.
func (sh *shellEntry) merge(other *shellEntry) {
	if other.Command != "" {
		sh.Command = other.Command
	}
	if other.CWD != "" {
		sh.CWD = other.CWD
	}
	if other.Status != "" {
		sh.Status = other.Status
	}
	if other.PID > 0 {
		sh.PID = other.PID
	}
	if other.File != "" {
		sh.File = other.File
	}
	if other.SessionID != "" {
		sh.SessionID = other.SessionID
	}
	if other.CallID != "" {
		sh.CallID = other.CallID
	}
	if other.StartedMs > 0 && sh.StartedMs == 0 {
		sh.StartedMs = other.StartedMs
	}
	if other.CompletedMs > 0 {
		sh.CompletedMs = other.CompletedMs
	}
	if other.Signal != "" {
		sh.Signal = other.Signal
	}
	if sh.Status != "exited" || sh.Signal != "" {
		sh.HasExit = false
	} else if other.HasExit {
		sh.Exit, sh.HasExit = other.Exit, true
	}
	if other.OutputGone {
		sh.OutputGone = true
	}
}

// dropShell forgets one shell. Caller holds mu.
func (m *Model) dropShell(id string) {
	delete(m.Shells, id)
	for i, sid := range m.ShellOrder {
		if sid == id {
			m.ShellOrder = append(m.ShellOrder[:i], m.ShellOrder[i+1:]...)
			break
		}
	}
}

// runningShells lists the shells still running, in start order.
func (m *Model) runningShells() []*shellEntry {
	out := make([]*shellEntry, 0, len(m.ShellOrder))
	for _, id := range m.ShellOrder {
		if sh := m.Shells[id]; sh != nil && sh.running() {
			out = append(out, sh)
		}
	}
	return out
}

// pruneShells caps retained shells, dropping settled ones first and
// never the shell an open view keeps.
func (m *Model) pruneShells(keep string) {
	const retained = 24
	for len(m.ShellOrder) > retained {
		dropped := false
		for _, id := range m.ShellOrder {
			if id == keep || m.referencesShell(id) {
				continue
			}
			if sh := m.Shells[id]; sh != nil && !sh.running() {
				m.dropShell(id)
				dropped = true
				break
			}
		}
		if !dropped {
			return
		}
	}
}

// sameOrUnder reports whether p is root or below it.
func sameOrUnder(root, p string) bool {
	if root == "" || p == "" {
		return false
	}
	root, p = filepath.Clean(root), filepath.Clean(p)
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}

// shellEventType reports whether typ belongs to the shell lifecycle.
func shellEventType(typ string) bool {
	switch typ {
	case "shell.created", "shell.exited", "shell.deleted", "session.shell.started", "session.shell.ended":
		return true
	}
	return false
}

// shellOwnedLocked reports whether a shell record belongs to this pane:
// a tool here references it, its session is this pane's session, or the
// record carries no session to judge by. Caller holds mu.
func (a *App) shellOwnedLocked(id, sessionID string) bool {
	if id != "" && a.model.referencesShell(id) {
		return true
	}
	if sessionID == "" {
		return true
	}
	cur := a.getSession()
	return cur == "" || sessionID == cur
}

// settleShellMenuLocked keeps the shells menu honest as shells come and
// go: closed when none run, one row active otherwise.
func (a *App) settleShellMenuLocked() {
	if !a.shellsOpen {
		return
	}
	running := a.model.runningShells()
	if len(running) == 0 {
		a.shellsOpen = false
		a.shellsActive = ""
		return
	}
	for _, sh := range running {
		if sh.ID == a.shellsActive {
			return
		}
	}
	a.shellsActive = running[0].ID
}

// applyShellEvent folds one shell event into the tracked shells.
func (a *App) applyShellEvent(ev server.Event) {
	changed := false
	switch ev.Type {
	case "shell.created":
		var d struct {
			Info server.ShellInfo `json:"info"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.Info.ID == "" {
			return
		}
		a.mu.Lock()
		if sameOrUnder(a.cwd, d.Info.CWD) && a.shellOwnedLocked(d.Info.ID, d.Info.SessionID()) {
			sh := a.model.putShell(shellFromInfo(d.Info))
			sh.applyInfo(d.Info)
			a.model.pruneShells(a.shellDetail)
			a.settleShellMenuLocked()
			changed = true
		}
		a.mu.Unlock()
	case "shell.exited":
		var d struct {
			ID     string  `json:"id"`
			Exit   float64 `json:"exit"`
			Status string  `json:"status"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.ID == "" {
			return
		}
		tracked := false
		a.mu.Lock()
		if sh := a.model.shellByID(d.ID); sh != nil {
			if d.Status != "" {
				sh.Status = d.Status
			} else {
				sh.Status = "exited"
			}
			sh.Exit = d.Exit
			sh.HasExit = sh.Status == "exited" && sh.Signal == ""
			if sh.CompletedMs == 0 {
				sh.CompletedMs = time.Now().UnixMilli()
			}
			tracked = true
		}
		if a.settleShellToolsLocked(d.ID) {
			changed = true
		}
		a.settleShellMenuLocked()
		a.mu.Unlock()
		if tracked {
			changed = true
			go a.captureShellOutput(d.ID)
		}
	case "shell.deleted":
		var d struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.ID == "" {
			return
		}
		a.mu.Lock()
		if sh := a.model.shellByID(d.ID); sh != nil {
			if d.ID == a.shellDetail || a.model.referencesShell(d.ID) {
				sh.OutputGone = true
			} else {
				a.model.dropShell(d.ID)
			}
			changed = true
		}
		a.settleShellMenuLocked()
		a.mu.Unlock()
	case "session.shell.started":
		var d struct {
			SessionID string           `json:"sessionID"`
			Shell     server.ShellInfo `json:"shell"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.Shell.ID == "" {
			return
		}
		a.mu.Lock()
		if a.shellOwnedLocked(d.Shell.ID, d.SessionID) && (a.model.shellByID(d.Shell.ID) != nil || sameOrUnder(a.cwd, d.Shell.CWD)) {
			sh := a.model.putShell(shellFromInfo(d.Shell))
			sh.applyInfo(d.Shell)
			if d.SessionID != "" {
				sh.SessionID = d.SessionID
			}
			a.model.pruneShells(a.shellDetail)
			a.settleShellMenuLocked()
			changed = true
		}
		a.mu.Unlock()
	case "session.shell.ended":
		var d struct {
			SessionID string             `json:"sessionID"`
			Shell     server.ShellInfo   `json:"shell"`
			Output    server.ShellOutput `json:"output"`
		}
		if json.Unmarshal(ev.Data, &d) != nil || d.Shell.ID == "" {
			return
		}
		a.mu.Lock()
		if a.shellOwnedLocked(d.Shell.ID, d.SessionID) && (a.model.shellByID(d.Shell.ID) != nil || sameOrUnder(a.cwd, d.Shell.CWD)) {
			sh := a.model.putShell(shellFromInfo(d.Shell))
			sh.applyInfo(d.Shell)
			if d.SessionID != "" {
				sh.SessionID = d.SessionID
			}
			a.applyFinalShellOutputLocked(sh, d.Output)
			a.settleShellToolsLocked(d.Shell.ID)
			a.model.pruneShells(a.shellDetail)
			a.settleShellMenuLocked()
			changed = true
		}
		a.mu.Unlock()
	}
	if changed {
		a.render()
	}
}

// applyShellPageLocked appends one page to a shell's output.
func (a *App) applyShellPageLocked(sh *shellEntry, page server.ShellOutput) {
	if sh == nil {
		return
	}
	if page.Cursor > sh.Cursor {
		sh.Output = tailBytes(sh.Output+page.Output, shellOutputCap)
		sh.Cursor = page.Cursor
	}
	sh.Size = max(sh.Size, page.Size)
	sh.Truncated = page.Truncated || sh.Size > len(sh.Output)
}

// applyFinalShellOutputLocked folds a final output page, preferring
// whichever side holds more text.
func (a *App) applyFinalShellOutputLocked(sh *shellEntry, page server.ShellOutput) {
	if sh == nil || (page.Output == "" && page.Cursor == 0) {
		return
	}
	if page.Cursor > sh.Cursor {
		sh.Output = tailBytes(sh.Output+page.Output, shellOutputCap)
	} else if len(page.Output) > len(sh.Output) {
		sh.Output = tailBytes(page.Output, shellOutputCap)
	}
	sh.Cursor = max(sh.Cursor, page.Cursor)
	sh.Size = max(sh.Size, page.Size)
	sh.Truncated = page.Truncated || sh.Size > len(sh.Output)
}

// shellGone reports whether a shell output fetch failed because the
// shell was removed.
func shellGone(err error) bool {
	return err != nil && strings.Contains(err.Error(), "status 404")
}

// captureShellOutput drains the retained output of a shell once,
// so it survives the shell's deletion.
func (a *App) captureShellOutput(id string) {
	a.mu.Lock()
	svc := a.svc
	dir := a.cwd
	sh := a.model.shellByID(id)
	cursor := 0
	if sh != nil {
		cursor = sh.Cursor
	}
	a.mu.Unlock()
	if svc == nil {
		return
	}
	for page := 0; page < 4; page++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		out, err := svc.ShellOutput(ctx, id, dir, cursor, 0)
		cancel()
		if err != nil {
			if shellGone(err) {
				a.mu.Lock()
				if sh := a.model.shellByID(id); sh != nil {
					sh.OutputGone = true
				}
				a.mu.Unlock()
				a.render()
			}
			return
		}
		a.mu.Lock()
		if sh := a.model.shellByID(id); sh != nil {
			a.applyShellPageLocked(sh, out)
		}
		a.mu.Unlock()
		cursor = out.Cursor
		if !out.Truncated || out.Output == "" {
			break
		}
	}
	a.render()
}

// noteShellTool registers the shell a backgrounded tool launched.
func (a *App) noteShellToolLocked(t *Tool) {
	a.model.noteShellTool(t)
}

// noteShellTool registers the shell a tool launched from a snapshot.
func (m *Model) noteShellTool(t *Tool) {
	if t == nil || t.ShellID == "" {
		return
	}
	status := "exited"
	if t.ShellRunning {
		status = "running"
	}
	sh := m.shellByID(t.ShellID)
	if sh == nil {
		sh = m.putShell(&shellEntry{
			ID:        t.ShellID,
			Command:   t.Target,
			Status:    status,
			PID:       t.ShellPID,
			StartedMs: t.StartedMs,
		})
	}
	if sh.Command == "" {
		sh.Command = t.Target
	}
	if sh.PID == 0 {
		sh.PID = t.ShellPID
	}
}

// mergeShells folds another model's shell records in without dropping
// output or timing already held.
func (m *Model) mergeShells(other *Model) {
	if other == nil {
		return
	}
	for _, id := range other.ShellOrder {
		if sh := other.Shells[id]; sh != nil {
			m.putShell(sh)
		}
	}
}

// settleShellToolsLocked clears the running flag of tools whose shell
// exited.
func (a *App) settleShellToolsLocked(id string) bool {
	settled := false
	for i := range a.model.Entries {
		e := &a.model.Entries[i]
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ShellID == id && e.Tool.ShellRunning {
			e.Tool.ShellRunning = false
			settled = true
		}
	}
	if settled {
		a.model.touchEntries()
	}
	return settled
}

// settleMissingShellToolsLocked clears running flags whose shell the
// service no longer lists.
func (a *App) settleMissingShellToolsLocked(running map[string]bool) {
	settled := false
	for i := range a.model.Entries {
		e := &a.model.Entries[i]
		if e.Kind != EntryTool || e.Tool == nil || !e.Tool.ShellRunning {
			continue
		}
		if !running[e.Tool.ShellID] {
			e.Tool.ShellRunning = false
			settled = true
		}
	}
	if settled {
		a.model.touchEntries()
	}
}

// refreshShells reconciles the tracked shells with the service's
// running list.
func (a *App) refreshShells() {
	a.mu.Lock()
	svc := a.svc
	dir := a.cwd
	a.mu.Unlock()
	if svc == nil || dir == "" {
		return
	}
	recentCut := time.Now().UnixMilli() - 3000
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	list, err := svc.ListShells(ctx, dir)
	cancel()
	if err != nil {
		debugf("shells: list: %v", err)
		return
	}
	running := map[string]bool{}
	recent := map[string]bool{}
	a.mu.Lock()
	for _, info := range list {
		running[info.ID] = true
		if !sameOrUnder(a.cwd, info.CWD) || !a.shellOwnedLocked(info.ID, info.SessionID()) {
			continue
		}
		sh := a.model.putShell(shellFromInfo(info))
		sh.applyInfo(info)
	}
	var missing []string
	for _, id := range append([]string{}, a.model.ShellOrder...) {
		sh := a.model.shellByID(id)
		if sh == nil || !sh.running() || running[id] {
			continue
		}
		if sh.StartedMs >= recentCut {
			recent[id] = true
			continue
		}
		missing = append(missing, id)
	}
	a.mu.Unlock()

	confirmed := map[string]bool{}
	for id := range running {
		confirmed[id] = true
	}
	for id := range recent {
		confirmed[id] = true
	}
	for _, id := range missing {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		info, err := svc.GetShell(ctx, id, dir)
		cancel()
		if err == nil && info.Status == "running" {
			confirmed[id] = true
		}
	}

	a.mu.Lock()
	for _, id := range missing {
		if confirmed[id] {
			continue
		}
		if sh := a.model.shellByID(id); sh != nil && sh.running() {
			sh.Status = "exited"
			if sh.CompletedMs == 0 {
				sh.CompletedMs = time.Now().UnixMilli()
			}
		}
	}
	a.settleMissingShellToolsLocked(confirmed)
	a.model.pruneShells(a.shellDetail)
	a.settleShellMenuLocked()
	a.mu.Unlock()
	a.render()
}

// openShellDetail shows one shell's live output.
func (a *App) openShellDetail(id string) {
	a.mu.Lock()
	if a.model.shellByID(id) == nil {
		a.mu.Unlock()
		a.notice("shell not found")
		return
	}
	a.detailToolID = ""
	a.shellDetail = id
	a.shellsOpen = false
	a.mu.Unlock()
	a.render()
	go a.followShellOutput(id)
}

// closeShellDetail dismisses the shell view.
func (a *App) closeShellDetail() {
	a.mu.Lock()
	if a.shellDetail == "" {
		a.mu.Unlock()
		return
	}
	a.shellDetail = ""
	a.shellFollow++
	a.mu.Unlock()
	a.render()
}

// followShellOutput pages a running shell's output into its view until
// the view closes or the shell exits.
func (a *App) followShellOutput(id string) {
	a.mu.Lock()
	a.shellFollow++
	gen := a.shellFollow
	a.mu.Unlock()
	for {
		a.mu.Lock()
		if a.shellDetail != id || a.shellFollow != gen {
			a.mu.Unlock()
			return
		}
		sh := a.model.shellByID(id)
		if sh == nil {
			a.mu.Unlock()
			return
		}
		cursor := sh.Cursor
		gone := sh.OutputGone
		svc := a.svc
		dir := a.cwd
		a.mu.Unlock()
		if svc == nil || gone {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		page, err := svc.ShellOutput(ctx, id, dir, cursor, 0)
		cancel()
		a.mu.Lock()
		if a.shellDetail != id || a.shellFollow != gen {
			a.mu.Unlock()
			return
		}
		changed := false
		sh = a.model.shellByID(id)
		if sh != nil {
			if err != nil {
				if shellGone(err) {
					sh.OutputGone = true
					changed = true
				}
			} else if page.Cursor != sh.Cursor || page.Output != "" {
				a.applyShellPageLocked(sh, page)
				changed = true
			}
		}
		running := sh != nil && sh.running()
		a.mu.Unlock()
		if changed {
			a.render()
		}
		if !running {
			return
		}
		time.Sleep(time.Second)
	}
}

// stopShell terminates one shell and keeps its output for the view.
func (a *App) stopShell(id string) {
	a.mu.Lock()
	svc := a.svc
	dir := a.cwd
	a.mu.Unlock()
	if svc == nil {
		return
	}
	go func() {
		a.captureShellOutput(id)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := svc.KillShell(ctx, id, dir)
		cancel()
		a.mu.Lock()
		if err == nil {
			if sh := a.model.shellByID(id); sh != nil {
				sh.Status = "killed"
				sh.HasExit = false
				sh.CompletedMs = time.Now().UnixMilli()
			}
			a.settleShellToolsLocked(id)
		}
		a.mu.Unlock()
		a.render()
		if err != nil {
			a.notice("Could not stop the shell command.")
		}
	}()
}

// shellsMenu is the composer chip counting running shells.
func shellsMenu(m *Model, h handlers) tern.Element {
	running := m.runningShells()
	if len(running) == 0 {
		return nil
	}
	items := make([]ui.MenuEntry, 0, len(running))
	for _, sh := range running {
		detail := ""
		if sh.PID > 0 {
			detail = fmt.Sprintf("pid %d", sh.PID)
		}
		items = append(items, ui.MenuItem{
			ID:     sh.ID,
			Label:  firstLine(sh.Command),
			Detail: detail,
		})
	}
	label := "1 shell"
	if len(running) > 1 {
		label = fmt.Sprintf("%d shells", len(running))
	}
	return ui.Menu{
		Common: ui.Common{
			Key:   "omp.composer.shells",
			Role:  "topencode.composer.shells",
			Title: "Running shells",
			Props: map[string]any{"composerPart": "extras"},
		},
		Text:    label,
		Icon:    ui.IconTerminal,
		Trigger: ui.ButtonQuiet,
		Variant: ui.MenuDense,
		Open:    h.shellsOpen,
		Active:  h.shellsActive,
		Items:   items,
	}
}

// shellDuration renders a short elapsed time.
func shellDuration(ms int64) string {
	switch {
	case ms <= 0:
		return ""
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	default:
		d := time.Duration(ms) * time.Millisecond
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
}

// shellMeta is one shell's status line.
func shellMeta(sh *shellEntry) string {
	meta := []string{}
	if sh.Status != "" {
		meta = append(meta, sh.Status)
	}
	if sh.running() && sh.PID > 0 {
		meta = append(meta, fmt.Sprintf("pid %d", sh.PID))
	}
	if sh.HasExit {
		meta = append(meta, fmt.Sprintf("exit %.0f", sh.Exit))
	}
	if sh.Signal != "" {
		meta = append(meta, "signal "+sh.Signal)
	}
	if d := shellDuration(sh.durationMs()); d != "" {
		meta = append(meta, d)
	}
	return joinMeta(meta)
}

// shellDetailNodeLocked draws the shell view over the chat.
func (a *App) shellDetailNodeLocked() tern.Element {
	id := a.shellDetail
	sh := a.model.shellByID(id)
	if sh == nil {
		return nil
	}
	children := []tern.Element{}
	if sh.Command != "" {
		children = append(children, ui.Code{Common: ui.Common{Key: "cmd"}, Text: "$ " + sh.Command, Lang: "sh"})
	}
	if sh.CWD != "" {
		children = append(children, ui.Text{
			Common: ui.Common{Key: "cwd", Role: roleApp + ".shell.cwd", Tone: ui.ToneMuted},
			Text:   sh.CWD,
		})
	}
	switch {
	case sh.Output != "":
		children = append(children, ui.Ansi{Common: ui.Common{Key: "out"}, Text: sh.Output})
	case sh.OutputGone:
		children = append(children, ui.Text{
			Common: ui.Common{Key: "out-gone", Tone: ui.ToneMuted},
			Text:   "Shell output is no longer available.",
		})
	case sh.running():
		children = append(children, ui.Text{
			Common: ui.Common{Key: "out-wait", Tone: ui.ToneMuted},
			Text:   "Waiting for output…",
		})
	default:
		children = append(children, ui.Text{
			Common: ui.Common{Key: "out-empty", Tone: ui.ToneMuted},
			Text:   "No output recorded.",
		})
	}
	if sh.Truncated {
		children = append(children, ui.Text{
			Common: ui.Common{Key: "trunc", Tone: ui.ToneMuted},
			Text:   "Output truncated to the latest part.",
		})
	}
	foot := []tern.Element{}
	if sh.running() {
		foot = append(foot, ui.Button{
			Common: ui.Common{
				Key:   "shell-stop",
				Title: "Stop shell command",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.stopShell(id) },
				},
			},
			Text:    "Stop",
			Icon:    ui.IconStop,
			Variant: ui.ButtonDanger,
		})
	}
	foot = append(foot, ui.Button{
		Common: ui.Common{
			Key:   "shell-close",
			Title: "Close",
			OnAction: map[string]func(*tern.Action){
				"click": func(*tern.Action) { a.closeShellDetail() },
			},
		},
		Text: "Close",
	})
	return ui.Overlay{
		Common: ui.Common{Key: "shell-detail", Role: roleApp + ".shell"},
		Anchor: ui.AnchorCenter,
		Size:   ui.SizeLG,
		Modal:  true,
		Head:   ui.T(firstLine(sh.Command)),
		Icon:   ui.IconTerminal,
		Meta:   ui.T(shellMeta(sh)),
		End: ui.Button{
			Common: ui.Common{
				Key:   "shell-detail-close",
				Title: "Close",
				OnAction: map[string]func(*tern.Action){
					"click": func(*tern.Action) { a.closeShellDetail() },
				},
			},
			Icon:    ui.IconX,
			Variant: ui.ButtonQuiet,
		},
		Foot: ui.Row{
			Common:   ui.Common{Key: "shell-foot"},
			Align:    ui.AlignEnd,
			Gap:      ui.GapSM,
			Children: ui.Nodes(foot...),
		},
		Children: ui.Nodes(ui.Scroll{
			Common:   ui.Common{Key: "shell-scroll", Grow: 1},
			Children: ui.Nodes(children...),
		}),
	}
}
