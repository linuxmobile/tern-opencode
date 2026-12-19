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
	if cards[2].Ref != "done" || cards[2].Item != "done" || cards[2].Count != 1 || cards[2].Name != "1 done" || cards[2].Line != "second line" {
		t.Fatalf("third = %+v want folded done card for the finished agent", cards[2])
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

func TestTrayFoldsFinishedAndDismisses(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, Tool: &Tool{ID: "d1", Name: "task", Status: "completed", ChildID: "ses_1", Intent: "First"}},
		{Kind: EntryTool, Tool: &Tool{ID: "d2", Name: "task", Status: "completed", ChildID: "ses_2", Intent: "Second"}},
		{Kind: EntryTool, Tool: &Tool{ID: "r1", Name: "task", Status: "in_progress", ChildID: "ses_3", Intent: "Running"}},
	}}
	cards := trayCards(m)
	if len(cards) != 2 || cards[0].Ref != "ses_3" || cards[0].Status != "running" {
		t.Fatalf("cards = %+v, want one running card", cards)
	}
	if cards[1].Ref != "done" || cards[1].Item != "done" || cards[1].Count != 2 || cards[1].Line != "Second" {
		t.Fatalf("done card = %+v, want count 2 over latest finished", cards[1])
	}
	if trayQuiet(cards) {
		t.Fatal("not quiet expected with running card")
	}
	app := testApp()
	app.model = *m
	app.trayDismiss("done")
	cards = trayCards(&app.model)
	if len(cards) != 1 || cards[0].Ref != "ses_3" {
		t.Fatalf("after dismiss done: cards = %+v, want running only", cards)
	}
	app.model.Entries = append(app.model.Entries, Entry{Kind: EntryTool, Tool: &Tool{ID: "d3", Name: "task", Status: "completed", ChildID: "ses_4", Intent: "Third"}})
	cards = trayCards(&app.model)
	if len(cards) != 2 || cards[1].Ref != "done" || cards[1].Count != 1 || cards[1].Line != "Third" {
		t.Fatalf("after new finish: cards = %+v, want fresh done card count 1", cards)
	}
	app.trayDismiss("ses_4")
	if cards = trayCards(&app.model); len(cards) != 1 {
		t.Fatalf("after dismiss done ref target: cards = %+v, want running only", cards)
	}
	app.trayDismiss("ses_3")
	if cards = trayCards(&app.model); len(cards) != 0 {
		t.Fatalf("after dismiss running ref: cards = %+v, want none", cards)
	}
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
