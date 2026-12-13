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
