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

func TestToolMediaRendersImageNode(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "completed", Target: "/tmp/shot.png", TargetKind: "path", Output: "Image read successfully", Media: []entryAttachment{{Name: "shot.png", Mime: "image/png", Blob: "deadbeef"}}}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}, openDetail: func(string) {}}
	el := entryNode(0, Entry{Kind: EntryTool, ID: "c1", Tool: tool}, h)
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
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}, openDetail: func(string) {}}
	el := entryNode(0, Entry{Kind: EntryTool, ID: "c1", Tool: tool}, h)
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

func TestTranscriptGalleryGroupsToolMedia(t *testing.T) {
	tool := &Tool{ID: "c1", Name: "read", Status: "completed", Media: []entryAttachment{{Name: "shot.png", Mime: "image/png", Blob: "deadbeef"}}}
	m := &Model{Entries: []Entry{
		{Kind: EntryTool, ID: "c1", Tool: tool},
		{Kind: EntryReply, Text: "seen it"},
	}}
	h := handlers{approve: func(string, string, string) {}, openChild: func(string) {}, openDetail: func(string) {}}
	nodes := transcript(m, h)
	if len(nodes) != 2 {
		t.Fatalf("nodes = %+v, want tool + reply", nodes)
	}
	msg, ok := nodes[1].(ui.Message)
	if !ok || len(msg.Children) != 2 {
		t.Fatalf("reply = %T %+v, want gallery + body", nodes[1], nodes[1])
	}
	gallery, ok := msg.Children[0].(ui.Col)
	if !ok || gallery.Role != "omp.reads" {
		t.Fatalf("first reply child = %T %+v, want omp.reads gallery", msg.Children[0], msg.Children[0])
	}
	if len(gallery.Children) != 1 {
		t.Fatalf("gallery children = %+v, want images row", gallery.Children)
	}
	row, ok := gallery.Children[0].(ui.Row)
	if !ok || len(row.Children) != 1 {
		t.Fatalf("images row = %+v", gallery.Children[0])
	}
	if _, ok := row.Children[0].(ui.Image); !ok {
		t.Fatalf("gallery picture = %T, want ui.Image", row.Children[0])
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
