package ui

import (
	"reflect"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func renderOps(t *testing.T, m *Model) []tern.Op {
	t.Helper()
	view := render(m, nil, nil, nil, true, handlers{}, nil)
	r := tern.NewReconciler("s1")
	ops, err := r.Diff(view)
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

func freshModel(m *Model) *Model {
	c := *m
	c.Entries = append([]Entry(nil), m.Entries...)
	c.entriesSeq = 0
	c.transcriptCache = nil
	c.transcriptSeq = 0
	c.frozenCache = nil
	c.frozenSeq = 0
	c.dirtyFrom = 0
	c.tailLen = 0
	c.tailAt = 0
	c.tailSeen = nil
	return &c
}

func TestIncrementalTranscriptMatchesFull(t *testing.T) {
	m := &Model{Dir: "/tmp/ws"}
	for i := 0; i < 4; i++ {
		m.AddUser("question "+string(rune('a'+i)), nil)
		m.Entries = append(m.Entries, Entry{Kind: EntryTool, ID: "t" + string(rune('a'+i)), Tool: &Tool{
			ID: "t" + string(rune('a'+i)), Name: "read", Status: "completed", Target: "a.go", TargetKind: "path",
			Media: []entryAttachment{{Name: "x.png", Mime: "image/png", Blob: "b"}},
		}})
		m.Entries = append(m.Entries, Entry{Kind: EntryReply, ID: "same", Text: "dup"})
	}
	m.AddNotice("note")
	m.Entries = append(m.Entries, Entry{Kind: EntryReply, ID: "stream", Text: "start ", Streaming: true})

	if got, want := renderOps(t, m), renderOps(t, freshModel(m)); !reflect.DeepEqual(got, want) {
		t.Fatal("warm cache diverges from full rebuild")
	}
	first := frozenTranscript(m, handlers{})[0]
	for _, chunk := range []string{"one ", "two ", "```\ncode\n```"} {
		m.AppendChunk(EntryReply, "stream", chunk)
		if got, want := renderOps(t, m), renderOps(t, freshModel(m)); !reflect.DeepEqual(got, want) {
			t.Fatalf("after %q incremental diverges from full rebuild", chunk)
		}
		if got := frozenTranscript(m, handlers{})[0]; got != first {
			t.Fatalf("after %q the prefix memo was rebuilt", chunk)
		}
	}
	m.FinishStreaming()
	if got, want := renderOps(t, m), renderOps(t, freshModel(m)); !reflect.DeepEqual(got, want) {
		t.Fatal("after finish incremental diverges")
	}
}

func TestClearDropsTranscript(t *testing.T) {
	app := testApp()
	app.model.AddUser("hi", nil)
	if nodes := frozenTranscript(&app.model, handlers{}); len(nodes) != 1 {
		t.Fatalf("warm nodes = %d", len(nodes))
	}
	if err := app.runLocal("clear", ""); err != nil {
		t.Fatal(err)
	}
	nodes := frozenTranscript(&app.model, handlers{})
	if len(nodes) != 1 {
		t.Fatalf("after /clear nodes = %d, want the welcome node only", len(nodes))
	}
	if _, ok := nodes[0].(ui.Card); !ok {
		t.Fatalf("after /clear first node = %T, want the welcome card", nodes[0])
	}
}
