package ui

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestToolHeadCollapsedWithoutPreview(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "in_progress", Target: "internal/ui/render.go", TargetKind: "path", Output: "line one\nline two\n"}
	e := Entry{Kind: EntryTool, ID: "c1", Tool: tool}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}, openDetail: func(string) {}}
	el := entryNode(0, e, h)
	tc, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	if tc.Collapsed == nil || !*tc.Collapsed {
		t.Fatalf("running tool must start collapsed")
	}
	if !tc.Preview.IsZero() {
		t.Fatalf("preview must be unset so collapsed heads stay one line")
	}
	found := false
	for _, act := range tc.Tools {
		if act.ID == "detail" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tools actions = %+v, want detail", tc.Tools)
	}
}

func TestOpenToolDetailWithoutSession(t *testing.T) {
	app := testApp()
	app.model.Entries = append(app.model.Entries, Entry{Kind: EntryTool, ID: "c1", Tool: &Tool{ID: "c1", Name: "bash", Status: "completed"}})
	app.openToolDetail("c1")
	if app.detailToolID != "" {
		t.Fatalf("detail opened without a session: %q", app.detailToolID)
	}
}

func TestRenderToolDetailExpanded(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "bash", Status: "completed", Target: "seq 1 3", TargetKind: "command", Output: "1\n2\n3\n"}
	h := handlers{closeDetail: func() {}, openChild: func(string) {}, openDetail: func(string) {}}
	view := renderToolDetail(Entry{Kind: EntryTool, ID: "c1", Tool: tool}, h)
	nodes, ok := view.Main.(tern.Nodes)
	if !ok || len(nodes) < 2 {
		t.Fatalf("detail main = %T", view.Main)
	}
	tc, ok := nodes[1].(ui.Tool)
	if !ok {
		t.Fatalf("detail body = %T", nodes[1])
	}
	if tc.Collapsed != nil && *tc.Collapsed {
		t.Fatal("detail tool must be expanded")
	}
}
