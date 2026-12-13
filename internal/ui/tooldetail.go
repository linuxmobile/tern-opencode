package ui

import "github.com/stencil-hq/tern-sdk/go/tern"

// findToolEntryLocked locates a tool entry by id in the main or
// child transcript. Caller holds mu.
func (a *App) findToolEntryLocked(id string) (Entry, bool) {
	for _, e := range a.model.Entries {
		if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
			return e, true
		}
	}
	if a.viewingChild != "" {
		for _, e := range a.childModel.Entries {
			if e.Kind == EntryTool && e.Tool != nil && e.Tool.ID == id {
				return e, true
			}
		}
	}
	return Entry{}, false
}

// openToolDetail opens one tool's full output in a bounded screen
// surface, leaving the transcript itself folded.
func (a *App) openToolDetail(toolID string) {
	a.mu.Lock()
	if a.detailToolID == toolID {
		a.mu.Unlock()
		return
	}
	if a.sess == nil {
		a.mu.Unlock()
		a.notice("tool detail unavailable")
		return
	}
	if a.viewingChild != "" {
		a.mu.Unlock()
		a.notice("close the subagent view first")
		return
	}
	e, ok := a.findToolEntryLocked(toolID)
	if !ok {
		a.mu.Unlock()
		return
	}
	old := a.detailSurface
	a.detailToolID = toolID
	title := e.Tool.Name
	if e.Tool.Target != "" {
		title += " · " + e.Tool.Target
	}
	a.mu.Unlock()
	if old != nil {
		_ = old.Remove()
	}
	sf, err := a.sess.Open(tern.SurfaceOptions{
		Mode:    tern.Screen,
		Title:   truncate(title, 60),
		Role:    roleApp + ".tool",
		Discard: true,
	})
	if err != nil {
		a.mu.Lock()
		a.detailToolID = ""
		a.mu.Unlock()
		a.notice("could not open tool detail: " + err.Error())
		return
	}
	a.mu.Lock()
	a.detailSurface = sf
	a.mu.Unlock()
	a.render()
}

// closeToolDetail dismisses the tool detail surface.
func (a *App) closeToolDetail() {
	a.mu.Lock()
	sf := a.detailSurface
	a.detailSurface = nil
	a.detailToolID = ""
	a.mu.Unlock()
	if sf != nil {
		_ = sf.Remove()
	}
	a.render()
}
