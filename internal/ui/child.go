package ui

import (
	"context"
	"strings"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
)

// childMetaOf returns the child-session meta of a session/list entry.
func childMetaOf(s acp.SessionInfo) *acp.ChildSessionMeta {
	return s.Child()
}

// isSubagentTool reports whether a tool runs a subagent session.
func isSubagentTool(t *Tool) bool {
	if t == nil {
		return false
	}
	switch strings.ToLower(t.Name) {
	case "task", "subagent", "agent":
		return true
	}
	return strings.Contains(strings.ToLower(t.Name), "subagent")
}

// isSessionIDName reports whether s is a raw session id, which
// identifies a subagent to the machine but names nothing to a reader.
func isSessionIDName(s string) bool {
	return strings.HasPrefix(s, "ses_")
}

// subagentName is a subagent tool's display name: what it was asked to
// do, else its agent type, else a human title — never a session id.
func subagentName(t *Tool) string {
	if t == nil {
		return "Subagent"
	}
	for _, s := range []string{t.Intent, t.Agent, t.ChildTitle, t.Title} {
		if s != "" && !isSessionIDName(s) && s != t.ChildID {
			return s
		}
	}
	if t.Name != "" {
		return t.Name
	}
	return "Subagent"
}

// maybeResolveChild starts a background lookup for a finished subagent
// tool whose session id did not arrive with its updates.
func (a *App) maybeResolveChild(toolID string) {
	if a.svcMode {
		return
	}
	a.mu.Lock()
	tool := a.findToolLocked(toolID)
	if tool == nil || tool.ChildID != "" || !isSubagentTool(tool) {
		a.mu.Unlock()
		return
	}
	if a.resolving == nil {
		a.resolving = map[string]bool{}
	}
	if a.resolving[toolID] {
		a.mu.Unlock()
		return
	}
	a.resolving[toolID] = true
	a.mu.Unlock()
	go a.resolveChild(toolID)
}

// resolveChildSession finds the unclaimed child session of this parent.
func (a *App) resolveChild(toolID string) {
	defer func() {
		a.mu.Lock()
		delete(a.resolving, toolID)
		a.mu.Unlock()
	}()
	client := a.getClient()
	if client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := a.workDir()
	sessions, _, err := client.ListSessions(ctx, dir, "")
	if err != nil {
		return
	}
	parent := a.getSession()
	a.mu.Lock()
	claimed := map[string]bool{}
	for _, e := range a.model.Entries {
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ChildID != "" {
			claimed[e.Tool.ChildID] = true
		}
	}
	a.mu.Unlock()
	for _, s := range sessions {
		meta := childMetaOf(s)
		if meta == nil || meta.ParentID != parent || claimed[s.ID] {
			continue
		}
		a.mu.Lock()
		if tool := a.findToolLocked(toolID); tool != nil && tool.ChildID == "" {
			tool.ChildID = s.ID
			tool.ChildTitle = meta.Title
			if tool.ChildTitle == "" {
				tool.ChildTitle = s.Title
			}
			a.model.touchEntries()
		}
		a.mu.Unlock()
		a.render()
		debugf("child: resolved %s -> %s", toolID, s.ID)
		return
	}
}

// openChild opens the subagent session of a tool in a screen surface.
func (a *App) openChild(toolID string) {
	a.mu.Lock()
	tool := a.findToolLocked(toolID)
	if tool == nil || tool.ChildID == "" {
		a.mu.Unlock()
		a.notice("subagent session not resolved yet")
		return
	}
	childID := tool.ChildID
	title := subagentName(tool)
	if a.viewingChild == childID || a.sess == nil {
		a.mu.Unlock()
		if a.sess == nil {
			a.notice("subagent drill-in unavailable")
		}
		return
	}
	old := a.childSurface
	a.viewingChild = childID
	a.childModel = Model{}
	a.childModel.Title = title
	a.childModel.AddNotice("Loading subagent session…")
	a.mu.Unlock()

	if old != nil {
		_ = old.Remove()
	}
	sf, err := a.sess.Open(tern.SurfaceOptions{
		Mode:    tern.Screen,
		InPlace: true,
		Title:   "Subagent · " + title,
		Role:    roleApp + ".child",
		Chat:    true,
		Font:    tern.FontSans,
		Discard: true,
	})
	if err != nil {
		a.mu.Lock()
		a.viewingChild = ""
		a.mu.Unlock()
		a.notice("could not open subagent view: " + err.Error())
		return
	}
	a.mu.Lock()
	a.childSurface = sf
	a.mu.Unlock()
	a.render()
	go a.loadChild(childID)
}

// loadChild replays the child session into the drill-in model.
func (a *App) loadChild(id string) {
	if a.svcMode {
		a.loadChildSvc(id)
		return
	}
	client := a.getClient()
	if client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := a.workDir()
	debugf("child: load %s", id)
	opts, err := client.LoadSession(ctx, id, dir, nil)
	a.mu.Lock()
	still := a.viewingChild == id
	if err == nil && still {
		applyConfigTo(&a.childModel, opts)
		a.childModel.FinishStreaming()
	}
	a.mu.Unlock()
	if err != nil {
		a.notice("could not load subagent session: " + err.Error())
	}
	a.render()
}

// loadChildSvc snapshots the child session over REST.
func (a *App) loadChildSvc(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dir := a.workDir()
	debugf("child: load %s (service)", id)
	msgs, err := a.svc.Messages(ctx, id)
	if err != nil {
		a.notice("could not load subagent session: " + err.Error())
		a.render()
		return
	}
	tmp := &Model{Dir: dir}
	buildSnapshot(tmp, msgs)
	a.registerEntryBlobs(tmp.Entries)
	tmp.FinishStreaming()
	a.mu.Lock()
	if a.viewingChild == id {
		if title := a.childModel.Title; (tmp.Title == "" || isSessionIDName(tmp.Title)) && title != "" {
			tmp.Title = title
		}
		a.childModel = *tmp
	}
	a.mu.Unlock()
	a.render()
}

// closeChild dismisses the drill-in surface and returns to the chat.
func (a *App) closeChild() {
	a.mu.Lock()
	sf := a.childSurface
	a.childSurface = nil
	a.viewingChild = ""
	a.childModel = Model{}
	a.mu.Unlock()
	if sf != nil {
		_ = sf.Remove()
	}
	a.render()
}
