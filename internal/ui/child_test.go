package ui

import (
	"encoding/json"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestApplyToolChildFromRawOutput(t *testing.T) {
	m := &Model{}
	raw, _ := json.Marshal(map[string]any{"metadata": map[string]any{"exit": 0, "sessionID": "ses_child1"}})
	m.ApplyTool(acp.UpdateBody{Kind: "tool_call_update", ToolCallID: "c1", Name: "task", Status: "completed", RawOutput: raw})
	tool := findToolIn(m, "c1")
	if tool == nil || tool.ChildID != "ses_child1" {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestSubagentNameNeverSessionID(t *testing.T) {
	for _, tc := range []struct {
		tool *Tool
		want string
	}{
		{&Tool{Name: "task", ChildID: "ses_kid", Intent: "Audit render", Agent: "explore"}, "Audit render"},
		{&Tool{Name: "task", ChildID: "ses_kid", Agent: "explore"}, "explore"},
		{&Tool{Name: "subagent", ChildID: "ses_kid", ChildTitle: "Haiku"}, "Haiku"},
		{&Tool{Name: "subagent", ChildID: "ses_kid", Title: "ses_kid"}, "subagent"},
		{&Tool{Name: "task", ChildID: "ses_kid"}, "task"},
	} {
		if got := subagentName(tc.tool); got != tc.want {
			t.Errorf("subagentName(%+v) = %q, want %q", tc.tool, got, tc.want)
		}
	}
}

func TestSubagentToolCapturesAgentAndHead(t *testing.T) {
	m := &Model{Dir: "/ws"}
	rawInput, _ := json.Marshal(map[string]any{"agent": "explore", "description": "Audit app/render", "prompt": "audit"})
	m.ApplyTool(acp.UpdateBody{Kind: "tool_call", ToolCallID: "c1", Name: "subagent", Status: "in_progress", Title: "ses_kid", RawInput: rawInput})
	tool := findToolIn(m, "c1")
	if tool == nil || tool.Agent != "explore" || tool.Intent != "Audit app/render" {
		t.Fatalf("tool = %+v", tool)
	}
	el := toolElement(tool, handlers{}, true)
	head, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T, want ui.Tool", el)
	}
	if got := head.Title.String(); got != "explore" {
		t.Fatalf("head title = %q, want agent type, never the session id", got)
	}
	if got := head.Target.String(); got != "Audit app/render" {
		t.Fatalf("head target = %q, want the description", got)
	}
}

func TestChildMetaOf(t *testing.T) {
	s := acp.SessionInfo{ID: "ses_c", Meta: []byte(`{"opencode/child-session":{"id":"ses_c","parentID":"ses_p","depth":1,"title":"Haiku writer"}}`)}
	meta := childMetaOf(s)
	if meta == nil || meta.ParentID != "ses_p" || meta.Title != "Haiku writer" {
		t.Fatalf("meta = %+v", meta)
	}
	if got := childMetaOf(acp.SessionInfo{ID: "ses_x"}); got != nil {
		t.Fatalf("plain meta = %+v", got)
	}
}

func TestIsSubagentTool(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"task", true},
		{"subagent", true},
		{"Subagent", true},
		{"bash", false},
		{"read", false},
	} {
		if got := isSubagentTool(&Tool{Name: tc.name}); got != tc.want {
			t.Errorf("isSubagentTool(%q) = %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestUpdateRoutingToChild(t *testing.T) {
	app := testApp()
	app.setSession("ses_main")
	app.viewingChild = "ses_child"
	mk := func(sid, text string) acp.Update {
		raw, _ := json.Marshal(map[string]any{"type": "text", "text": text})
		return acp.Update{SessionID: sid, Body: acp.UpdateBody{Kind: "agent_message_chunk", MessageID: "m1", ContentRaw: raw}}
	}
	app.onUpdate(mk("ses_child", "child reply"))
	app.onUpdate(mk("ses_main", "main reply"))
	app.onUpdate(mk("ses_foreign", "foreign reply"))
	if len(app.childModel.Entries) != 1 || app.childModel.Entries[0].Text != "child reply" {
		t.Fatalf("child entries = %+v", app.childModel.Entries)
	}
	if len(app.model.Entries) != 1 || app.model.Entries[0].Text != "main reply" {
		t.Fatalf("main entries = %+v", app.model.Entries)
	}
}

func TestUpdateChildMetaSetsTool(t *testing.T) {
	app := testApp()
	app.setSession("ses_main")
	app.model.Entries = append(app.model.Entries, Entry{Kind: EntryTool, Tool: &Tool{ID: "c9", Name: "task"}})
	meta, _ := json.Marshal(map[string]any{"opencode/child-session": map[string]any{"id": "ses_kid", "parentID": "ses_main", "title": "Worker"}})
	app.onUpdate(acp.Update{SessionID: "ses_main", Body: acp.UpdateBody{
		Kind: "tool_call_update", ToolCallID: "c9", Status: "in_progress", Meta: meta,
	}})
	tool := findToolIn(&app.model, "c9")
	if tool.ChildID != "ses_kid" || tool.ChildTitle != "Worker" {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestRenderChildBackBarFloats(t *testing.T) {
	m := &Model{Title: "Rename leftover brand files"}
	m.AddUser("task prompt", nil)
	view := renderChild(m, handlers{closeChild: func() {}})

	main, ok := view.Main.(tern.Nodes)
	if !ok || len(main) != 1 {
		t.Fatalf("main = %T (%d nodes), want the transcript alone", view.Main, len(main))
	}
	layer, ok := view.Layer.(tern.Nodes)
	if !ok || len(layer) != 1 {
		t.Fatalf("layer = %T, want one floating bar", view.Layer)
	}
	ov, ok := layer[0].(ui.Overlay)
	if !ok {
		t.Fatalf("layer[0] = %T, want ui.Overlay", layer[0])
	}
	if ov.Modal {
		t.Fatal("back bar overlay is modal")
	}
	anchor, _ := tern.Marshal(ov.Anchor)
	if string(anchor) != `"top"` {
		t.Fatalf("anchor = %s, want top", anchor)
	}
	bar, ok := ov.Children[0].(ui.Row)
	if !ok || bar.Gap != ui.GapMD {
		t.Fatalf("bar = %+v, want a gapped row", ov.Children[0])
	}
	btn, ok := bar.Children[0].(ui.Button)
	if !ok || len(btn.Keys) != 1 || btn.Keys[0] != "esc" {
		t.Fatalf("back button = %+v", bar.Children[0])
	}
	title, ok := bar.Children[1].(ui.Text)
	if !ok || title.Text != "Rename leftover brand files" || title.Truncate != ui.TruncateEnd {
		t.Fatalf("title = %+v", bar.Children[1])
	}
}

func TestOpenChildUnresolved(t *testing.T) {
	app := testApp()
	app.model.Entries = append(app.model.Entries, Entry{Kind: EntryTool, Tool: &Tool{ID: "c1", Name: "task"}})
	app.openChild("c1")
	found := false
	for _, e := range app.model.Entries {
		if e.Kind == EntryNotice && e.Text == "subagent session not resolved yet" {
			found = true
		}
	}
	if !found {
		t.Fatalf("entries = %+v", app.model.Entries)
	}
	if app.viewingChild != "" {
		t.Fatal("viewingChild set without resolution")
	}
}
