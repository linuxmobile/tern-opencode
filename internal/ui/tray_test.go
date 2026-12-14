package ui

import "testing"

func TestTrayCards(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "c1", Name: "bash", Status: "completed", Output: "done"}},
		{Kind: EntryTool, Tool: &Tool{ID: "c2", Name: "task", Status: "completed", ChildID: "ses_kid", ChildTitle: "Haiku", Output: "first\nsecond line"}},
		{Kind: EntryTool, Tool: &Tool{ID: "c3", Name: "subagent", Status: "in_progress", Title: "Counting"}},
		{Kind: EntryTool, Tool: &Tool{ID: "c4", Name: "task", Status: "failed", Output: "boom"}},
	}}
	cards := trayCards(m)
	if len(cards) != 3 {
		t.Fatalf("cards = %+v", cards)
	}
	if cards[0].ToolID != "c4" || cards[0].Status != "failed" {
		t.Fatalf("first = %+v want failed c4", cards[0])
	}
	if cards[1].ToolID != "c3" || cards[1].Status != "running" || cards[1].Ref != "c3" {
		t.Fatalf("second = %+v want running c3", cards[1])
	}
	if cards[2].Ref != "ses_kid" || cards[2].Name != "Haiku" || cards[2].Line != "second line" {
		t.Fatalf("third = %+v", cards[2])
	}
	if trayQuiet(cards) {
		t.Fatal("quiet with live cards")
	}
	// Only the finished card remains: quiet.
	m.Entries = m.Entries[:2]
	if !trayQuiet(trayCards(m)) {
		t.Fatal("not quiet with only done card")
	}
}

func TestTrayCardChildRunning(t *testing.T) {
	// A subagent tool completes in the parent the moment its child
	// is backgrounded; while the child session runs, the card must
	// stay running (and the tray unquiet) instead of reading done.
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "c1", Name: "subagent", Status: "completed", ChildID: "ses_kid", ChildRunning: true, Intent: "Audit app/render", Output: "To send it follow-ups or change its instructions while it runs, use agent steer."}},
	}}
	cards := trayCards(m)
	if len(cards) != 1 || cards[0].Status != "running" || cards[0].Ref != "ses_kid" {
		t.Fatalf("cards = %+v, want one running card for ses_kid", cards)
	}
	if cards[0].Name != "Audit app/render" || cards[0].Line != "" {
		t.Fatalf("card face = %+v, want description as name and no boilerplate line", cards[0])
	}
	if trayQuiet(cards) {
		t.Fatal("tray quiet while a child session is running")
	}
	m.Entries[0].Tool.ChildRunning = false
	cards = trayCards(m)
	if cards[0].Status != "done" || !trayQuiet(cards) {
		t.Fatalf("after child idle: cards = %+v, want done+quiet", cards)
	}
}

func TestTrayOpenUnknownRef(t *testing.T) {
	app := testApp()
	app.trayOpen("ses_nope")
	found := false
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice && e.Text == "subagent session not found" {
			found = true
		}
	}
	if !found {
		t.Fatalf("entries = %+v", app.model.Entries)
	}
	// No client: stop must be a no-op, not a panic.
	app.trayStop("ses_kid")
	app.trayStop("call_x")
}

func TestTrayDedupesRefs(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "t1", Name: "task", ChildID: "ses_c", Status: "completed"}},
		{Kind: EntryTool, Tool: &Tool{ID: "t2", Name: "task", ChildID: "ses_c", Status: "in_progress"}},
	}}
	if cards := trayCards(m); len(cards) != 1 {
		t.Fatalf("cards = %+v", cards)
	}
}
