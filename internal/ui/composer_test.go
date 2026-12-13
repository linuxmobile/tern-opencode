package ui

import (
	"context"
	"testing"

	"github.com/linuxmobile/tern-opencode/internal/acp"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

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

func TestSendFieldButton(t *testing.T) {
	working := sendFieldButton(&Model{Working: true, Draft: "x"}, true)
	if working.Act != "stop" {
		t.Fatalf("working button = %+v", working)
	}
	empty := sendFieldButton(&Model{}, true)
	if empty.Act != "send" || empty.Disabled.IsZero() {
		t.Fatalf("empty button = %+v", empty)
	}
	ready := sendFieldButton(&Model{Draft: "hi"}, true)
	if ready.Act != "send" || ready.Variant != ui.ButtonPrimary || !ready.Disabled.IsZero() {
		t.Fatalf("ready button = %+v", ready)
	}
	notReady := sendFieldButton(&Model{Draft: "hi"}, false)
	if notReady.Disabled.IsZero() {
		t.Fatal("button enabled while not sendable")
	}
}

func TestBarNodeSelects(t *testing.T) {
	h := handlers{plusToggle: func() {}, plusPick: func(string) {}, setModel: func(string) {}, setMode: func(string) {}, setEffort: func(string) {}}
	m := &Model{Model: "p/m", Mode: "build", ModelOpts: []configChoice{{Value: "p/m", Label: "Pretty"}}, ModeOpts: []configChoice{{Value: "build", Label: "Build"}}}
	row, ok := barNode(m, h).(ui.Row)
	if !ok {
		t.Fatalf("bar node type %T", barNode(m, h))
	}
	var selects int
	modelBtn := false
	for _, c := range row.Children {
		if _, ok := c.(ui.Select); ok {
			selects++
		}
		if b, ok := c.(ui.Button); ok && b.Key == "omp.composer.model" {
			modelBtn = true
		}
	}
	if selects != 1 || !modelBtn {
		t.Fatalf("selects = %d modelBtn=%v (mode select + model button expected; effort lives in the panel)", selects, modelBtn)
	}
	// Without options the model/mode fall back to badges; plus is a button.
	if btn, ok := row.Children[0].(ui.Button); !ok || btn.Icon != ui.IconPlus {
		t.Fatalf("plus child = %T %+v", row.Children[0], row.Children[0])
	}
	row = barNode(&Model{}, h).(ui.Row)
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
	if badges < 2 {
		t.Fatalf("fallback badges = %d want model+mode placeholders", badges)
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
