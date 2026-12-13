package ui

import (
	"context"
	"strings"
	"time"
)

// trayCard is one dock tray card for a subagent tool.
type trayCard struct {
	Ref    string
	ToolID string
	Name   string
	Status string
	Line   string
}

// trayStatusRank orders tray cards most urgent first.
func trayStatusRank(status string) int {
	switch status {
	case "failed":
		return 0
	case "running":
		return 1
	case "done":
		return 2
	}
	return 3
}

// trayCards derives tray cards from subagent tools, urgent first.
func trayCards(m *Model) []trayCard {
	var out []trayCard
	for _, e := range m.Entries {
		if e.Kind != EntryTool || e.Tool == nil {
			continue
		}
		t := e.Tool
		if t.ChildID == "" && !isSubagentTool(t) {
			continue
		}
		status := "running"
		switch t.Status {
		case "completed":
			status = "done"
		case "failed":
			status = "failed"
		}
		ref := t.ChildID
		if ref == "" {
			ref = t.ID
		}
		name := t.ChildTitle
		if name == "" {
			name = t.Title
		}
		if name == "" {
			name = t.Name
		}
		line := lastNonEmptyLine(t.Output)
		if line == "" {
			line = t.Title
		}
		if len(line) > 80 {
			line = line[:80]
		}
		out = append(out, trayCard{Ref: ref, ToolID: t.ID, Name: name, Status: status, Line: line})
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && trayStatusRank(out[j].Status) < trayStatusRank(out[j-1].Status); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimSpace(lines[i])
		}
	}
	return ""
}

// trayQuiet reports whether no card is queued, running or failed.
func trayQuiet(cards []trayCard) bool {
	for _, c := range cards {
		if c.Status == "running" || c.Status == "failed" {
			return false
		}
	}
	return true
}

// findToolByRef locates a tool by session id or tool id. Caller holds mu.
func (a *App) findToolByRef(ref string) *Tool {
	for _, e := range a.model.Entries {
		if e.Kind == EntryTool && e.Tool != nil && (e.Tool.ID == ref || e.Tool.ChildID == ref) {
			return e.Tool
		}
	}
	return nil
}

// trayOpen drills into the subagent named by a tray card ref.
func (a *App) trayOpen(ref string) {
	debugf("tray: open %q", ref)
	a.mu.Lock()
	tool := a.findToolByRef(ref)
	var id string
	if tool != nil {
		id = tool.ID
	}
	a.mu.Unlock()
	if id == "" {
		a.notice("subagent session not found")
		return
	}
	a.openChild(id)
}

// trayStop cancels the subagent session named by a tray card ref.
func (a *App) trayStop(ref string) {
	debugf("tray: stop %q", ref)
	if a.svcMode {
		sid := ref
		if !strings.HasPrefix(ref, "ses_") {
			a.mu.Lock()
			if tool := a.findToolByRef(ref); tool != nil {
				sid = tool.ChildID
			}
			a.mu.Unlock()
		}
		if sid != "" && sid != ref || strings.HasPrefix(sid, "ses_") {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = a.svc.Interrupt(ctx, sid)
			cancel()
		}
		return
	}
	client := a.getClient()
	if client == nil {
		return
	}
	sid := ref
	if !strings.HasPrefix(ref, "ses_") {
		a.mu.Lock()
		if tool := a.findToolByRef(ref); tool != nil {
			sid = tool.ChildID
		}
		a.mu.Unlock()
	}
	if sid == "" || sid == ref && !strings.HasPrefix(ref, "ses_") {
		if !strings.HasPrefix(ref, "ses_") {
			return
		}
	}
	_ = client.Cancel(sid)
}
