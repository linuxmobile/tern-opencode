package ui

import (
	"context"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

func TestShiftEnterInsertsNewline(t *testing.T) {
	app := testApp()
	app.model.SetDraft("hi")
	if err := app.onKey(tern.Key{Name: "enter", Shift: true}); err != nil {
		t.Fatal(err)
	}
	if app.model.Draft != "hi\n" || app.model.Cursor != 3 {
		t.Fatalf("draft = %q cursor %d, want a new line at the caret", app.model.Draft, app.model.Cursor)
	}
}

func TestWordEditing(t *testing.T) {
	m := &Model{}
	m.SetDraft("alpha beta/gamma")
	m.WordLeft()
	if m.Cursor != 11 {
		t.Fatalf("word left = %d, want 11", m.Cursor)
	}
	m.WordLeft()
	if m.Cursor != 6 {
		t.Fatalf("second word left = %d, want 6", m.Cursor)
	}
	m.WordRight()
	if m.Cursor != 10 {
		t.Fatalf("word right = %d, want 10", m.Cursor)
	}
	m.DeleteWordBackward()
	if m.Draft != "alpha /gamma" || m.Cursor != 6 {
		t.Fatalf("delete word = %q cursor %d", m.Draft, m.Cursor)
	}
	m.DeleteWordForward()
	if m.Draft != "alpha " || m.Cursor != 6 {
		t.Fatalf("delete forward word = %q cursor %d", m.Draft, m.Cursor)
	}
	m.DeleteWordBackward()
	if m.Draft != "" || m.Cursor != 0 {
		t.Fatalf("final delete word = %q cursor %d", m.Draft, m.Cursor)
	}
	m.SetDraft("one two")
	m.Cursor = 0
	m.DeleteWordForward()
	if m.Draft != " two" {
		t.Fatalf("delete forward = %q", m.Draft)
	}
}

func TestCtrlAndAltKeysEditWords(t *testing.T) {
	app := testApp()
	app.model.SetDraft("hello world")
	for _, k := range []tern.Key{
		{Name: "backspace", Ctrl: true},
		{Name: "backspace", Ctrl: true},
	} {
		if err := app.onKey(k); err != nil {
			t.Fatal(err)
		}
	}
	if app.model.Draft != "" {
		t.Fatalf("ctrl+backspace draft = %q", app.model.Draft)
	}
	app.model.SetDraft("one two three")
	if err := app.onKey(tern.Key{Name: "left", Ctrl: true}); err != nil {
		t.Fatal(err)
	}
	if app.model.Cursor != len([]rune("one two ")) {
		t.Fatalf("ctrl+left cursor = %d", app.model.Cursor)
	}
	if err := app.onKey(tern.Key{Name: "backspace", Alt: true}); err != nil {
		t.Fatal(err)
	}
	if app.model.Draft != "one three" {
		t.Fatalf("alt+backspace draft = %q", app.model.Draft)
	}
	if err := app.onKey(tern.Key{Name: "home", Ctrl: true}); err != nil {
		t.Fatal(err)
	}
	if app.model.Cursor != 0 {
		t.Fatalf("ctrl+home cursor = %d", app.model.Cursor)
	}
	if err := app.onKey(tern.Key{Name: "end", Ctrl: true}); err != nil {
		t.Fatal(err)
	}
	if app.model.Cursor != len([]rune(app.model.Draft)) {
		t.Fatalf("ctrl+end cursor = %d", app.model.Cursor)
	}
}

func TestEditMismatchKeepsDraft(t *testing.T) {
	app := testApp()
	app.model.SetDraft("abc")
	if err := app.handle(&tern.Edit{ID: composerID, From: 0, To: 0, Text: "x", Cursor: 1, Len: 99}); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	draft := app.model.Draft
	app.mu.Unlock()
	if draft != "abc" {
		t.Fatalf("draft = %q, want the model text kept", draft)
	}
}

func TestApplyConfigStoresChoices(t *testing.T) {
	m := &Model{}
	applyConfigTo(m, []acp.ConfigOption{{
		ID: "model", CurrentValue: "p/m",
		Options: []acp.OptionItem{{Value: "p/m", Name: "Pretty"}, {Value: "p/x"}},
	}})
	if len(m.ModelOpts) != 2 || m.ModelOpts[0].Label != "Pretty" || m.ModelOpts[1].Label != "x" || m.ModelOpts[1].Detail != "p" {
		t.Fatalf("ModelOpts = %+v", m.ModelOpts)
	}
	applyConfigTo(m, []acp.ConfigOption{{
		ID: "model", CurrentValue: "agg/subq",
		Options: []acp.OptionItem{{Value: "agg/subq", Name: "OpenCode Go / SubQ Savant 1.4 Free"}},
	}})
	got := m.ModelOpts[0]
	if got.Label != "SubQ Savant 1.4 Free" || got.Detail != "OpenCode Go · Free" {
		t.Fatalf("shortened choice = %+v", got)
	}
}

func TestModeChoicesHaveNoDetail(t *testing.T) {
	m := &Model{}
	applyConfigTo(m, []acp.ConfigOption{{
		ID: "mode", CurrentValue: "build",
		Options: []acp.OptionItem{
			{Value: "build", Name: "Build", Description: "The default agent. Executes tools based on configured permissions — a very long description that must not widen the popup."},
			{Value: "plan", Name: "Plan", Description: "Read-only agent for exploring the codebase and planning work before implementation."},
		},
	}})
	if len(m.ModeOpts) != 2 || m.ModeOpts[0].Detail != "" || m.ModeOpts[1].Detail != "" {
		t.Fatalf("ModeOpts = %+v", m.ModeOpts)
	}
}

func TestEnsureSessionExisting(t *testing.T) {
	app := testApp()
	app.setSession("ses_1")
	// A nil client is safe while a session already exists.
	sid, err := app.ensureSession(context.Background(), nil)
	if err != nil || sid != "ses_1" {
		t.Fatalf("ensureSession = %q,%v", sid, err)
	}
}

func TestSendBarButton(t *testing.T) {
	var sent, stopped bool
	h := handlers{sendNow: func() { sent = true }, stopTurn: func() { stopped = true }}

	working, ok := sendBarButton(&Model{Working: true, Draft: "x"}, true, h).(ui.Button)
	if !ok || working.Icon != ui.IconStop || !working.Disabled.IsZero() {
		t.Fatalf("working button = %+v", working)
	}
	working.Common.OnClick(&tern.Action{})
	if !stopped {
		t.Fatal("working button did not stop the turn")
	}

	empty, ok := sendBarButton(&Model{}, true, h).(ui.Kbd)
	if !ok || len(empty.Keys) != 1 || empty.Keys[0] != "enter" || empty.Tone != ui.ToneMuted || empty.OnClick != nil {
		t.Fatalf("empty button = %+v", empty)
	}
	ready, ok := sendBarButton(&Model{Draft: "hi"}, true, h).(ui.Kbd)
	if !ok || len(ready.Keys) != 1 || ready.Keys[0] != "enter" || ready.Tone != "" || ready.OnClick == nil {
		t.Fatalf("ready button = %+v", ready)
	}
	ready.Common.OnClick(&tern.Action{})
	if !sent {
		t.Fatal("ready button did not send")
	}
	notReady, ok := sendBarButton(&Model{Draft: "hi"}, false, h).(ui.Kbd)
	if !ok || notReady.Tone != ui.ToneMuted || notReady.OnClick != nil {
		t.Fatal("button enabled while not sendable")
	}
}

func TestBarNodeSelects(t *testing.T) {
	h := handlers{plusPick: func(string) {}, setModel: func(string) {}, setMode: func(string) {}}
	m := &Model{Model: "p/m", Mode: "build", ModelOpts: []configChoice{{Value: "p/m", Label: "Pretty"}}, ModeOpts: []configChoice{{Value: "build", Label: "Build"}}}
	row, ok := barNode(m, h, true).(ui.Row)
	if !ok {
		t.Fatalf("bar node type %T", barNode(m, h, true))
	}
	var selects int
	modelBtn, modeBtn := false, false
	for _, c := range row.Children {
		if _, ok := c.(ui.Select); ok {
			selects++
		}
		if rw, ok := c.(ui.Row); ok && rw.Key == "omp.composer.model" {
			modelBtn = true
		}
		if b, ok := c.(ui.Button); ok && b.Key == "omp.composer.mode" {
			modeBtn = true
		}
		if mm, ok := c.(ui.Menu); ok && mm.Key == "omp.composer.mode" {
			modeBtn = true
		}
	}
	if selects != 0 || !modelBtn || !modeBtn {
		t.Fatalf("selects = %d modelBtn=%v modeBtn=%v (native buttons expected, no Select elements)", selects, modelBtn, modeBtn)
	}
	// Without options the model falls back to a clickable badge; plus is a button.
	if mm, ok := row.Children[0].(ui.Menu); !ok || mm.Key != "bar-plus" || mm.Icon != ui.IconPlus {
		t.Fatalf("plus child = %T %+v", row.Children[0], row.Children[0])
	}
	row = barNode(&Model{}, h, true).(ui.Row)
	selects = 0
	badges := 0
	for _, c := range row.Children {
		if _, ok := c.(ui.Select); ok {
			selects++
		}
		if b, ok := c.(ui.Badge); ok && b.Text != "" {
			badges++
		}
	}
	if selects != 0 {
		t.Fatalf("fallback selects = %d want 0", selects)
	}
	if badges != 1 {
		t.Fatalf("fallback badges = %d want model placeholder badge (mode is a button)", badges)
	}
}

func TestPlusActionInserts(t *testing.T) {
	app := testApp()
	app.model.SetDraft("hi")
	app.plusAction("commands")
	if app.model.Draft != "hi/" {
		t.Fatalf("draft = %q", app.model.Draft)
	}
	app.plusAction("shell")
	if app.model.Draft != "hi/!" {
		t.Fatalf("draft = %q", app.model.Draft)
	}
}
