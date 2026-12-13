package ui

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
)

func TestTruncateAndTailRuneSafe(t *testing.T) {
	if got := truncateRunes("a😀b😀c", 3); got != "a😀b" {
		t.Fatalf("truncateRunes = %q", got)
	}
	if got := truncateRunes("short", 20); got != "short" {
		t.Fatalf("truncateRunes short = %q", got)
	}
	// A 5-byte tail of "ab😀cd" (a,b=2B, emoji=4B,c,d) lands
	// mid-emoji and backs off to the next rune; 6 bytes keeps it.
	if got := tailBytes("ab😀cd", 5); got != "cd" {
		t.Fatalf("tailBytes(5) = %q, want %q", got, "cd")
	}
	if got := tailBytes("ab😀cd", 6); got != "😀cd" {
		t.Fatalf("tailBytes(6) = %q, want %q", got, "😀cd")
	}
	if got := tailBytes("abc", 10); got != "abc" {
		t.Fatalf("tailBytes short = %q", got)
	}
}

func TestUTF16Conversions(t *testing.T) {
	s := "a😀b" // runes: a, 😀, b — UTF-16 units: 1 + 2 + 1
	if got := utf16Len(s); got != 4 {
		t.Fatalf("utf16Len = %d, want 4", got)
	}
	for runeIdx, want := range map[int]int{0: 0, 1: 1, 2: 3, 3: 4, 9: 4} {
		if got := utf16Offset(s, runeIdx); got != want {
			t.Fatalf("utf16Offset(%d) = %d, want %d", runeIdx, got, want)
		}
	}
	for u16, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 4: 3, 99: 3} {
		if got := runeIndexAtUTF16(s, u16); got != want {
			t.Fatalf("runeIndexAtUTF16(%d) = %d, want %d", u16, got, want)
		}
	}
}

func TestSpliceUTF16(t *testing.T) {
	if got := spliceUTF16("hello", 5, 5, " 😀"); got != "hello 😀" {
		t.Fatalf("insert = %q", got)
	}
	if got := spliceUTF16("hello world", 6, 11, "😀"); got != "hello 😀" {
		t.Fatalf("replace = %q", got)
	}
	// Caret-click edit: empty insertion over an empty range keeps text.
	if got := spliceUTF16("a😀b", 3, 3, ""); got != "a😀b" {
		t.Fatalf("caret click = %q, want unchanged", got)
	}
	if got := spliceUTF16("a😀b", 1, 3, "x"); got != "axb" {
		t.Fatalf("replace emoji = %q", got)
	}
}

func TestApplyEditSplicesAndGuardsLen(t *testing.T) {
	app := testApp()
	app.model.SetDraft("hello world")
	app.model.Cursor = 11
	// Replace "world" (UTF-16 6..11) with "😀".
	if err := app.handle(&tern.Edit{From: 6, To: 11, Text: "😀", Cursor: 9, Len: 11}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	draft, cursor := app.model.Draft, app.model.Cursor
	app.mu.Unlock()
	if draft != "hello 😀" {
		t.Fatalf("draft = %q, want %q", draft, "hello 😀")
	}
	if cursor != 7 { // rune index just past the emoji
		t.Fatalf("cursor = %d runes, want 7", cursor)
	}
	// Stale Len (text Tern saw differs from ours) must be ignored.
	if err := app.handle(&tern.Edit{From: 0, To: 0, Text: "junk", Cursor: 4, Len: 3}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	draft = app.model.Draft
	app.mu.Unlock()
	if draft != "hello 😀" {
		t.Fatalf("draft after stale edit = %q, want unchanged", draft)
	}
}

func TestUndoStackRestoresSteps(t *testing.T) {
	app := testApp()
	app.model.SetDraft("one")
	app.mu.Lock()
	app.pushUndoLocked()
	app.model.Insert(" two")
	app.pushUndoLocked()
	app.model.SetDraft("")
	app.mu.Unlock()
	// One undo restores the pre-clear draft.
	if err := app.handle(&tern.Undo{}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	got := app.model.Draft
	app.mu.Unlock()
	if got != "one two" {
		t.Fatalf("after undo = %q, want %q", got, "one two")
	}
	if err := app.handle(&tern.Undo{}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	got = app.model.Draft
	app.mu.Unlock()
	if got != "one" {
		t.Fatalf("after second undo = %q, want %q", got, "one")
	}
	// Empty stack: undo is a no-op, not a restore of stale text.
	if err := app.handle(&tern.Undo{}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	got = app.model.Draft
	app.mu.Unlock()
	if got != "one" {
		t.Fatalf("after empty undo = %q, want %q", got, "one")
	}
}
