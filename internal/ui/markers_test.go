package ui

import (
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestChatPartMarkers(t *testing.T) {
	h := handlers{}
	user := entryNode(0, Entry{Kind: EntryUser, Text: "hi"}, h, "").(ui.Message)
	if user.Props["chatPart"] != "prompt" {
		t.Fatalf("user chatPart = %v", user.Props)
	}
	reply := entryNode(1, Entry{Kind: EntryReply, Text: "hello"}, h, "").(ui.Message)
	if reply.Props["chatPart"] != "reply" || reply.Props["interrupted"] != nil {
		t.Fatalf("reply props = %v", reply.Props)
	}
	cancelled := entryNode(2, Entry{Kind: EntryReply, Text: "partial", Interrupted: true}, h, "").(ui.Message)
	if cancelled.Props["interrupted"] != true {
		t.Fatalf("cancelled reply props = %v", cancelled.Props)
	}
	notice := entryNode(3, Entry{Kind: EntryNotice, Text: "note"}, h, "").(ui.Text)
	if notice.Props["chatPart"] != "notice" {
		t.Fatalf("notice props = %v", notice.Props)
	}
	command := entryNode(4, Entry{Kind: EntryCommand, Title: "/help", Text: "x"}, h, "").(ui.Card)
	if command.Props["chatPart"] != "note" {
		t.Fatalf("command props = %v", command.Props)
	}
	welcome := welcomeNode(&Model{Dir: "/tmp"}, h).(ui.Card)
	if welcome.Props["chatPart"] != "welcome" {
		t.Fatalf("welcome props = %v", welcome.Props)
	}
}

func TestThoughtIsSectionInReply(t *testing.T) {
	h := handlers{}
	live := entryNode(0, Entry{Kind: EntryThought, Text: "**Checking** the cache", Streaming: true}, h, "/tmp/ws").(ui.Col)
	if live.Props["chatPart"] != "reply" || len(live.Children) != 2 {
		t.Fatalf("thought wrapper = %+v", live)
	}
	head, ok := live.Children[0].(ui.Button)
	if !ok || head.Key != "head" || head.Role != "topencode.thinking.head" || head.Icon != ui.IconChev {
		t.Fatalf("thought head = %T %+v", live.Children[0], live.Children[0])
	}
	section, ok := live.Children[1].(ui.Section)
	if !ok {
		t.Fatalf("thought body = %T", live.Children[1])
	}
	if section.Role != "topencode.thinking" || section.Props["chatPart"] != "thought" || section.Props["live"] != true {
		t.Fatalf("section = %+v props=%v", section, section.Props)
	}
	if section.Collapsible {
		t.Fatal("thought section should fold through the app, not Tern's local state")
	}
	md, ok := section.Children[0].(ui.Md)
	if !ok || !md.Stream || md.Cwd != "/tmp/ws" {
		t.Fatalf("thought body child = %T %+v", section.Children[0], section.Children[0])
	}

	done := entryNode(1, Entry{Kind: EntryThought, Text: "settled"}, h, "").(ui.Col)
	section = done.Children[1].(ui.Section)
	if section.Props["live"] != nil {
		t.Fatalf("settled thought live = %v", section.Props)
	}
	if md := section.Children[0].(ui.Md); md.Stream {
		t.Fatal("settled thought md still streams")
	}
}

func TestThoughtToggleHidesBody(t *testing.T) {
	h := handlers{thoughtOpen: map[string]bool{"t-m1": false}}
	closed := entryNode(0, Entry{Kind: EntryThought, ID: "m1", Text: "hidden"}, h, "").(ui.Col)
	if len(closed.Children) != 1 {
		t.Fatalf("closed thought children = %+v, want only the head", closed.Children)
	}
	head, ok := closed.Children[0].(ui.Button)
	if !ok || head.Icon != ui.IconChevR {
		t.Fatalf("closed head = %T %+v, want the right chevron", closed.Children[0], closed.Children[0])
	}
	open := entryNode(0, Entry{Kind: EntryThought, ID: "m1", Text: "shown"}, handlers{}, "").(ui.Col)
	if len(open.Children) != 2 {
		t.Fatalf("open thought children = %+v, want head and body", open.Children)
	}
	if _, ok := open.Children[1].(ui.Section); !ok {
		t.Fatalf("open body = %T, want a section", open.Children[1])
	}
}

func TestEntryTiming(t *testing.T) {
	m := &Model{}
	m.AppendChunk(EntryThought, "m1", "thinking")
	m.AppendChunk(EntryReply, "m1", "answer")
	m.FinishStreaming()
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %+v", m.Entries)
	}
	thought, reply := m.Entries[0], m.Entries[1]
	if thought.StartedMs == 0 || thought.FinishedMs < thought.StartedMs {
		t.Fatalf("thought timing = %+v", thought)
	}
	if reply.FinishedMs < reply.StartedMs || reply.StartedMs == 0 {
		t.Fatalf("reply timing = %+v", reply)
	}

	node := entryNode(0, thought, handlers{}, "").(ui.Col)
	if node.Props["at"] != thought.StartedMs {
		t.Fatalf("wrapper at = %v", node.Props)
	}
	section := node.Children[1].(ui.Section)
	took, ok := section.Props["took"].(int64)
	if !ok || took != thought.FinishedMs-thought.StartedMs {
		t.Fatalf("section took = %v", section.Props)
	}
}

