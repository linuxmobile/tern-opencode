package ui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func applyToolUpdate(t *testing.T, m *Model, b acp.UpdateBody) *Tool {
	t.Helper()
	m.ApplyTool(b)
	tool := findToolIn(m, b.ToolCallID)
	if tool == nil {
		t.Fatalf("tool %s missing after update %+v", b.ToolCallID, b)
	}
	return tool
}

func TestToolTargetDerivation(t *testing.T) {
	m := &Model{Dir: "/ws"}
	bash := applyToolUpdate(t, m, acp.UpdateBody{
		Kind: "tool_call_update", ToolCallID: "t1", Name: "bash", Status: "in_progress",
		RawInput: json.RawMessage(`{"command":"go test ./...","description":"Run the tests"}`),
	})
	if bash.Target != "go test ./..." || bash.TargetKind != "command" || bash.Intent != "Run the tests" {
		t.Fatalf("bash target = %+v", bash)
	}
	read := applyToolUpdate(t, m, acp.UpdateBody{
		Kind: "tool_call_update", ToolCallID: "t2", Name: "read", Status: "in_progress",
		RawInput: json.RawMessage(`{"filePath":"internal/ui/app.go"}`),
	})
	if read.TargetKind != "path" || read.Href != "file:///ws/internal/ui/app.go" {
		t.Fatalf("read target = %+v href=%q", read, read.Href)
	}
	grep := applyToolUpdate(t, m, acp.UpdateBody{
		Kind: "tool_call_update", ToolCallID: "t3", Name: "grep", Status: "in_progress",
		RawInput: json.RawMessage(`{"pattern":"render\\(\\)"}`),
	})
	if grep.TargetKind != "pattern" || grep.Target == "" {
		t.Fatalf("grep target = %+v", grep)
	}
	edit := applyToolUpdate(t, m, acp.UpdateBody{
		Kind: "tool_call_update", ToolCallID: "t4", Name: "edit", Status: "in_progress",
		Locations: []acp.Location{{Path: "/ws/main.go"}},
	})
	if edit.Target != "/ws/main.go" || edit.TargetKind != "path" {
		t.Fatalf("edit target = %+v", edit)
	}
}

func TestToolTimers(t *testing.T) {
	m := &Model{Dir: "/ws"}
	tool := applyToolUpdate(t, m, acp.UpdateBody{Kind: "tool_call", ToolCallID: "t1", Name: "bash", Status: "pending"})
	tool.StartedMs -= 5000
	applyToolUpdate(t, m, acp.UpdateBody{Kind: "tool_call_update", ToolCallID: "t1", Status: "completed"})
	if tool.TookMs < 5000 {
		t.Fatalf("took = %d, want >= 5000", tool.TookMs)
	}
	replayed := applyToolUpdate(t, m, acp.UpdateBody{Kind: "tool_call", ToolCallID: "t2", Name: "read", Status: "completed"})
	if replayed.TookMs != 0 {
		t.Fatalf("first-seen-terminal took = %d, want 0", replayed.TookMs)
	}
}

func TestToolNodeFidelity(t *testing.T) {
	now := time.Now().UnixMilli()
	done := &Tool{Name: "edit", Status: "completed", DiffPath: "/ws/main.go", Diff: "+a\n+b\n-c\n", HasExit: true, Exit: 1, StartedMs: now - 9000, TookMs: 640}
	node := entryNode(0, Entry{Kind: EntryTool, Tool: done}, handlers{}, "")
	tool, ok := node.(ui.Tool)
	if !ok {
		t.Fatalf("tool node = %T", node)
	}
	if tool.Exit != 1 {
		t.Fatalf("exit = %d, want 1", tool.Exit)
	}
	if len(tool.Meta) != 1 || tool.Meta[0].String() != "+2 −1" {
		t.Fatalf("meta = %+v", tool.Meta)
	}
	if tool.Took == nil || *tool.Took != 640 {
		t.Fatalf("took = %v", tool.Took)
	}
	if tool.Age != nil {
		t.Fatalf("age on settled tool = %v", *tool.Age)
	}
	if diff, ok := tool.Children[0].(ui.Diff); !ok || diff.Stream {
		t.Fatalf("settled diff = %+v, want complete", tool.Children[0])
	}

	running := &Tool{Name: "bash", Status: "in_progress", DiffPath: "/ws/main.go", Diff: "+a\n", StartedMs: now - 3000}
	node = entryNode(1, Entry{Kind: EntryTool, Tool: running}, handlers{}, "")
	tool, ok = node.(ui.Tool)
	if !ok {
		t.Fatalf("running tool node = %T", node)
	}
	if tool.Age == nil || *tool.Age < 3000 {
		t.Fatalf("age = %v, want >= 3000", tool.Age)
	}
	if diff, ok := tool.Children[0].(ui.Diff); !ok || !diff.Stream {
		t.Fatalf("running diff = %+v, want streaming", tool.Children[0])
	}
}

func TestToolOutputKinds(t *testing.T) {
	bash := &Tool{Name: "bash", Kind: "execute", Status: "completed", Output: "ok\n"}
	node := entryNode(0, Entry{Kind: EntryTool, Tool: bash}, handlers{}, "")
	tool := node.(ui.Tool)
	if _, ok := tool.Children[0].(ui.Ansi); !ok {
		t.Fatalf("bash output = %T, want Ansi", tool.Children[0])
	}
	read := &Tool{Name: "read", Status: "completed", DiffPath: "/ws/main.go", Output: "package main\n"}
	node = entryNode(1, Entry{Kind: EntryTool, Tool: read}, handlers{}, "")
	tool = node.(ui.Tool)
	code, ok := tool.Children[0].(ui.Code)
	if !ok || code.Lang != "go" || code.Path != "/ws/main.go" {
		t.Fatalf("read output = %T %+v", tool.Children[0], tool.Children[0])
	}
}
