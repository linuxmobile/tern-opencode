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