func TestStreamingTailFinishesAcrossKinds(t *testing.T) {
	m := &Model{}
	m.AppendChunk(EntryReply, "m1", "first segment")
	m.ApplyTool(acp.UpdateBody{Kind: "tool_call", ToolCallID: "t1", Name: "bash", Status: "in_progress"})
	if m.Entries[0].Streaming {
		t.Fatal("reply segment still streaming after tool began")
	}
	if m.Entries[0].FinishedMs < m.Entries[0].StartedMs {
		t.Fatalf("reply timing = %+v", m.Entries[0])
	}
	m.AppendChunk(EntryReply, "m2", "second segment")
	m.FinishStreaming()
	if m.Entries[2].Streaming {
		t.Fatal("final reply still streaming after FinishStreaming")
	}
	// A user entry bounds the scan: nothing before it is touched.
	m2 := &Model{}
	m2.AppendChunk(EntryReply, "x", "old")
	m2.AddUser("next prompt", nil)
	m2.AppendChunk(EntryReply, "y", "new")
	m2.FinishStreaming()
	if m2.Entries[0].Streaming {
		t.Fatal("pre-user reply finished by later FinishStreaming")
	}
}

func TestFinishStreamingAfterReplay(t *testing.T) {
	m := &Model{}
	m.AddUser("q", nil)
	m.AppendChunk(EntryReply, "a", "first segment")
	m.ApplyTool(acp.UpdateBody{Kind: "tool_call", ToolCallID: "t1", Name: "bash", Status: "completed"})
	m.AppendChunk(EntryReply, "b", "final segment")
	if !m.Entries[len(m.Entries)-1].Streaming {
		t.Fatal("setup: final replay reply should be streaming")
	}
	m.FinishStreaming()
	for i, e := range m.Entries {
		if e.Streaming {
			t.Fatalf("entry %d (%s) still streaming after FinishStreaming", i, e.Kind)
		}
	}
}

func TestMergeReplayEntries(t *testing.T) {
	current := []Entry{
		{Kind: EntryUser, Text: "q1"},
		{Kind: EntryReply, Text: "a1"},
	}
	appended := []Entry{
		{Kind: EntryUser, Text: "q1"},
		{Kind: EntryReply, Text: "a1"},
		{Kind: EntryUser, Text: "q2"},
		{Kind: EntryReply, Text: "a2"},
	}
	got := mergeReplayEntries(current, appended)
	if len(got) != 4 || got[3].Text != "a2" {
		t.Fatalf("append merge = %+v", got)
	}
	diverged := []Entry{
		{Kind: EntryUser, Text: "different"},
		{Kind: EntryReply, Text: "a1"},
	}
	got = mergeReplayEntries(current, diverged)
	if len(got) != 2 || got[0].Text != "different" {
		t.Fatalf("diverged merge = %+v", got)
	}
	shorter := []Entry{{Kind: EntryUser, Text: "q1"}}
	got = mergeReplayEntries(current, shorter)
	if len(got) != 1 {
		t.Fatalf("shorter replay = %+v", got)
	}
	liveTool := []Entry{{Kind: EntryTool, Tool: &Tool{ID: "t1", Status: "in_progress"}}}
	replayedTool := []Entry{{Kind: EntryTool, Tool: &Tool{ID: "t1", Status: "completed", Output: "done"}}}
	got = mergeReplayEntries(liveTool, replayedTool)
	if len(got) != 1 || got[0].Tool.Status != "completed" || got[0].Tool.Output != "done" {
		t.Fatalf("tool replay merge = %+v", got)
	}
}

