package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	server "github.com/linuxmobile/tern-opencode/internal/server"
)

// resumeItem is one entry of the resume picker.
type resumeItem struct {
	ID        string
	Title     string
	Detail    string
	UpdatedAt string
}

// resumeView is the picker snapshot the renderer draws.
type resumeView struct {
	items    []resumeItem
	query    string
	selected string
}

// filteredResumeItems applies the picker's search query.
func filteredResumeItems(rv *resumeView) []resumeItem {
	if rv == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(rv.query))
	if q == "" {
		return rv.items
	}
	var out []resumeItem
	for _, it := range rv.items {
		if strings.Contains(strings.ToLower(it.Title), q) {
			out = append(out, it)
		}
	}
	return out
}

// effectiveResumeSelected resolves the selection against the
// filtered rows, falling back to the first match.
func effectiveResumeSelected(rv *resumeView, items []resumeItem) string {
	if rv != nil {
		for _, it := range items {
			if it.ID == rv.selected {
				return it.ID
			}
		}
	}
	if len(items) > 0 {
		return items[0].ID
	}
	return ""
}

// paneState is the per-pane last-session record.
type paneState struct {
	Session string `json:"session"`
	CWD     string `json:"cwd"`
	Title   string `json:"title,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Updated int64  `json:"updated"`
}

// paneKey identifies this pane from its environment, or "" when unknown.
func paneKey() string {
	for _, key := range []string{"TERN_WINDOW_PANE", "TERN_PANE"} {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			continue
		}
		var b strings.Builder
		for _, r := range v {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
				b.WriteRune(r)
			default:
				b.WriteRune('_')
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
	}
	return ""
}

// dataDir resolves the companion state directory.
func (a *App) dataDir() string {
	if a.opts.DataDir != "" {
		return a.opts.DataDir
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "topencode")
}

// paneStatePath locates this pane's state file, or "" when unavailable.
func (a *App) paneStatePath() string {
	key := paneKey()
	dir := a.dataDir()
	if key == "" || dir == "" {
		return ""
	}
	return filepath.Join(dir, "panes", key+".json")
}

// savePaneState records the current session for a same-pane relaunch.
func (a *App) savePaneState() {
	path := a.paneStatePath()
	if path == "" {
		return
	}
	a.mu.Lock()
	st := paneState{Session: a.getSession(), CWD: a.cwd, Title: a.model.Title, Model: a.model.Model, Mode: a.model.Mode, Effort: a.model.Effort, Updated: time.Now().Unix()}
	a.mu.Unlock()
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// readPaneState loads this pane's record, if it belongs to this cwd.
func (a *App) readPaneState() (paneState, bool) {
	path := a.paneStatePath()
	if path == "" {
		return paneState{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return paneState{}, false
	}
	var st paneState
	if json.Unmarshal(data, &st) != nil || st.CWD != a.cwd {
		return paneState{}, false
	}
	return st, true
}

// paneStateSession returns the recorded session when it belongs to this cwd.
func (a *App) paneStateSession() string {
	st, ok := a.readPaneState()
	if !ok {
		return ""
	}
	return st.Session
}

// loadPaneConfig seeds the last-known model/mode/effort for the composer
// bar before the first session reports its options.
func (a *App) loadPaneConfig() {
	st, ok := a.readPaneState()
	if !ok {
		return
	}
	a.mu.Lock()
	if st.Model != "" {
		a.model.Model = st.Model
	}
	if st.Mode != "" {
		a.model.Mode = st.Mode
	}
	if st.Effort != "" {
		a.model.Effort = st.Effort
	}
	a.mu.Unlock()
}

// isChildSession reports whether a session/list entry is a subagent child.
func isChildSession(s acp.SessionInfo) bool {
	if len(s.Meta) == 0 {
		return false
	}
	var meta struct {
		Child json.RawMessage `json:"opencode/child-session"`
	}
	return json.Unmarshal(s.Meta, &meta) == nil && len(meta.Child) > 0
}

// resumeItems maps picker entries, dropping child sessions.
func resumeItems(sessions []acp.SessionInfo) []resumeItem {
	var out []resumeItem
	for _, s := range sessions {
		if isChildSession(s) {
			continue
		}
		title := s.Title
		if title == "" {
			title = truncateRunes(s.ID, 20)
		}
		detail := s.UpdatedAt
		if r := []rune(detail); len(r) >= 16 {
			detail = string(r[:10]) + " " + string(r[11:16])
		}
		out = append(out, resumeItem{ID: s.ID, Title: title, Detail: detail, UpdatedAt: s.UpdatedAt})
	}
	return out
}

// fetchResumeItems lists this cwd's sessions for the picker.
func (a *App) fetchResumeItems(ctx context.Context) ([]resumeItem, error) {
	if a.svcMode {
		sessions, err := a.svc.ListSessions(ctx)
		if err != nil {
			return nil, err
		}
		return resumeItemsFromServer(sessions, a.cwd), nil
	}
	client := a.getClient()
	if client == nil {
		return nil, acp.ErrClosed
	}
	sessions, _, err := client.ListSessions(ctx, a.cwd, "")
	if err != nil {
		return nil, err
	}
	return resumeItems(sessions), nil
}

// resumeItemsFromServer maps service sessions in one directory to
// picker items, dropping subagent children.
func resumeItemsFromServer(sessions []server.Session, cwd string) []resumeItem {
	var out []resumeItem
	for _, s := range sessions {
		if s.ParentID != "" || s.Location.Directory != cwd {
			continue
		}
		title := s.Title
		if title == "" {
			title = truncateRunes(s.ID, 20)
		}
		detail := ""
		if s.Time.Updated > 0 {
			detail = time.UnixMilli(s.Time.Updated).UTC().Format("2006-01-02 15:04")
		}
		out = append(out, resumeItem{ID: s.ID, Title: title, Detail: detail, UpdatedAt: detail})
	}
	return out
}

// loadSessionByIDSvc loads a service session snapshot and merges
// it into the transcript (append-only when history matches).
func (a *App) loadSessionByIDSvc(id string) {
	if a.isPrompting() {
		a.notice("/resume: wait for the current turn to finish")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	prev := a.getSession()
	cwd := a.workDir()
	debugf("resume: load %s (service)", id)
	a.setSession(id)
	sess, _ := a.svc.GetSession(ctx, id)
	if sess != nil {
		a.mu.Lock()
		a.applySessionFieldsLocked(sess)
		a.mu.Unlock()
		a.render()
	}
	msgs, err := a.svc.Messages(ctx, id)
	if err != nil {
		debugf("resume: messages error: %v", err)
		a.notice("could not resume " + id + ": " + err.Error())
		a.setSession(prev)
		return
	}
	tmp := &Model{Dir: cwd}
	buildSnapshot(tmp, msgs)
	a.registerEntryBlobs(tmp.Entries)
	tmp.FinishStreaming()
	a.mu.Lock()
	a.model.Entries = mergeReplayEntries(a.model.Entries, tmp.Entries)
	a.model.mergeShells(tmp)
	a.model.touchEntries()
	if tmp.Title != "" {
		a.model.Title = tmp.Title
	}
	a.model.ContextUsed = tmp.ContextUsed
	a.model.copyCacheFrom(tmp)
	if tmp.ContextSize > 0 {
		a.model.ContextSize = tmp.ContextSize
		a.model.Cost = tmp.Cost
	}
	a.applySessionFieldsLocked(sess)
	a.model.FinishStreaming()
	a.mu.Unlock()
	if sess != nil && sess.Model != nil {
		a.recordRecent(sess.Model.String())
	}
	a.refreshBaseline()
	a.savePaneState()
	a.render()
	go a.refreshShells()
}

// openPicker lists sessions and shows the resume picker.
func (a *App) openPicker() {
	if a.isPrompting() {
		a.notice("/resume: wait for the current turn to finish")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		items, err := a.fetchResumeItems(ctx)
		if err != nil {
			a.notice("/resume failed: " + err.Error())
			return
		}
		if len(items) == 0 {
			a.notice("/resume: no sessions in this directory yet")
			return
		}
		a.mu.Lock()
		a.picker = &resumeView{items: items, selected: items[0].ID}
		a.mu.Unlock()
		a.render()
	}()
}

// resumeSelect records a pointer selection in the picker.
func (a *App) resumeSelect(id string) {
	a.mu.Lock()
	if a.picker != nil {
		a.picker.selected = id
	}
	a.mu.Unlock()
	a.render()
}

// resumeMove moves the picker selection by delta rows.
func (a *App) resumeMove(delta int) {
	a.mu.Lock()
	rv := a.picker
	if rv == nil {
		a.mu.Unlock()
		return
	}
	items := filteredResumeItems(rv)
	if len(items) == 0 {
		a.mu.Unlock()
		return
	}
	sel := effectiveResumeSelected(rv, items)
	idx := 0
	for i, it := range items {
		if it.ID == sel {
			idx = i
			break
		}
	}
	idx = clamp(idx+delta, 0, len(items)-1)
	rv.selected = items[idx].ID
	a.mu.Unlock()
	a.render()
}

// resumeType edits the picker query: text appends, backspace trims
// one rune. The selection resets to the first match.
func (a *App) resumeType(text string, backspace bool) {
	a.mu.Lock()
	rv := a.picker
	if rv == nil {
		a.mu.Unlock()
		return
	}
	if backspace {
		runes := []rune(rv.query)
		if len(runes) > 0 {
			rv.query = string(runes[:len(runes)-1])
		}
	} else {
		rv.query += text
	}
	if items := filteredResumeItems(rv); len(items) > 0 {
		rv.selected = items[0].ID
	} else {
		rv.selected = ""
	}
	a.mu.Unlock()
	a.render()
}

// closePicker hides the resume picker.
func (a *App) closePicker() {
	a.mu.Lock()
	a.picker = nil
	a.mu.Unlock()
	a.render()
}

// pickResume loads the picked session, replacing the current transcript.
func (a *App) pickResume(id string) {
	a.mu.Lock()
	a.picker = nil
	a.mu.Unlock()
	if a.isPrompting() {
		a.notice("/resume: wait for the current turn to finish")
		return
	}
	a.render()
	go a.loadSessionByID(id)
}

// continueLatest loads the newest session in this directory.
func (a *App) continueLatest() {
	if a.isPrompting() {
		a.notice("/continue: wait for the current turn to finish")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		items, err := a.fetchResumeItems(ctx)
		if err != nil {
			a.notice("/continue failed: " + err.Error())
			return
		}
		if len(items) == 0 {
			a.notice("/continue: no sessions in this directory yet")
			return
		}
		a.loadSessionByID(items[0].ID)
	}()
}

// loadSessionByID loads a session's replay into a staging model,
// then merges: a matching prefix keeps the on-screen entries (and
// scroll position) and appends only the new tail.
func (a *App) loadSessionByID(id string) {
	a.loadMu.Lock()
	defer a.loadMu.Unlock()
	if a.svcMode {
		a.loadSessionByIDSvc(id)
		return
	}
	client := a.getClient()
	if client == nil {
		a.notice("/resume: ACP unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	prev := a.getSession()
	cwd := a.workDir()
	tmp := &Model{Dir: cwd}
	a.mu.Lock()
	a.replay = tmp
	a.mu.Unlock()
	debugf("resume: load %s", id)
	a.setSession(id)
	opts, err := client.LoadSession(ctx, id, cwd, nil)
	a.mu.Lock()
	a.replay = nil
	a.mu.Unlock()
	if err != nil {
		debugf("resume: load error: %v", err)
		a.notice("could not resume " + id + ": " + err.Error())
		a.setSession(prev)
		return
	}
	tmp.FinishStreaming()
	a.mu.Lock()
	a.model.Entries = mergeReplayEntries(a.model.Entries, tmp.Entries)
	a.model.touchEntries()
	if tmp.Title != "" {
		a.model.Title = tmp.Title
	}
	if tmp.ContextSize > 0 {
		a.model.ContextUsed = tmp.ContextUsed
		a.model.ContextSize = tmp.ContextSize
		a.model.Cost = tmp.Cost
	}
	a.model.copyCacheFrom(tmp)
	a.applyConfig(opts)
	a.model.FinishStreaming()
	a.mu.Unlock()
	a.refreshBaseline()
	a.savePaneState()
	a.render()
}
