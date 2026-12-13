package ui

import (
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
)

func TestResumeItemsFiltersChildren(t *testing.T) {
	sessions := []acp.SessionInfo{
		{ID: "ses_parent", Title: "Real work", UpdatedAt: "2026-12-12T22:41:33.123Z"},
		{ID: "ses_child", Title: "subagent", Meta: []byte(`{"opencode/child-session":{"id":"ses_child"}}`)},
		{ID: "ses_longidentifiervalue", UpdatedAt: "2026-12-12T01:02:03Z"},
	}
	items := resumeItems(sessions)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Title != "Real work" || items[0].Detail != "2026-12-12 22:41" {
		t.Fatalf("first = %+v", items[0])
	}
	if items[1].Title != "ses_longidentifierva" {
		t.Fatalf("fallback title = %+v", items[1])
	}
}

func TestPaneStateRoundTrip(t *testing.T) {
	t.Setenv("TERN_WINDOW_PANE", "pane-7")
	dir := t.TempDir()
	app := testApp()
	app.opts.DataDir = dir
	app.cwd = "/work/proj"
	app.model.Model = "p/m"
	app.model.Mode = "plan"
	app.setSession("ses_42")

	other := testApp()
	other.opts.DataDir = dir
	other.cwd = "/work/proj"
	if got := other.paneStateSession(); got != "ses_42" {
		t.Fatalf("paneStateSession = %q", got)
	}
	other.cwd = "/work/elsewhere"
	if got := other.paneStateSession(); got != "" {
		t.Fatalf("foreign cwd session = %q", got)
	}
	other.cwd = "/work/proj"
	other.loadPaneConfig()
	if other.model.Model != "p/m" || other.model.Mode != "plan" {
		t.Fatalf("seeded config = %q/%q", other.model.Model, other.model.Mode)
	}
}

func TestPaneKeyAbsent(t *testing.T) {
	t.Setenv("TERN_WINDOW_PANE", "")
	t.Setenv("TERN_PANE", "")
	if got := paneKey(); got != "" {
		t.Fatalf("paneKey = %q", got)
	}
}

func TestPickResumeWhilePrompting(t *testing.T) {
	app := testApp()
	app.picker = &resumeView{items: []resumeItem{{ID: "ses_1"}}}
	app.prompting = true
	app.pickResume("ses_1")
	if app.picker != nil {
		t.Fatal("picker not closed")
	}
	found := false
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice && strings.Contains(e.Text, "wait for the current turn") {
			found = true
		}
	}
	if !found {
		t.Fatalf("entries = %+v", app.model.Entries)
	}
}
