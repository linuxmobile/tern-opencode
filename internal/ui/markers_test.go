package ui

import (
	"strings"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestReplyHidesBackgroundWait(t *testing.T) {
	m := &Model{}
	m.AppendChunk(EntryReply, "m1", "Done.\n\n<background-")
	m.AppendChunk(EntryReply, "m1", "wait>\n</background-wait>")
	msg := entryNode(0, m.Entries[0], handlers{}, "").(ui.Message)
	md, ok := msg.Children[0].(ui.Md)
	if !ok {
		t.Fatalf("reply body = %T", msg.Children[0])
	}
	if md.Text != "Done." {
		t.Fatalf("reply text = %q, want the marker hidden", md.Text)
	}
}

func TestStripBackgroundWait(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		streaming bool
		want      string
	}{
		{"plain", "plain reply", false, "plain reply"},
		{"full marker", "done\n\n<background-wait>\n</background-wait>", false, "done"},
		{"marker only", "\n\n<background-wait>\n</background-wait>", false, ""},
		{"split while streaming", "done\n\n<background-", true, "done"},
		{"closing split while streaming", "done</background-wai", true, "done"},
		{"partial settled stays", "done\n\n<background-", false, "done\n\n<background-"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripBackgroundWait(tc.text, tc.streaming); got != tc.want {
				t.Fatalf("stripBackgroundWait(%q, %v) = %q, want %q", tc.text, tc.streaming, got, tc.want)
			}
		})
	}
}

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
	if cancelled.Props["interrupted"] != true || cancelled.Status != "Interrupted" {
		t.Fatalf("cancelled reply props = %v status = %q", cancelled.Props, cancelled.Status)
	}
	if reply.Status != "" {
		t.Fatalf("plain reply status = %q, want empty", reply.Status)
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

func TestThoughtBodyIsPlainMarkdown(t *testing.T) {
	h := handlers{thoughtOpen: map[string]bool{"t0": true}}
	live := entryNode(0, Entry{Kind: EntryThought, Text: "**Checking** the cache\nmore detail", Streaming: true}, h, "/tmp/ws").(ui.Col)
	if live.Props["chatPart"] != "reply" || len(live.Children) != 2 {
		t.Fatalf("thought wrapper = %+v", live)
	}
	head, ok := live.Children[0].(ui.Button)
	if !ok || head.Key != "head" || head.Role != "topencode.thinking.head" || head.Icon != ui.IconChev {
		t.Fatalf("thought head = %T %+v", live.Children[0], live.Children[0])
	}
	if head.Text != "Thought \u00b7 **Checking** the cache" {
		t.Fatalf("thought head text = %q, want first-line preview", head.Text)
	}
	body, ok := live.Children[1].(ui.Col)
	if !ok {
		t.Fatalf("thought body = %T", live.Children[1])
	}
	if body.Role != "topencode.thinking" || body.Props["chatPart"] != nil || body.Props["live"] != true {
		t.Fatalf("body = %+v props=%v", body, body.Props)
	}
	md, ok := body.Children[0].(ui.Md)
	if !ok || !md.Stream || md.Cwd != "/tmp/ws" {
		t.Fatalf("thought body child = %T %+v", body.Children[0], body.Children[0])
	}

	doneH := handlers{thoughtOpen: map[string]bool{"t1": true}}
	done := entryNode(1, Entry{Kind: EntryThought, Text: "settled"}, doneH, "").(ui.Col)
	body = done.Children[1].(ui.Col)
	if body.Props["live"] != nil {
		t.Fatalf("settled thought live = %v", body.Props)
	}
	if md := body.Children[0].(ui.Md); md.Stream {
		t.Fatal("settled thought md still streams")
	}
}

func TestThoughtFoldsByDefault(t *testing.T) {
	closed := entryNode(0, Entry{Kind: EntryThought, ID: "m1", Text: "first line\nsecond line"}, handlers{}, "").(ui.Col)
	if len(closed.Children) != 1 {
		t.Fatalf("default thought children = %+v, want only the head", closed.Children)
	}
	head, ok := closed.Children[0].(ui.Button)
	if !ok || head.Icon != ui.IconChevR {
		t.Fatalf("closed head = %T %+v, want the right chevron", closed.Children[0], closed.Children[0])
	}
	if !strings.Contains(head.Text, "first line") || strings.Contains(head.Text, "second line") {
		t.Fatalf("head text = %q, want only the first line preview", head.Text)
	}
	open := entryNode(0, Entry{Kind: EntryThought, ID: "m1", Text: "shown"}, handlers{thoughtOpen: map[string]bool{"t-m1": true}}, "").(ui.Col)
	if len(open.Children) != 2 {
		t.Fatalf("open thought children = %+v, want head and body", open.Children)
	}
	if _, ok := open.Children[1].(ui.Col); !ok {
		t.Fatalf("open body = %T, want the markdown body", open.Children[1])
	}
	hidden := entryNode(0, Entry{Kind: EntryThought, ID: "m1", Text: "hidden"}, handlers{thoughtOpen: map[string]bool{"t-m1": false}}, "").(ui.Col)
	if len(hidden.Children) != 1 {
		t.Fatalf("explicit closed thought children = %+v, want only the head", hidden.Children)
	}
}

func TestToggleThoughtStartsClosed(t *testing.T) {
	app := testApp()
	app.toggleThought("t1")
	if !app.thoughtOpen["t1"] {
		t.Fatal("first toggle must open a default-folded thought")
	}
	app.toggleThought("t1")
	if app.thoughtOpen["t1"] {
		t.Fatal("second toggle must close it again")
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

	node := entryNode(0, thought, handlers{thoughtOpen: map[string]bool{"t-m1": true}}, "").(ui.Col)
	if node.Props["at"] != thought.StartedMs {
		t.Fatalf("wrapper at = %v", node.Props)
	}
	body := node.Children[1].(ui.Col)
	took, ok := body.Props["took"].(int64)
	if !ok || took != thought.FinishedMs-thought.StartedMs {
		t.Fatalf("body took = %v", body.Props)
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
	interruptedReplay := []Entry{
		{Kind: EntryUser, Text: "q1"},
		{Kind: EntryReply, Text: "a1", Interrupted: true},
	}
	got = mergeReplayEntries(current, interruptedReplay)
	if len(got) != 2 || !got[1].Interrupted {
		t.Fatalf("interrupted replay merge = %+v, want retained reply enriched interrupted", got)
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
	if parts["context"] != "usage" {
		t.Fatalf("bar parts = %v, want context button marked usage", parts)
	}
	staged := composerNode(m, true, []stagedAttachment{{Name: "a.png", Mime: "image/png", Data: []byte("x")}}, h, false, false).(ui.Col)
	row := staged.Children[0].(ui.Row)
	if row.Props["composerPart"] != "attachments" {
		t.Fatalf("staged props = %v", row.Props)
	}
	if !row.Wrap || row.Gap != ui.GapSM {
		t.Fatalf("staged row wrap = %v gap = %q, want wrapping with sm gap", row.Wrap, row.Gap)
	}
	asking := composerNode(m, true, nil, h, true, false).(ui.Col)
	if asking.Props["composerPart"] != "composer" || asking.Props["ask"] != true {
		t.Fatalf("ask composer props = %v", asking.Props)
	}
}

func TestContextButtonShowsUsedShare(t *testing.T) {
	btn, ok := contextButton(&Model{ContextUsed: 242_000, ContextSize: 4_194_304}, handlers{}).(ui.Button)
	if !ok {
		t.Fatal("context button missing with usage")
	}
	if btn.Text != "6%" {
		t.Fatalf("button label = %q, want the used share", btn.Text)
	}
	if !strings.Contains(btn.Title, "242k of 4.2M") {
		t.Fatalf("button title = %q, want used of window", btn.Title)
	}
	if btn.Icon != ui.IconGauge || btn.Variant != ui.ButtonQuiet {
		t.Fatalf("button = icon %q variant %q, want gauge quiet", btn.Icon, btn.Variant)
	}
	if contextButton(&Model{ContextSize: 100}, handlers{}) != nil {
		t.Fatal("button shows with no usage")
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