func TestComposerPartMarkers(t *testing.T) {
	m := &Model{Dir: "/tmp/ws", Mode: "build", Model: "p/m", Effort: "high", ContextUsed: 5, ContextSize: 100,
		ModelOpts:  []configChoice{{Value: "p/m", Label: "m"}},
		ModeOpts:   []configChoice{{Value: "build", Label: "build"}},
		EffortOpts: []configChoice{{Value: "high", Label: "high"}},
	}
	h := handlers{setModel: func(string) {}, setMode: func(string) {}}
	parts := map[string]any{}
	for _, child := range barNode(m, h, true).(ui.Row).Children {
		if sel, ok := child.(ui.Select); ok {
			parts[sel.Key] = sel.Props["composerPart"]
		}
		if btn, ok := child.(ui.Button); ok {
			parts[btn.Key] = btn.Props["composerPart"]
		}
		if mm, ok := child.(ui.Menu); ok {
			parts[mm.Key] = mm.Props["composerPart"]
		}
		if rw, ok := child.(ui.Row); ok {
			parts[rw.Key] = rw.Props["composerPart"]
			for _, sub := range rw.Children {
				ef, ok := sub.(ui.Effort)
				if !ok {
					continue
				}
				if ef.Level != ui.EffortHigh || len(ef.Levels) != 1 || ef.Levels[0] != ui.EffortHigh {
					t.Fatalf("effort = %q levels %v, want high", ef.Level, ef.Levels)
				}
			}
		}
	}
	if parts["omp.composer.model"] != "model" {
		t.Fatalf("bar parts = %v, want model marker on the model button", parts)
	}
	if parts["omp.composer.mode"] != "extras" {
		t.Fatalf("mode part = %v, want extras (foldable at narrow widths)", parts["omp.composer.mode"])
	}
	meter := contextMeter(m).(ui.Meter)
	if meter.Props["composerPart"] != "usage" {
		t.Fatalf("meter props = %v", meter.Props)
	}
	staged := composerNode(m, true, []stagedAttachment{{Name: "a.png", Mime: "image/png", Data: []byte("x")}}, h, false, false).(ui.Col)
	row := staged.Children[0].(ui.Row)
	if row.Props["composerPart"] != "attachments" {
		t.Fatalf("staged props = %v", row.Props)
	}
	asking := composerNode(m, true, nil, h, true, false).(ui.Col)
	if asking.Props["composerPart"] != "composer" || asking.Props["ask"] != true {
		t.Fatalf("ask composer props = %v", asking.Props)
	}
}

func TestContextMeterShowsUsedOverWindow(t *testing.T) {
	meter, ok := contextMeter(&Model{ContextUsed: 242_000, ContextSize: 4_194_304}).(ui.Meter)
	if !ok {
		t.Fatal("context meter missing with usage")
	}
	if got := meter.Label.String(); got != "242k" {
		t.Fatalf("meter label = %q, want the used tokens", got)
	}
	if got := meter.Total.String(); got != "/ 4.2M" {
		t.Fatalf("meter total = %q, want the window size", got)
	}
	if contextMeter(&Model{ContextSize: 100}) != nil {
		t.Fatal("meter shows with no usage")
	}
}

func TestQueuedPromptDoesNotEndStreamingReply(t *testing.T) {
	m := &Model{}
	m.AppendChunk(EntryReply, "r1", "one ")
	m.AddQueuedUser("next", nil, "queued-1")
	m.AppendChunk(EntryReply, "r1", "two")
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %+v", m.Entries)
	}
	if m.Entries[0].Text != "one two" || !m.Entries[0].Streaming {
		t.Fatalf("reply = %+v", m.Entries[0])
	}
	if m.Entries[1].Kind != EntryUser || m.Entries[1].ID != "queued-1" {
		t.Fatalf("user = %+v", m.Entries[1])
	}
}

func TestFinishStreamingKeyLeavesOtherEntries(t *testing.T) {
	m := &Model{Entries: []Entry{
		{Kind: EntryThought, ID: "th1", Text: "think", Streaming: true},
		{Kind: EntryReply, ID: "r1", Text: "partial", Streaming: true},
	}}
	m.FinishStreamingKey(EntryReply, "r1", "partial done")
	if len(m.Entries) != 2 {
		t.Fatalf("entries = %+v", m.Entries)
	}
	if m.Entries[0].Text != "think" || !m.Entries[0].Streaming {
		t.Fatalf("thought = %+v", m.Entries[0])
	}
	if m.Entries[1].Text != "partial done" || m.Entries[1].Streaming {
		t.Fatalf("reply = %+v", m.Entries[1])
	}
}
