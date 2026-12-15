package ui

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
)

func TestActiveCompletionRanges(t *testing.T) {
	m := &Model{}
	m.SetDraft("hi 😀 @src/ma")
	c, ok := activeCompletion(m)
	if !ok || c.kind != "file" || c.query != "src/ma" {
		t.Fatalf("completion = %+v ok=%v", c, ok)
	}
	// UTF-16: "hi " 3 + emoji 2 + " @" … query starts after the @.
	if c.from != 7 || c.to != 13 {
		t.Fatalf("range = [%d,%d], want [7,13]", c.from, c.to)
	}
	m.SetDraft("/cl")
	c, ok = activeCompletion(m)
	if !ok || c.kind != "command" || c.query != "cl" || c.from != 1 || c.to != 3 {
		t.Fatalf("command completion = %+v ok=%v", c, ok)
	}
	m.SetDraft("plain text")
	if _, ok := activeCompletion(m); ok {
		t.Fatal("plain draft must not complete")
	}
}

func TestCompletionKeysMovePickDismiss(t *testing.T) {
	app := testApp()
	app.model.Commands = []string{"clear", "clone", "compact"}
	app.model.SetDraft("/cl")
	// Down moves past the first match (local clear, then clone).
	if !app.handleCompletionKey("down") {
		t.Fatal("down not handled")
	}
	app.mu.Lock()
	sel := app.compSel
	app.mu.Unlock()
	if sel != "clone" {
		t.Fatalf("sel after down = %q, want clone", sel)
	}
	// Escape dismisses until the token changes.
	if !app.handleCompletionKey("escape") {
		t.Fatal("escape not handled")
	}
	if app.handleCompletionKey("down") {
		t.Fatal("dismissed completion must not handle keys")
	}
	app.mu.Lock()
	app.model.Insert("e") // token changes: /cle
	app.mu.Unlock()
	if !app.handleCompletionKey("enter") {
		t.Fatal("enter not handled after token change")
	}
	app.mu.Lock()
	draft := app.model.Draft
	app.mu.Unlock()
	if draft != "/clear " && draft != "/clone " {
		t.Fatalf("draft after pick = %q", draft)
	}
}

func TestEditorDisplaySplicesToken(t *testing.T) {
	m := &Model{Files: []string{"internal/ui/model.go"}}
	m.SetDraft("see @internal/ui/mo")
	text, cursor := editorDisplay(m, handlers{})
	if text != "see @" || cursor != 5 {
		t.Fatalf("display = %q cursor %d, want %q/5", text, cursor, "see @")
	}
	m.SetDraft("/new")
	text, cursor = editorDisplay(m, handlers{})
	if text != "/" || cursor != 1 {
		t.Fatalf("display = %q cursor %d, want %q/1", text, cursor, "/")
	}
	m.SetDraft("/new")
	text, _ = editorDisplay(m, handlers{compDismiss: "command:new:4"})
	if text != "/new" {
		t.Fatalf("dismissed display = %q, want full draft", text)
	}
	m.SetDraft("hello world")
	text, cursor = editorDisplay(m, handlers{})
	if text != "hello world" || cursor != 11 {
		t.Fatalf("plain display = %q cursor %d", text, cursor)
	}
}

func TestSubmitQueuesWhilePrompting(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.mu.Lock()
	app.prompting = true
	app.mu.Unlock()
	app.model.SetDraft("second message")
	if err := app.submit(); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	qlen, drafting := len(app.queue), app.model.Draft
	entries := len(app.model.Entries)
	app.mu.Unlock()
	if qlen != 1 || drafting != "" || entries != 1 {
		t.Fatalf("queue=%d draft=%q entries=%d, want queued+cleared+shown bubble", qlen, drafting, entries)
	}
	// Turn finishes: queue drains, bubble stays as is, still prompting.
	app.finishPrompt("")
	app.mu.Lock()
	qlen = len(app.queue)
	prompting := app.prompting
	var lastText string
	for _, e := range app.model.Entries {
		if e.Kind == EntryUser {
			lastText = e.Text
		}
	}
	app.mu.Unlock()
	users := 0
	for _, e := range app.model.Entries {
		if e.Kind == EntryUser {
			users++
		}
	}
	if qlen != 0 || !prompting || lastText != "second message" || users != 1 {
		t.Fatalf("after drain queue=%d prompting=%v lastUser=%q users=%d", qlen, prompting, lastText, users)
	}
}

