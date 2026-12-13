package ui

import (
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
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

func TestResumePickerFilterAndKeys(t *testing.T) {
	rv := &resumeView{items: []resumeItem{
		{ID: "s1", Title: "Alpha work"},
		{ID: "s2", Title: "Beta fix"},
		{ID: "s3", Title: "alpha docs"},
	}}
	if got := filteredResumeItems(&resumeView{items: rv.items}); len(got) != 3 {
		t.Fatalf("unfiltered = %d", len(got))
	}
	rv.query = "ALPHA"
	filtered := filteredResumeItems(rv)
	if len(filtered) != 2 || filtered[0].ID != "s1" || filtered[1].ID != "s3" {
		t.Fatalf("filtered = %+v", filtered)
	}
	if sel := effectiveResumeSelected(rv, filtered); sel != "s1" {
		t.Fatalf("effective = %q, want first match", sel)
	}
	rv.selected = "s3"
	if sel := effectiveResumeSelected(rv, filtered); sel != "s3" {
		t.Fatalf("effective kept = %q", sel)
	}

	app := testApp()
	app.picker = &resumeView{items: []resumeItem{
		{ID: "s1", Title: "Alpha work"},
		{ID: "s2", Title: "Beta fix"},
		{ID: "s3", Title: "alpha docs"},
	}, selected: "s1"}
	if err := app.onKey(tern.Key{Name: "down"}); err != nil {
		t.Fatal(err)
	}
	if app.picker.selected != "s2" {
		t.Fatalf("after down = %q", app.picker.selected)
	}
	if err := app.onKey(tern.Key{Name: "a", Text: "a"}); err != nil {
		t.Fatal(err)
	}
	if app.picker.query != "a" || app.picker.selected != "s1" {
		t.Fatalf("after typing a: query=%q sel=%q", app.picker.query, app.picker.selected)
	}
	if err := app.onKey(tern.Key{Name: "backspace"}); err != nil {
		t.Fatal(err)
	}
	if app.picker.query != "" {
		t.Fatalf("after backspace query = %q", app.picker.query)
	}
}

func TestResumePickerRendersInLayer(t *testing.T) {
	rv := &resumeView{items: []resumeItem{{ID: "s1", Title: "Alpha work", Detail: "2026-12-12 10:00"}}, selected: "s1"}
	h := handlers{pickResume: func(string) {}, resumeSelect: func(string) {}}
	view := render(&Model{Dir: "/tmp/ws"}, nil, rv, nil, true, h, nil)
	nodes, ok := view.Layer.(tern.Nodes)
	if !ok || len(nodes) != 1 {
		t.Fatalf("layer = %T", view.Layer)
	}
	picker, ok := nodes[0].(ui.Picker)
	if !ok {
		t.Fatalf("layer[0] = %T, want ui.Picker", nodes[0])
	}
	if picker.Selected != "s1" || len(picker.Items) != 1 || picker.Items[0].Label.String() != "Alpha work" {
		t.Fatalf("picker = %+v", picker)
	}
	for _, child := range view.Dock.(tern.Nodes) {
		if _, isSug := child.(ui.Suggestions); isSug {
			t.Fatal("resume picker still renders dock rows")
		}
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
