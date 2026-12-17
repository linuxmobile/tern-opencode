package ui

import (
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestToolHeadCollapsedWithoutPreview(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "in_progress", Target: "internal/ui/render.go", TargetKind: "path", Output: "line one\nline two\n"}
	e := Entry{Kind: EntryTool, ID: "c1", Tool: tool}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}}
	el := entryNode(0, e, h, "")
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
	hasDetail := false
	for _, act := range tc.Tools {
		if act.ID == "detail" {
			hasDetail = true
		}
	}
	if !hasDetail {
		t.Fatalf("tools actions = %+v, want a Details action", tc.Tools)
	}
}

func TestToolMediaRendersImageNode(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "completed", Target: "/tmp/shot.png", TargetKind: "path", Output: "Image read successfully", Media: []entryAttachment{{Name: "shot.png", Mime: "image/png", Blob: "deadbeef"}}}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}}
	el := entryNode(0, Entry{Kind: EntryTool, ID: "c1", Tool: tool}, h, "")
	tc, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	var img *ui.Image
	for _, ch := range tc.Children {
		if im, ok := ch.(ui.Image); ok {
			v := im
			img = &v
		}
	}
	if img == nil || img.Blob != "deadbeef" || img.Alt != "shot.png" {
		t.Fatalf("children = %+v, want image node with blob", tc.Children)
	}
	if img.Max == nil || img.Max.H.IsZero() {
		t.Fatalf("image must carry a height bound: %+v", img.Max)
	}
}

func TestToolMediaNonImageRendersAttachment(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "completed", Media: []entryAttachment{{Name: "doc.pdf", Mime: "application/pdf", Path: "/tmp/doc.pdf"}}}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}}
	el := entryNode(0, Entry{Kind: EntryTool, ID: "c1", Tool: tool}, h, "")
	tc, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	found := false
	for _, ch := range tc.Children {
		if _, ok := ch.(ui.Attachment); ok {
			found = true
		}
	}
	if !found {
		t.Fatalf("children = %+v, want attachment node", tc.Children)
	}
}

func TestTranscriptKeepsToolMediaInline(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "completed", Media: []entryAttachment{{Name: "a.png", Mime: "image/png", Blob: "b1"}, {Name: "b.png", Mime: "image/png", Blob: "b2"}}}
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, ID: "c1", Tool: tool},
		{Kind: EntryReply, Text: "seen it"},
		{Kind: EntryUser, Text: "next"},
		{Kind: EntryReply, Text: "later"},
		{Kind: EntryTool, ID: "c2", Tool: &Tool{ID: "c2", Name: "read", Status: "completed", Media: []entryAttachment{{Name: "c.png", Mime: "image/png", Blob: "b3"}}}},
	}}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}}
	nodes := transcript(m, h)
	if len(nodes) != 5 {
		t.Fatalf("nodes = %d, want one per entry with no pooled gallery", len(nodes))
	}
	msg, ok := nodes[1].(ui.Message)
	if !ok || len(msg.Children) != 1 {
		t.Fatalf("reply = %T %+v, want its markdown body only", nodes[1], nodes[1])
	}
	toolNode, ok := nodes[0].(ui.Tool)
	if !ok {
		t.Fatalf("tool node = %T", nodes[0])
	}
	pictures := 0
	for _, ch := range toolNode.Children {
		if _, ok := ch.(ui.Image); ok {
			pictures++
		}
	}
	if pictures != 2 {
		t.Fatalf("tool inline pictures = %d, want 2", pictures)
	}
	last, ok := nodes[4].(ui.Tool)
	if !ok {
		t.Fatalf("trailing node = %T, want the last tool alone", nodes[4])
	}
	for _, ch := range last.Children {
		if _, ok := ch.(ui.Col); ok {
			t.Fatalf("trailing tool carries pooled gallery: %+v", ch)
		}
	}
}

func TestToolDetailViewShowsFullRecord(t *testing.T) {
	app := testApp()
	app.detailToolID = "c1"
	app.model.Entries = []Entry{{Kind: EntryTool, ID: "c1", Tool: &Tool{
		ID: "c1", Name: "bash", Title: "Run tests", Status: "completed", Target: "go test ./...",
		TargetKind: "command", Output: "ok\n", Diff: "@@ -1 +1 @@\n-a\n+b\n", DiffPath: "a.go",
		Exit: 2, HasExit: true, TookMs: 40,
	}}}
	view := app.detailNodeLocked()
	if view == nil {
		t.Fatal("detail view missing")
	}
	var raw strings.Builder
	var walkEl func(el tern.Element)
	walkEl = func(el tern.Element) {
		if el == nil {
			return
		}
		n := el.Node()
		for _, v := range n.Props {
			if txt, ok := v.(string); ok {
				raw.WriteString(txt + "\n")
			}
		}
		for _, c := range n.Children {
			walkEl(c)
		}
		for _, c := range n.Slots {
			walkEl(c)
		}
	}
	walkEl(view)
	for _, want := range []string{"Run tests", "go test ./...", "exit 2", "ok", "@@ -1 +1 @@"} {
		if !strings.Contains(raw.String(), want) {
			t.Fatalf("detail view missing %q: %s", want, raw.String())
		}
	}
}

func TestToolDetailClosesWhenToolGone(t *testing.T) {
	app := testApp()
	app.detailToolID = "missing"
	if app.detailNodeLocked() != nil {
		t.Fatal("detail view for a missing tool")
	}
}

func TestToolDetailActionRoutes(t *testing.T) {
	var opened string
	h := handlers{openDetail: func(id string) { opened = id }, approve: func(string, string, string) {}}
	el := entryNode(0, Entry{Kind: EntryTool, ID: "c1", Tool: &Tool{ID: "c1", Name: "bash"}}, h, "")
	tool, ok := el.(ui.Tool)
	if !ok {
		t.Fatalf("element = %T", el)
	}
	act := tool.OnAction["detail"]
	if act == nil {
		t.Fatalf("actions = %v, want detail", tool.OnAction)
	}
	act(&tern.Action{Act: "detail"})
	if opened != "c1" {
		t.Fatalf("opened = %q", opened)
	}
}