func TestSubmitInterruptsWhilePrompting(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.model.AppendChunk(EntryReply, "r1", "partial")
	app.mu.Lock()
	app.prompting = true
	app.mu.Unlock()
	app.model.SetDraft("next")
	if err := app.submit(); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	queued, interrupted := len(app.queue), false
	for _, e := range app.model.Entries {
		if e.Kind == EntryReply && e.Interrupted {
			interrupted = true
		}
	}
	app.mu.Unlock()
	if queued != 1 || !interrupted {
		t.Fatalf("queue=%d interrupted=%v, want the running turn stopped and the prompt queued", queued, interrupted)
	}
}

func TestCtrlEnterQueuesWithoutInterrupting(t *testing.T) {
	app := testApp()
	app.cwd = t.TempDir()
	app.model.AppendChunk(EntryReply, "r1", "partial")
	app.mu.Lock()
	app.prompting = true
	app.mu.Unlock()
	app.model.SetDraft("next")
	if err := app.queueSubmit(); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	queued, interrupted := len(app.queue), false
	for _, e := range app.model.Entries {
		if e.Kind == EntryReply && e.Interrupted {
			interrupted = true
		}
	}
	app.mu.Unlock()
	if queued != 1 || interrupted {
		t.Fatalf("queue=%d interrupted=%v, want only a queued prompt", queued, interrupted)
	}
}

func TestDequeuePrompt(t *testing.T) {
	app := testApp()
	app.mu.Lock()
	app.queue = []queuedPrompt{{text: "a", entryID: "queued-1"}, {text: "b", entryID: "queued-2"}}
	app.model.AddUser("a", nil)
	app.model.Entries[len(app.model.Entries)-1].ID = "queued-1"
	app.mu.Unlock()
	app.dequeuePrompt("queued-1")
	if len(app.queue) != 1 || app.queue[0].text != "b" {
		t.Fatalf("queue = %+v", app.queue)
	}
	if hasEntryID(app.model.Entries, "queued-1") || len(app.model.Entries) != 0 {
		t.Fatalf("entries = %+v", app.model.Entries)
	}
}

func TestTryTypingOpsFallbacks(t *testing.T) {
	app := testApp()
	app.model.SetDraft("/cl")
	// No surface: fast path unavailable.
	if app.tryTypingOps() {
		t.Fatal("typing ops without surface must fall back")
	}
	// Completion not mounted yet (transition): full render mounts it.
	app.compMounted = false
	if app.tryTypingOps() {
		t.Fatal("mount transition must fall back to full render")
	}
	// Picker open owns the surface.
	app.picker = &resumeView{}
	app.compMounted = true
	app.compKind = "command"
	if app.tryTypingOps() {
		t.Fatal("resume picker open must fall back")
	}
}

func TestCompletionTabPicksSelected(t *testing.T) {
	app := testApp()
	app.model.Files = []string{"src/main.go", "src/mail.go"}
	app.model.SetDraft("see @src/ma")
	if err := app.onKey(tern.Key{Name: "tab"}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	draft := app.model.Draft
	app.mu.Unlock()
	if draft != "see @src/main.go " {
		t.Fatalf("draft = %q, want first file picked with trailing space", draft)
	}
}

func TestEditUnderCompletionMapsToDraft(t *testing.T) {
	app := testApp()
	app.model.Files = []string{"src/main.go"}
	app.model.SetDraft("see @src/ma")
	if err := app.handle(&tern.Edit{Len: 5, From: 0, To: 3, Text: "Look", Cursor: 4}); err != nil {
		t.Fatal(err)
	}
	if app.model.Draft != "Look @src/ma" {
		t.Fatalf("before-token edit draft = %q", app.model.Draft)
	}
	app.model.SetDraft(app.model.Draft)
	if err := app.handle(&tern.Edit{Len: 6, From: 6, To: 6, Text: "x", Cursor: 7}); err != nil {
		t.Fatal(err)
	}
	if app.model.Draft != "Look @src/max" {
		t.Fatalf("after-token edit draft = %q", app.model.Draft)
	}
}
